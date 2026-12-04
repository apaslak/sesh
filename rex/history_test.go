package rex

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHistoryPrivateRoundTripAndNamespaceIsolation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	store, err := newHistoryStore("rex:run-1", "client:one")
	require.NoError(t, err)
	entry := &historyEntry{Current: "session:notes", Previous: historyPane{
		Session: "session:sesh", Window: "window:sesh", Block: "block:sesh",
	}}
	require.NoError(t, store.save(entry))
	got, err := store.load()
	require.NoError(t, err)
	require.Equal(t, entry, got)
	info, err := os.Stat(store.path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	for _, scope := range [][2]string{{"rex:run-2", "client:one"}, {"rex:run-1", "client:two"}} {
		other, err := newHistoryStore(scope[0], scope[1])
		require.NoError(t, err)
		got, err := other.load()
		require.NoError(t, err)
		require.Nil(t, got)
	}
}

func TestHistoryRejectsCorruptForeignAndInvalidRecords(t *testing.T) {
	for _, data := range []string{
		`not json`,
		`{"version":2}`,
		`{"version":1,"server":"rex:foreign","client":"client:one","state":"pending"}`,
		`{"version":1,"server":"rex:run-1","client":"client:one","state":"ready","entry":{"current":"session:notes","previous":{"session":"session:sesh","window":"window:sesh","block":"invalid"}}}`,
		`{"version":1,"server":"rex:run-1","client":"client:one","state":"ready","entry":{"current":"session:sesh","previous":{"session":"session:sesh","window":"window:sesh","block":"block:sesh"}}}`,
	} {
		t.Run(data, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			store, err := newHistoryStore("rex:run-1", "client:one")
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(store.path, []byte(data), 0600))
			_, err = store.load()
			require.Error(t, err)
		})
	}
}

func TestHistoryPendingAndExclusiveLockFailClosed(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	store, err := newHistoryStore("rex:run-1", "client:one")
	require.NoError(t, err)
	unlock, err := store.lock()
	require.NoError(t, err)
	_, err = store.lock()
	require.ErrorContains(t, err, "in progress")
	require.NoError(t, store.save(nil))
	_, err = store.load()
	require.ErrorIs(t, err, errHistoryUncertain)
	unlock()
	unlockAgain, err := store.lock()
	require.NoError(t, err)
	unlockAgain()
}
