import { pickerOpen, stateDirectory, visibleClient } from "./bridge"
import type { Runner, TerminalBridge } from "./terminal"

/** Retains the fork's tmux client/popup visibility semantics. */
export async function createTmuxBridge(environment: string, pane: string, run: Runner): Promise<TerminalBridge | undefined> {
  const lastComma = environment.lastIndexOf(",")
  const pidComma = environment.lastIndexOf(",", lastComma - 1)
  if (pidComma < 0) return
  const socket = environment.slice(0, pidComma)
  const server = await run(["tmux", "-S", socket, "display-message", "-p", "-t", pane, "#{socket_path}:#{pid}"])
  return {
    server, pane,
    async visible(focused, signal) {
      const [clients, popup] = await Promise.all([
        run(["tmux", "-S", socket, "list-clients", "-F", "#{pane_id}\t#{client_flags}"], signal),
        pickerOpen(stateDirectory(), server, Date.now()),
      ])
      return focused !== false && visibleClient(clients, pane, popup)
    },
  }
}
