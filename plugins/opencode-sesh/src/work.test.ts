import { expect, test } from "bun:test"
import { observeWork, type WorkSource } from "./work"

function fixture() {
  const parents = new Map<string, string | undefined>([
    ["ancestor", undefined], ["displayed", "ancestor"], ["child", "displayed"],
    ["grandchild", "child"], ["sibling", "ancestor"], ["other", undefined],
  ])
  const active: string[] = []
  const reports = new Set<string>()
  const source: WorkSource = {
    async session(id) {
      if (!parents.has(id)) throw new Error("Missing session")
      return { parentID: parents.get(id) }
    },
    async children(id) { return { ids: [...parents].filter(([, parent]) => parent === id).map(([child]) => child) } },
    async active() { return active },
    async subagentJobsPending() { return false },
    async subagentReportsPending(id) { return reports.has(id) },
  }
  return { source, parents, active, reports }
}

test.each(["displayed", "child", "grandchild"])("active %s blocks displayed subtree completion", async id => {
  const f = fixture()
  f.active.push(id)
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(true)
})

test.each(["ancestor", "sibling", "other"])("active %s is outside displayed subtree", async id => {
  const f = fixture()
  f.active.push(id)
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(false)
})

test("running or terminal unconsumed subagent jobs block even with an uncached child", async () => {
  const f = fixture()
  f.source.subagentJobsPending = async id => {
    expect(id).toBe("displayed")
    return true
  }
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(true)
})

test.each(["displayed", "child", "grandchild"])("pending subagent report in %s blocks completion", async id => {
  const f = fixture()
  f.reports.add(id)
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(true)
})

test("all child pages are inspected, including moved/archived descendants", async () => {
  const f = fixture()
  f.source.children = async (id, cursor) => id === "displayed"
    ? cursor ? { ids: ["last"] } : { ids: ["first"], next: "page2" }
    : { ids: [] }
  f.reports.add("last")
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(true)
})

test("active snapshot is read after report inventory, covering the report-to-parent handoff", async () => {
  const f = fixture()
  f.source.subagentReportsPending = async id => {
    if (id === "grandchild") f.active.push("child")
    return false
  }
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(true)
})

test("a newly discovered active descendant is resolved through direct ancestry, not cache idle", async () => {
  const f = fixture()
  f.source.active = async () => {
    f.parents.set("new", "grandchild")
    return ["new"]
  }
  expect(await observeWork("displayed", f.source, new AbortController().signal)).toBe(true)
})

test("a fully settled chain, without independent background job blockers, is not working", async () => {
  expect(await observeWork("displayed", fixture().source, new AbortController().signal)).toBe(false)
})

test.each(["lookup", "children", "reports", "jobs", "active"])("%s failure is unavailable, never idle", async failure => {
  const f = fixture()
  const unavailable = async (): Promise<never> => { throw new Error("Unavailable") }
  if (failure === "lookup") { f.active.push("missing"); f.source.session = unavailable }
  if (failure === "children") f.source.children = unavailable
  if (failure === "reports") f.source.subagentReportsPending = unavailable
  if (failure === "jobs") f.source.subagentJobsPending = unavailable
  if (failure === "active") f.source.active = unavailable
  await expect(observeWork("displayed", f.source, new AbortController().signal)).rejects.toThrow()
})

test("cyclic ancestry, child topology and repeated pagination cursors fail closed", async () => {
  const cyclic = fixture()
  cyclic.parents.set("a", "b")
  cyclic.parents.set("b", "a")
  cyclic.active.push("a")
  await expect(observeWork("displayed", cyclic.source, new AbortController().signal)).rejects.toThrow()
  for (const children of [true, false]) {
    const f = fixture()
    f.source.children = async () => children ? { ids: ["displayed"] } : { ids: [], next: "same" }
    await expect(observeWork("displayed", f.source, new AbortController().signal)).rejects.toThrow()
  }
})

test("cancellation after a non-cooperative loader cannot return a settled result", async () => {
  const f = fixture()
  const controller = new AbortController()
  f.source.active = async () => { controller.abort(); return [] }
  await expect(observeWork("displayed", f.source, controller.signal)).rejects.toThrow()
})
