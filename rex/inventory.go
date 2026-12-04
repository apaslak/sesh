package rex

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// inventoryScript collects read-only API responses through one short-lived CLI connection.
//
//go:embed inventory.lua
var inventoryScript string

// inventoryResult preserves raw views and process failures for the normal snapshot validation.
type inventoryResult struct {
	Status    statusResult               `json:"status"`
	List      listResult                 `json:"list"`
	Views     map[string]json.RawMessage `json:"views"`
	Processes map[string]processResponse `json:"processes"`
}

// processResponse keeps an individual pane's RPC failure separate from inventory failure.
type processResponse struct {
	Data  json.RawMessage `json:"data"`
	Error string          `json:"error"`
}

func (b *Backend) inventory() (inventoryResult, error) {
	var result inventoryResult
	if b.bin == "" || !strings.HasPrefix(b.server, "unix://") {
		return result, fmt.Errorf("Rex picker requires an explicit binary and local Unix server")
	}
	output, err := b.sh.CmdCapture(b.bin, "-S", b.server, "do", "--all", "-e", inventoryScript)
	if err != nil {
		return result, fmt.Errorf("Rex inventory: %w", err)
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		return result, fmt.Errorf("invalid Rex inventory: %w", err)
	}
	return result, nil
}
