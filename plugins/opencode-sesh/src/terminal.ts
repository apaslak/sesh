import { createTmuxBridge } from "./tmux"
import { createRexBridge } from "./rex"

/** Commands run locally to the terminal client, never inside the shared OpenCode service. */
export type Runner = (args: string[], signal?: AbortSignal) => Promise<string>

/** Multiplexer-specific identity and affirmative visibility for the displayed conversation. */
export type TerminalBridge = {
  server: string
  pane: string
  visible(focused: boolean | undefined, signal: AbortSignal): Promise<boolean>
}

export const runTerminalCommand: Runner = async (args, signal) => {
  signal?.throwIfAborted()
  const child = Bun.spawn(args, { stdout: "pipe", stderr: "pipe" })
  const abort = () => child.kill()
  signal?.addEventListener("abort", abort, { once: true })
  try {
    if (signal?.aborted) abort()
    const [text, code] = await Promise.all([new Response(child.stdout).text(), child.exited])
    signal?.throwIfAborted()
    if (code !== 0) throw new Error("terminal observation failed")
    return text.trimEnd()
  } finally {
    signal?.removeEventListener("abort", abort)
  }
}

/** Nested tmux keeps its original identity; otherwise a validated local Rex pane is used. */
export async function createTerminalBridge(env: NodeJS.ProcessEnv, run: Runner = runTerminalCommand): Promise<TerminalBridge | undefined> {
  if (env.TMUX && env.TMUX_PANE && /^%\d+$/.test(env.TMUX_PANE)) return createTmuxBridge(env.TMUX, env.TMUX_PANE, run)
  if (!env.REX_BLOCK || !/^block:[a-zA-Z0-9-]+$/.test(env.REX_BLOCK) || !env.REX_SERVER?.startsWith("unix://")) return
  const binary = env.SESH_REX_BINARY || Bun.which("rex")
  if (!binary) throw new Error("Rex CLI unavailable")
  return createRexBridge(binary, env.REX_SERVER, env.REX_BLOCK, run)
}
