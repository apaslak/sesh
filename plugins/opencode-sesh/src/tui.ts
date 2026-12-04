import { Plugin } from "@opencode/plugin/tui"
import { randomUUID } from "node:crypto"
import { join } from "node:path"
import { filename, removeOwned, stateDirectory, writeSnapshot } from "./bridge"
import { initialState, reconcile, reduce, status, type ConversationState } from "./state"
import { commitDisplayed, observeDisplayed } from "./observe"
import { observeWork } from "./work"
import { createTerminalBridge } from "./terminal"

/** CLI-only bridge: the shared server cannot identify the terminal's tmux pane. */
export default Plugin.define({
  id: "sesh.tmux-status",
  async setup(context) {
    const bridge = await createTerminalBridge(process.env)
    if (!bridge) return
    const terminal = bridge
    const { server, pane: paneID } = terminal
    const directory = stateDirectory()
    const owner = randomUUID()
    const path = join(directory, filename(server, paneID) + "-" + owner)
    const states = new Map<string, ConversationState>()
    const [saved, save] = context.storage.store<{ acknowledged: Record<string, string> }>("acknowledged", { initial: { acknowledged: {} } })
    let closed = false
    let terminalFocused: boolean | undefined
    let busy = false
    let pending = false
    let task: Promise<void> = Promise.resolve()
    const lifetime = new AbortController()
    let revision = 0
    let previousRoute: string | undefined
    const displayed = () => {
      const route = context.ui.router.current()
      const id = route.type === "session" ? route.sessionID : undefined
      if (id !== previousRoute) { previousRoute = id; revision++ }
      return id
    }

    const focus = () => { terminalFocused = true; revision++; schedule() }
    const blur = () => { terminalFocused = false; revision++; schedule() }
    context.renderer.on("focus", focus)
    context.renderer.on("blur", blur)

    async function refresh(): Promise<void> {
      const conversation = displayed()
      if (!conversation) { await removeOwned(path, owner); return }
      const observedRevision = revision
      const valid = () => !closed && displayed() === conversation && revision === observedRevision
      const observation = await observeDisplayed(conversation, displayed, async signal => {
        const running = await observeWork(conversation, {
          session: (sessionID, signal) => context.client.session.get({ sessionID }, { signal }),
          async children(parentID, cursor, signal) {
            const page = await context.client.session.list({ parentID, limit: 100, cursor }, { signal })
            return { ids: page.data.map(info => info.id), next: page.cursor.next ?? undefined }
          },
          async active(signal) { return Object.keys(await context.client.session.active({ signal })) },
          async subagentJobsPending(sessionID, signal) {
            const jobs = await context.client.experimental.job.list({ sessionID, descendants: true, kind: "subagent" }, { signal })
            return jobs.length > 0
          },
          async subagentReportsPending(sessionID, signal) {
            const inbox = await context.client.session.inbox.list({ sessionID }, { signal })
            return inbox.some(item => item.type === "synthetic" && item.payload.metadata?.source === "subagent")
          },
        }, signal)
        const info = await context.client.session.get({ sessionID: conversation }, { signal })
        signal.throwIfAborted()
        const ids = [...new Set([conversation, ...context.data.session.family(conversation)])]
        await Promise.all(ids.map(async sessionID => {
          await Promise.all([context.data.session.permission.sync(sessionID), context.data.session.form.sync(sessionID, context.location)])
        }))
        signal.throwIfAborted()
        const permission = ids.some(id => (context.data.session.permission.list(id)?.length ?? 0) > 0)
        const question = ids.some(id => (context.data.session.form.list(id, context.location)?.length ?? 0) > 0)
        const visible = await terminal.visible(terminalFocused, signal)
        return { title: info.title ?? conversation, agent: info.agent ?? "", directory: info.location.directory, running, outcome: info.outcome, idle: info.time.idle, visible, attention: permission ? "permission" : question ? "question" : undefined }
      }, { signal: lifetime.signal, valid })
      if (!observation) { if (!valid()) schedule(); return }
      let state = states.get(conversation) ?? initialState()
      state = reduce(state, { type: "visible", visible: observation.visible })
      state = reduce(state, { type: "attention", reason: observation.attention })
      state = reconcile(state, observation, saved.acknowledged[conversation])
      const published = status(state)
      const committed = await commitDisplayed({
        valid,
        async acknowledge(isCurrent) {
          if (published.kind === "finished" && published.read && saved.acknowledged[conversation] !== published.execution) {
            await save(draft => { if (isCurrent()) draft.acknowledged[conversation] = published.execution })
          }
        },
        commit() { states.set(conversation, state) },
        async publish() {
          await writeSnapshot(path, { version: 1, server, pane: paneID, owner, conversation, title: observation.title, agent: observation.agent, directory: observation.directory, heartbeat: Date.now(), status: published })
        },
      })
      if (!committed) schedule()
    }

    function schedule(): void {
      if (closed) return
      if (busy) { pending = true; return }
      busy = true
      task = refresh().catch(() => {
        // Leave the heartbeat to expire instead of claiming idle on disconnect.
      }).finally(() => {
        busy = false
        if (pending) { pending = false; schedule() }
      })
    }

    const stop = context.data.listen(({ details }) => {
      if (details.type.startsWith("session.execution.") || details.type.startsWith("session.inbox.") ||
          details.type === "session.created" || details.type === "session.deleted" ||
          details.type.startsWith("permission.") || details.type.startsWith("form.")) {
        revision++
        schedule()
      }
    })
    const timer = setInterval(schedule, 1000)
    schedule()
    return async () => {
      closed = true
      revision++
      lifetime.abort()
      clearInterval(timer)
      stop()
      context.renderer.off("focus", focus)
      context.renderer.off("blur", blur)
      await task
      await removeOwned(path, owner)
    }
  },
})
