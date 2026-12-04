package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	lua "github.com/yuin/gopher-lua"
)

// runInventoryScript executes the shipped collector, replacing only Rex's external API.
func runInventoryScript(t *testing.T, setup string) ([]byte, error) {
	t.Helper()
	state := lua.NewState()
	defer state.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	state.SetContext(ctx)
	state.SetGlobal("fixture", inventoryLuaValue(t, state, json.RawMessage(testInventory)))
	jsonAPI := state.NewTable()
	state.SetField(jsonAPI, "encode", state.NewFunction(func(l *lua.LState) int {
		l.Push(lua.LString(inventoryLuaJSON(t, l.Get(1))))
		return 1
	}))
	rexAPI := state.NewTable()
	state.SetField(rexAPI, "json", jsonAPI)
	state.SetGlobal("rex", rexAPI)
	var output bytes.Buffer
	ioAPI := state.NewTable()
	state.SetField(ioAPI, "write", state.NewFunction(func(l *lua.LState) int {
		output.WriteString(l.CheckString(1))
		return 0
	}))
	state.SetGlobal("io", ioAPI)
	err := state.DoString(`local fail_method
` + setup + `
local subscribed = false
rex.call = function(method, args)
  if method == fail_method then return nil, "test RPC failure" end
  if method == "server.status" then return fixture.status end
  if method == "session.attach_all" then
    assert(args.event_scope == "session", "unexpected subscription scope")
    subscribed = true
    return fixture.list
  end
  assert(subscribed, "cross-session read before subscription")
  if method == "session.view" then
    return assert(fixture.views[args.session_id], "unexpected session")
  end
  if method == "block.method" then
    assert(args.method == "process", "unexpected block method")
    assert((args.block_id == "block:1" and args.session_id == "session:1")
        or (args.block_id == "block:3" and args.session_id == "session:2"), "unexpected pane")
    return fixture.processes[args.block_id].data
  end
  error("unexpected RPC: " .. method)
end
` + inventoryScript)
	return output.Bytes(), err
}

// inventoryLuaValue models Rex decoding: nulls disappear; empty arrays become plain tables.
func inventoryLuaValue(t *testing.T, state *lua.LState, data json.RawMessage) lua.LValue {
	t.Helper()
	data = bytes.TrimSpace(data)
	switch data[0] {
	case '{':
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &fields))
		table := state.NewTable()
		for key, value := range fields {
			table.RawSetString(key, inventoryLuaValue(t, state, value))
		}
		return table
	case '[':
		var items []json.RawMessage
		require.NoError(t, json.Unmarshal(data, &items))
		table := state.NewTable()
		for _, value := range items {
			table.Append(inventoryLuaValue(t, state, value))
		}
		return table
	case '"':
		var value string
		require.NoError(t, json.Unmarshal(data, &value))
		return lua.LString(value)
	case 'n':
		return lua.LNil
	case 't', 'f':
		var value bool
		require.NoError(t, json.Unmarshal(data, &value))
		return lua.LBool(value)
	default:
		var value float64
		require.NoError(t, json.Unmarshal(data, &value))
		return lua.LNumber(value)
	}
}

// inventoryLuaJSON models Rex encoding for fixture values: dense lists are arrays, empty tables objects.
func inventoryLuaJSON(t *testing.T, value lua.LValue) json.RawMessage {
	t.Helper()
	var data []byte
	var err error
	switch value := value.(type) {
	case *lua.LNilType:
		return json.RawMessage("null")
	case lua.LString:
		data, err = json.Marshal(string(value))
	case lua.LNumber:
		data, err = json.Marshal(float64(value))
	case lua.LBool:
		data, err = json.Marshal(bool(value))
	case *lua.LTable:
		if value.Len() > 0 {
			items := make([]json.RawMessage, value.Len())
			for i := range items {
				items[i] = inventoryLuaJSON(t, value.RawGetInt(i+1))
			}
			data, err = json.Marshal(items)
		} else {
			fields := map[string]json.RawMessage{}
			value.ForEach(func(key, item lua.LValue) {
				require.Equal(t, lua.LTString, key.Type())
				fields[key.String()] = inventoryLuaJSON(t, item)
			})
			data, err = json.Marshal(fields)
		}
	default:
		t.Fatalf("unsupported inventory fixture value: %s", value.Type())
	}
	require.NoError(t, err)
	return data
}
