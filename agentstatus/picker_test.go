package agentstatus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPickerStartupLeaseIsPrivateAndRemovedByOwner(t *testing.T) {
	path, close, err := StartPickerWithPath(t.TempDir(), "rex:run")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(filepath.Base(path), "picker-"+Filename("rex:run", "")+"-"))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.EqualValues(t, 0600, info.Mode().Perm())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var record struct {
		Heartbeat int64 `json:"heartbeat"`
	}
	require.NoError(t, json.Unmarshal(data, &record))
	require.Positive(t, record.Heartbeat)
	close()
	close()
	_, err = os.Stat(path)
	require.True(t, os.IsNotExist(err))
}
