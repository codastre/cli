package branchsync

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newRepoDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSyncStateRoundTrips(t *testing.T) {
	root := newRepoDir(t)
	now := time.Now().UTC().Truncate(time.Second)
	want := State{IndexID: "idx-1", ToRef: "feat/x", ToSHA: "deadbeef", SyncedAt: now}

	if err := WriteState(root, want); err != nil {
		t.Fatalf("WriteState: %v", err)
	}
	got := ReadState(root)
	if got == nil {
		t.Fatal("ReadState returned nil after a successful write")
	}
	if got.IndexID != want.IndexID || got.ToRef != want.ToRef || got.ToSHA != want.ToSHA {
		t.Errorf("round-trip mismatch: got %+v want %+v", *got, want)
	}
	if !got.SyncedAt.Equal(now) {
		t.Errorf("SyncedAt = %v, want %v", got.SyncedAt, now)
	}
}

// Writing must not leave the temp file behind: the state file lives in .git, and
// litter there is both confusing and picked up by `git status` tooling.
func TestWriteSyncStateLeavesNoTempFiles(t *testing.T) {
	root := newRepoDir(t)
	if err := WriteState(root, State{ToRef: "b", ToSHA: "s", SyncedAt: time.Now()}); err != nil {
		t.Fatalf("WriteState: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "codastre-sync-state.json" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf(".git contains %v, want only codastre-sync-state.json", names)
	}
}

func TestReadSyncStateMissingOrCorruptIsNil(t *testing.T) {
	root := newRepoDir(t)
	if got := ReadState(root); got != nil {
		t.Errorf("no state file: got %+v, want nil", *got)
	}
	if err := os.WriteFile(statePath(root), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ReadState(root); got != nil {
		t.Errorf("corrupt state file: got %+v, want nil", *got)
	}
}

func TestSyncIsRedundant(t *testing.T) {
	now := time.Now()
	fresh := &State{IndexID: "idx", ToRef: "feat/x", ToSHA: "sha1", SyncedAt: now.Add(-time.Minute)}

	cases := []struct {
		name  string
		st    *State
		toRef string
		toSHA string
		want  bool
	}{
		{"same refs within ttl", fresh, "feat/x", "sha1", true},
		{"new commit on same branch", fresh, "feat/x", "sha2", false},
		{"different branch same sha", fresh, "feat/y", "sha1", false},
		{"expired record", &State{ToRef: "feat/x", ToSHA: "sha1",
			SyncedAt: now.Add(-StateTTL - time.Second)}, "feat/x", "sha1", false},
		{"no record", nil, "feat/x", "sha1", false},
		{"empty record", &State{}, "feat/x", "sha1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsRedundant(tc.st, tc.toRef, tc.toSHA, now); got != tc.want {
				t.Errorf("IsRedundant = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSyncDisabledRecentlyIgnoresRefAndExpires(t *testing.T) {
	now := time.Now()
	st := &State{ToRef: "feat/a", ToSHA: "aaa", Status: Disabled, SyncedAt: now.Add(-time.Minute)}
	if !DisabledRecently(st, now) {
		t.Fatal("want disabled within the window")
	}
	if DisabledRecently(st, now.Add(StateTTL)) {
		t.Fatal("want the window to lapse so a re-enabled server is picked up")
	}
	if DisabledRecently(&State{Status: Done, SyncedAt: now}, now) {
		t.Fatal("a done record is not a disabled one")
	}
	if DisabledRecently(nil, now) {
		t.Fatal("no record is not disabled")
	}
}
