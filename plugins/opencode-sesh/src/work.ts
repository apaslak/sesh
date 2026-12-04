/** Narrow authoritative loaders; boolean inventories exclude independent background jobs. */
export type WorkSource = {
  session(id: string, signal: AbortSignal): Promise<{ parentID?: string }>
  children(id: string, cursor: string | undefined, signal: AbortSignal): Promise<{ ids: readonly string[]; next?: string }>
  active(signal: AbortSignal): Promise<readonly string[]>
  subagentJobsPending(id: string, signal: AbortSignal): Promise<boolean>
  subagentReportsPending(id: string, signal: AbortSignal): Promise<boolean>
}

/** Observes displayed-session child/report chains, reading coordinator ownership after report handoff. */
export async function observeWork(displayed: string, source: WorkSource, input: AbortSignal): Promise<boolean> {
  const stopped = new AbortController()
  const signal = AbortSignal.any([input, stopped.signal])
  /** Caps total inventory concurrency across all depths and stops new work on failure. */
  async function inspectBatches(ids: readonly string[], inspect: (id: string) => Promise<void>): Promise<void> {
    for (let offset = 0; offset < ids.length;) {
      signal.throwIfAborted()
      const batch = ids.slice(offset, offset + 8)
      offset += batch.length
      await Promise.allSettled(batch.map(async id => {
        try {
          signal.throwIfAborted()
          await inspect(id)
        } catch (error) {
          stopped.abort(error)
          throw error
        }
      }))
      signal.throwIfAborted()
    }
  }
  signal.throwIfAborted()
  const jobs = await source.subagentJobsPending(displayed, signal)
  signal.throwIfAborted()
  if (jobs) return true
  const members = new Set([displayed])
  const queue = [displayed]
  async function children(id: string): Promise<void> {
    signal.throwIfAborted()
    const cursors = new Set<string>()
    let cursor: string | undefined
    do {
      const page = await source.children(id, cursor, signal)
      signal.throwIfAborted()
      for (const child of page.ids) {
        if (members.has(child)) throw new Error("Cyclic child topology")
        members.add(child)
        queue.push(child)
      }
      cursor = page.next
      if (cursor && cursors.has(cursor)) throw new Error("Repeated child cursor")
      if (cursor) cursors.add(cursor)
    } while (cursor)
  }
  await inspectBatches(queue, children)
  let pendingReport = false
  await inspectBatches([...members], async id => {
    const reports = await source.subagentReportsPending(id, signal)
    signal.throwIfAborted()
    if (reports) pendingReport = true
  })
  if (pendingReport) return true
  // Child ownership covers report delivery; parent ownership is acquired before it disappears.
  const active = await source.active(signal)
  signal.throwIfAborted()
  const parents = new Map<string, string | undefined>()
  for (const id of active) {
    let current: string | undefined = id
    const path = new Set<string>()
    while (current) {
      if (members.has(current)) return true
      if (path.has(current)) throw new Error("Cyclic active session ancestry")
      path.add(current)
      if (!parents.has(current)) {
        const session = await source.session(current, signal)
        signal.throwIfAborted()
        parents.set(current, session.parentID)
      }
      current = parents.get(current)
    }
  }
  return false
}
