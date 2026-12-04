import { pickerOpen, stateDirectory } from "./bridge"
import type { Runner, TerminalBridge } from "./terminal"

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

/** Unknown focus, background windows and minimized/covered panes never acknowledge work. */
export function visibleRexView(value: unknown, pane: string, focused: boolean | undefined, picker: boolean): boolean {
  if (focused !== true || picker || !record(value) || typeof value.active_window_id !== "string" || !Array.isArray(value.windows)) return false
  const active = value.active_window_id
  return value.windows.some((window: unknown) => {
    if (!record(window) || window.window_id !== active || window.focused_block_id !== pane || !Array.isArray(window.layers)) return false
    return window.layers.some((layer: unknown) => {
      if (!record(layer) || layer.state === "minimized" || !Array.isArray(layer.blocks)) return false
      return layer.blocks.some((block: unknown) => record(block) && block.block_id === pane)
    })
  })
}

function identity(text: string, pane: string) {
  const value: unknown = JSON.parse(text)
  if (!record(value) || typeof value.instance_id !== "string" || !value.instance_id ||
    value.block_id !== pane || typeof value.session_id !== "string" || !value.session_id.startsWith("session:")) {
    throw new Error("Rex terminal identity unavailable")
  }
  return { server: "rex:" + value.instance_id, session: value.session_id }
}

/** Uses process-local Rex context; server restarts or observations failing leave metadata to expire. */
export async function createRexBridge(binary: string, endpoint: string, pane: string, run: Runner): Promise<TerminalBridge> {
  const prefix = [binary, "-S", endpoint]
  const initial = identity(await run([...prefix, "whoami", "--json"]), pane)
  return {
    server: initial.server, pane,
    async visible(focused, signal) {
      if (focused !== true) return false
      const current = identity(await run([...prefix, "whoami", "--json"], signal), pane)
      if (current.server !== initial.server) throw new Error("Rex server restarted")
      const [text, picker] = await Promise.all([
        run([...prefix, "session", "inspect", current.session, "--json"], signal),
        pickerOpen(stateDirectory(), initial.server, Date.now()),
      ])
      const view: unknown = JSON.parse(text)
      return visibleRexView(view, pane, focused, picker)
    },
  }
}
