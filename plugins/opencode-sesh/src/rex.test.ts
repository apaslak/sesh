import { expect, test } from "bun:test"
import { mkdtemp, rm } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { visibleRexView } from "./rex"
import { createTerminalBridge } from "./terminal"

const view = {
  active_window_id: "window:1",
  windows: [{
    window_id: "window:1", focused_block_id: "block:1",
    layers: [{ blocks: [{ block_id: "block:1" }] }],
  }],
}

test("Rex visibility requires current focus and an active placed pane", () => {
  expect(visibleRexView(view, "block:1", true, false)).toBe(true)
  expect(visibleRexView(view, "block:1", undefined, false)).toBe(false)
  expect(visibleRexView(view, "block:1", false, false)).toBe(false)
  expect(visibleRexView(view, "block:1", true, true)).toBe(false)
  expect(visibleRexView(view, "block:other", true, false)).toBe(false)
  expect(visibleRexView({ ...view, active_window_id: "window:other" }, "block:1", true, false)).toBe(false)
  expect(visibleRexView({ ...view, windows: [{ ...view.windows[0], layers: [{ state: "minimized", blocks: [{ block_id: "block:1" }] }] }] }, "block:1", true, false)).toBe(false)
  for (const invalid of [null, {}, { windows: [null] }, { active_window_id: "window:1", windows: [{}] }]) {
    expect(visibleRexView(invalid, "block:1", true, false)).toBe(false)
  }
})

test("Rex bridge owns the local pane and a disjoint server-lifetime namespace", async () => {
  const calls: string[][] = []
  const bridge = await createTerminalBridge({
    REX_BLOCK: "block:1234", REX_SERVER: "unix:///rex-test.sock", SESH_REX_BINARY: "/rex-test",
  }, async args => {
    calls.push(args)
    return JSON.stringify({ instance_id: "run-1", block_id: "block:1234", session_id: "session:1" })
  })
  expect(bridge?.server).toBe("rex:run-1")
  expect(bridge?.pane).toBe("block:1234")
  expect(calls).toEqual([["/rex-test", "-S", "unix:///rex-test.sock", "whoami", "--json"]])
  expect(await bridge?.visible(undefined, new AbortController().signal)).toBe(false)
})

test("absent or invalid terminal context never queries a shared service for pane identity", async () => {
  let calls = 0
  const run = async () => { calls++; return "{}" }
  expect(await createTerminalBridge({}, run)).toBeUndefined()
  expect(await createTerminalBridge({ REX_BLOCK: "not-a-pane", REX_SERVER: "unix:///rex.sock" }, run)).toBeUndefined()
  expect(await createTerminalBridge({ REX_BLOCK: "block:1234", REX_SERVER: "ssh://elsewhere" }, run)).toBeUndefined()
  expect(calls).toBe(0)
})

test("Rex identity mismatch fails instead of publishing another pane's conversation", async () => {
  await expect(createTerminalBridge({
    REX_BLOCK: "block:1234", REX_SERVER: "unix:///rex.sock", SESH_REX_BINARY: "/rex-test",
  }, async () => JSON.stringify({ instance_id: "run-1", block_id: "block:other", session_id: "session:1" }))).rejects.toThrow()
})

test.each([
  { scenario: "visible", error: "" },
  { scenario: "restart", error: "Rex server restarted" },
  { scenario: "identity failure", error: "identity disconnected" },
  { scenario: "inspection failure", error: "inspection disconnected" },
])("focused Rex bridge: $scenario", async ({ scenario, error }) => {
  const directory = await mkdtemp(join(tmpdir(), "sesh-rex-test-"))
  const previous = process.env.XDG_STATE_HOME
  process.env.XDG_STATE_HOME = directory
  try {
    const calls: string[][] = []
    const signal = new AbortController().signal
    let identities = 0
    const bridge = await createTerminalBridge({
      REX_BLOCK: "block:1", REX_SERVER: "unix:///rex-test.sock", SESH_REX_BINARY: "/rex-test",
    }, async (args, requestSignal) => {
      calls.push(args)
      if (args[3] === "whoami") {
        identities++
        if (identities > 1) {
          expect(requestSignal).toBe(signal)
          if (scenario === "identity failure") throw new Error("identity disconnected")
        }
        return JSON.stringify({
          instance_id: identities > 1 && scenario === "restart" ? "run-2" : "run-1",
          block_id: "block:1", session_id: identities > 1 ? "session:2" : "session:1",
        })
      }
      expect(args).toEqual(["/rex-test", "-S", "unix:///rex-test.sock", "session", "inspect", "session:2", "--json"])
      expect(requestSignal).toBe(signal)
      if (scenario === "inspection failure") throw new Error("inspection disconnected")
      return JSON.stringify(view)
    })
    if (!bridge) throw new Error("Rex bridge unavailable")
    const visibility = bridge.visible(true, signal)
    if (scenario === "visible") await expect(visibility).resolves.toBe(true)
    else await expect(visibility).rejects.toThrow(error)
    const expected = [
      ["/rex-test", "-S", "unix:///rex-test.sock", "whoami", "--json"],
      ["/rex-test", "-S", "unix:///rex-test.sock", "whoami", "--json"],
    ]
    if (scenario === "visible" || scenario === "inspection failure") {
      expected.push(["/rex-test", "-S", "unix:///rex-test.sock", "session", "inspect", "session:2", "--json"])
    }
    expect(calls).toEqual(expected)
  } finally {
    if (previous === undefined) delete process.env.XDG_STATE_HOME
    else process.env.XDG_STATE_HOME = previous
    await rm(directory, { recursive: true })
  }
})
