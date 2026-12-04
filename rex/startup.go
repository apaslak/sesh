package rex

import (
	"fmt"
	"os"
	"time"
)

// strictShellOptions checks cwd inside the terminal, before starting its interactive shell.
func strictShellOptions(directory, ready, shell string) shellOptions {
	return shellOptions{
		Cwd: directory, Shell: "none",
		Command: []string{"/bin/sh", "-c", `
if ! cd -- "$1" || [ ! -x "$3" ]; then
  printf error > "$2"
  exit 1
fi
printf ready > "$2" || exit 1
exec "$3" -l
`, "sesh-rex-shell", directory, ready, shell},
	}
}

func waitShellReady(path string) error {
	ticker, timeout := time.NewTicker(20*time.Millisecond), time.NewTimer(5*time.Second)
	defer ticker.Stop()
	defer timeout.Stop()
	for {
		status, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		switch string(status) {
		case "ready":
			return nil
		case "error":
			return fmt.Errorf("selected directory or login shell is no longer accessible")
		case "":
		default:
			return fmt.Errorf("invalid terminal startup acknowledgment")
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			return fmt.Errorf("terminal did not confirm its startup directory")
		}
	}
}
