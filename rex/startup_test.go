package rex

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStrictShellNeverStartsInHomeWhenSelectedDirectoryDisappears(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run(map[bool]string{false: "accessible", true: "removed after validation"}[removed], func(t *testing.T) {
			root := t.TempDir()
			selected := filepath.Join(root, "dir with 'quotes; and spaces")
			require.NoError(t, os.Mkdir(selected, 0700))
			canonical, err := CanonicalDirectory(selected)
			require.NoError(t, err)
			cwdFile, ready := filepath.Join(root, "shell-cwd"), filepath.Join(root, "ready")
			shell := filepath.Join(root, "test-shell")
			require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\npwd > \"$SESH_TEST_CWD_FILE\"\n"), 0700))
			options := strictShellOptions(canonical, ready, shell)
			if removed {
				require.NoError(t, os.Remove(selected))
			}
			cmd := exec.Command(options.Command[0], options.Command[1:]...)
			// Simulate Rex's fallback directory, rather than letting exec reject cwd first.
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "SESH_TEST_CWD_FILE="+cwdFile)
			err = cmd.Run()
			status, readErr := os.ReadFile(ready)
			require.NoError(t, readErr)
			if removed {
				require.Error(t, err)
				require.Equal(t, "error", string(status))
				_, err := os.Stat(cwdFile)
				require.True(t, os.IsNotExist(err), "interactive shell must never start")
			} else {
				require.NoError(t, err)
				require.Equal(t, "ready", string(status))
				cwd, err := os.ReadFile(cwdFile)
				require.NoError(t, err)
				require.Equal(t, canonical, strings.TrimSpace(string(cwd)))
			}
		})
	}
}
