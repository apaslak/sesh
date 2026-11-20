/** Narrow authoritative loaders; boolean inventories exclude independent background jobs. */
export type WorkSource = {
  session(id: string, signal: AbortSignal): Promise<{ parentID?: string }>
  children(id: string, cursor: string | undefined, signal: AbortSignal): Promise<{ ids: readonly string[]; next?: string }>
  active(signal: AbortSignal): Promise<readonly string[]>
  subagentJobsPending(id: string, signal: AbortSignal): Promise<boolean>
  subagentReportsPending(id: string, signal: AbortSignal): Promise<boolean>
}

/** Observes displayed-session child/report chains, reading coordinator ownership after report handoff. */
export async function observeWork(displayed: string, source: WorkSource, signal: AbortSignal): Promise<boolean> {
  signal.throwIfAborted()
  const jobs = await source.subagentJobsPending(displayed, signal)
  signal.throwIfAborted()
  if (jobs) return true
  const members = new Set<string>()
  async function children(id: string): Promise<void> {
    signal.throwIfAborted()
    if (members.has(id)) throw new Error("Cyclic child topology")
    members.add(id)
    const cursors = new Set<string>()
    let cursor: string | undefined
    do {
      const page = await source.children(id, cursor, signal)
      signal.throwIfAborted()
      for (const child of page.ids) await children(child)
      cursor = page.next
      if (cursor && cursors.has(cursor)) throw new Error("Repeated child cursor")
      if (cursor) cursors.add(cursor)
    } while (cursor)
  }
  await children(displayed)
  for (const id of members) {
    const reports = await source.subagentReportsPending(id, signal)
    signal.throwIfAborted()
    if (reports) return true
  }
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
