package seshcli

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/joshmedeski/sesh/v2/model"
	"github.com/joshmedeski/sesh/v2/shell"
)

// newRexFinder defers interactive PATH discovery until find mode actually needs it.
func newRexFinder(sh shell.Shell, lookup func(string) (string, error), loginShell string) func(string) (model.SeshSessions, error) {
	var once sync.Once
	var binary string
	var resolveErr error
	return func(home string) (model.SeshSessions, error) {
		once.Do(func() {
			binary, resolveErr = lookup("fd")
			if resolveErr == nil {
				return
			}
			if loginShell == "" {
				loginShell = "/bin/sh"
			}
			output, err := sh.CmdCapture(loginShell, "-lic", `printf '\036sesh-fd:%s\n' "$(command -v fd)"`)
			if err != nil {
				resolveErr = err
				return
			}
			binary = ""
			for _, line := range strings.Split(output, "\n") {
				if strings.HasPrefix(line, "\x1esesh-fd:") {
					binary = strings.TrimPrefix(line, "\x1esesh-fd:")
				}
			}
			if !filepath.IsAbs(binary) {
				resolveErr = fmt.Errorf("external fd binary not found in the interactive shell")
				return
			}
			binary, resolveErr = lookup(binary)
		})
		if resolveErr != nil {
			return model.SeshSessions{}, fmt.Errorf("directory search requires fd: %w", resolveErr)
		}
		return treeFindBinary(sh, binary, home)
	}
}
