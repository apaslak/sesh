// Package sessiontree describes live terminal sessions independently of their multiplexer.
package sessiontree

// Target is a stable navigation destination, never a mutable display label.
type Target interface{ target() }

// SessionTarget opens a session at its existing active window.
type SessionTarget struct{ Session string }

// WindowTarget retains the session ancestry of a window.
type WindowTarget struct{ Session, Window string }

// PaneTarget identifies an exact pane within its session and window.
type PaneTarget struct{ Session, Window, Pane string }

func (SessionTarget) target() {}
func (WindowTarget) target()  {}
func (PaneTarget) target()    {}

// Snapshot preserves session ancestry and server-lifetime identity.
type Snapshot struct {
	Server   string
	Sessions []Session
}

// Session groups windows in server order.
type Session struct {
	ID, Name string
	Windows  []Window
}

// Window groups tiled and floating panes in layout order.
type Window struct {
	ID, Name string
	Index    int
	Active   bool
	Panes    []Pane
}

// Pane holds observed process identity separately from untrusted display labels.
type Pane struct {
	ID, Command, Path, Title string
	Index                    int
	Active                   bool
	Editor                   *Editor
}

// Editor describes an observed foreground Neovim instance, independently of shell cwd.
type Editor struct {
	Directory string
}
