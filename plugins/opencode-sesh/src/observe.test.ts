import { expect, test } from "bun:test"
import { commitDisplayed, observeDisplayed, type Observation } from "./observe"
import { initialState, reconcile, reduce, status } from "./state"

test("conversation switched during async observation is not published or acknowledged", async () => {
  let displayed: string | undefined = "ses_first"
  let release: (() => void) | undefined
  const waiting = new Promise<void>(resolve => { release = resolve })
  const observation: Observation = { title: "First", agent: "build", running: false, outcome: "succeeded", idle: 123, visible: true, attention: undefined }
  const result = observeDisplayed("ses_first", () => displayed, async () => { await waiting; return observation })
  displayed = "ses_second"
  if (release) release()
  expect(await result).toBeUndefined()
})

test("stable displayed conversation accepts an authoritative observation", async () => {
  const observation: Observation = { title: "First", agent: "build", running: true, visible: false, attention: "permission" }
  expect(await observeDisplayed("ses_first", () => "ses_first", async () => observation)).toEqual(observation)
})

test("stalled observation expires and a later refresh can recover", async () => {
  let signal: AbortSignal | undefined
  const stalled = observeDisplayed("ses_first", () => "ses_first", async input => {
    signal = input
    return new Promise<Observation>(() => {})
  }, { timeout: 10 })
  expect(await stalled).toBeUndefined()
  expect(signal?.aborted).toBe(true)
  const observation: Observation = { title: "Recovered", agent: "build", running: false, visible: false, attention: undefined }
  expect(await observeDisplayed("ses_first", () => "ses_first", async () => observation)).toEqual(observation)
})

test("cleanup cancels a non-cancellable sync without accepting its late result", async () => {
  const controller = new AbortController()
  let release: ((value: Observation) => void) | undefined
  const stalled = observeDisplayed("ses_first", () => "ses_first", async () => new Promise<Observation>(resolve => { release = resolve }), { signal: controller.signal, timeout: 10000 })
  controller.abort()
  expect(await stalled).toBeUndefined()
  if (release) release({ title: "Too late", agent: "build", running: false, outcome: "succeeded", idle: 123, visible: true, attention: undefined })
  await Promise.resolve()
})

test("activity or focus revision changes discard a collected result before acknowledgement", async () => {
  let revision = 1
  const collected = Promise.withResolvers<Observation>()
  const result = observeDisplayed("displayed", () => "displayed", () => collected.promise, { valid: () => revision === 1 })
  revision++
  collected.resolve({ title: "Old", agent: "build", running: false, outcome: "succeeded", idle: 1, visible: true, attention: undefined })
  expect(await result).toBeUndefined()
})

test.each(["child activity", "focus blur"])("%s while acknowledgement waits for lock cannot mark state read", async () => {
  const lock = Promise.withResolvers<void>()
  const queued = Promise.withResolvers<void>()
  let valid = true
  let acknowledged: string | undefined
  let state = initialState()
  const candidate = reconcile(reduce(state, { type: "visible", visible: true }), { running: false, outcome: "succeeded", idle: 1 }, undefined)
  const published: unknown[] = []
  const result = commitDisplayed({
    valid: () => valid,
    async acknowledge(isCurrent) {
      queued.resolve()
      await lock.promise
      if (isCurrent()) acknowledged = "idle:1"
    },
    commit() { state = candidate },
    async publish() { published.push(status(state)) },
  })
  await queued.promise
  valid = false
  lock.resolve()
  expect(await result).toBe(false)
  expect(acknowledged).toBeUndefined()
  expect(status(state)).toEqual({ kind: "idle" })
  expect(published).toEqual([])
})

test("invalidation during disk I/O keeps a valid prior acknowledgement but no stale local state", async () => {
  const stored = Promise.withResolvers<void>()
  const disk = Promise.withResolvers<void>()
  let valid = true
  let acknowledged: string | undefined
  let state = initialState()
  const candidate = reconcile(reduce(state, { type: "visible", visible: true }), { running: false, outcome: "succeeded", idle: 1 }, undefined)
  let published = false
  const result = commitDisplayed({
    valid: () => valid,
    async acknowledge(isCurrent) {
      if (isCurrent()) acknowledged = "idle:1"
      stored.resolve()
      await disk.promise
    },
    commit() { state = candidate },
    async publish() { published = true },
  })
  await stored.promise
  valid = false
  disk.resolve()
  expect(await result).toBe(false)
  expect(acknowledged).toBe("idle:1")
  expect(status(state)).toEqual({ kind: "idle" })
  expect(published).toBe(false)
  expect(status(reconcile(state, { running: false, outcome: "succeeded", idle: 2 }, acknowledged)))
    .toEqual({ kind: "finished", execution: "idle:2", read: false })
})

test("a stable staged completion commits and publishes exactly once", async () => {
  const effects: string[] = []
  expect(await commitDisplayed({
    valid: () => true,
    async acknowledge(isCurrent) { if (isCurrent()) effects.push("acknowledge") },
    commit() { effects.push("commit") },
    async publish() { effects.push("publish") },
  })).toBe(true)
  expect(effects).toEqual(["acknowledge", "commit", "publish"])
})

test("failed acknowledgement cannot install staged read state or publish success", async () => {
  const effects: string[] = []
  await expect(commitDisplayed({
    valid: () => true,
    async acknowledge() { throw new Error("disk unavailable") },
    commit() { effects.push("commit") },
    async publish() { effects.push("publish") },
  })).rejects.toThrow("disk unavailable")
  expect(effects).toEqual([])
})
