package rex

import (
	"encoding/json"
	"fmt"
)

type statusResult struct {
	InstanceID string `json:"instance_id"`
	HostID     string `json:"host_id"`
}

type listResult struct {
	Sessions []struct {
		ID    string `json:"session_id"`
		Label string `json:"label"`
	} `json:"sessions"`
}

type viewResult struct {
	Revision     *uint64 `json:"revision"`
	ID           string  `json:"session_id"`
	ActiveWindow string  `json:"active_window_id"`
	Windows      []struct {
		ID      string `json:"window_id"`
		Label   string `json:"label"`
		Focused string `json:"focused_block_id"`
		Layers  []struct {
			State  string `json:"state"`
			Blocks []struct {
				ID      string `json:"block_id"`
				Label   string `json:"label"`
				Creator string `json:"creator_name"`
				HostID  string `json:"host_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

type processInfo struct {
	Name   string `json:"name"`
	Script string `json:"script"`
	Cwd    string `json:"cwd"`
}

type processResult struct {
	LastExit   json.RawMessage `json:"last_exit"`
	Foreground *processInfo    `json:"foreground"`
	Child      *processInfo    `json:"child"`
	Ancestors  []processInfo   `json:"ancestors"`
}

// request contains only the small set of control arguments used by this backend.
type request struct {
	Session string `json:"session_id,omitempty"`
	Block   string `json:"block_id,omitempty"`
	Method  string `json:"method,omitempty"`
}

// decodeView rejects omitted inventory containers while accepting explicitly empty ones.
func decodeView(data []byte, session string) (viewResult, error) {
	var view viewResult
	if err := json.Unmarshal(data, &view); err != nil || view.ID != session || view.Revision == nil || view.Windows == nil {
		return view, fmt.Errorf("invalid Rex session view")
	}
	for _, window := range view.Windows {
		if window.Layers == nil {
			return view, fmt.Errorf("incomplete Rex window view")
		}
		for _, layer := range window.Layers {
			if layer.Blocks == nil {
				return view, fmt.Errorf("incomplete Rex layer view")
			}
		}
	}
	return view, nil
}
