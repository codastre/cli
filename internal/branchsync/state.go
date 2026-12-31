package branchsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// StateTTL bounds how long a recorded sync suppresses an identical one.
// Repeats are suppressed rather than dropped forever so the client self-heals:
// a GC'd overlay or a rolled-forward base (which changes from_ref_sha while
// to_ref_sha stands still, and re-roots the overlay on its next sync) is picked
// up within one TTL instead of never.
const StateTTL = 15 * time.Minute

// State is the last SYNC outcome for a working copy — the dedup key the HEAD
// watcher checks before doing anything.
//
// It lives in .git/ rather than in memory because every open agent session runs
// its own `codastre serve` HEAD watcher against the same working copy: an
// in-process guard dedups one watcher, a file dedups all of them. .git/ is also
// never committed and dies with the clone, which is exactly the lifetime we want.
type State struct {
	IndexID  string    `json:"index_id"`
	ToRef    string    `json:"to_ref"`
	ToSHA    string    `json:"to_sha"`
	SyncedAt time.Time `json:"synced_at"`
	// Status of the attempt for this ref pair (search-effectiveness C). Empty in
	// files written before it, which read as Done.
	Status string `json:"status,omitempty"`
	// SentSHA is the commit actually sent when it differs from ToSHA (HEAD): an
	// unpushed HEAD is synced at its newest pushed ancestor, since the server can
	// only read commits it can fetch. ToSHA stays HEAD — it is the dedup key.
	SentSHA string `json:"sent_sha,omitempty"`
}

// SentOrHead is the commit the recorded attempt actually sent.
func (st *State) SentOrHead() string {
	if st.SentSHA != "" {
		return st.SentSHA
	}
	return st.ToSHA
}

// Attempt statuses, each with its own suppression window. Every caller that
// dedups — the HEAD watchers of N agent sessions and every `codastre query`
// eager sync, often fired in parallel — reads the same file, so the windows are
// what keep one commit from producing a burst of identical SYNCs.
const (
	// Done: handled — synced, or nothing to sync (base branch, base commit,
	// repo not registered, no ready base, HEAD not pushed). StateTTL.
	Done = "done"
	// Pending: an attempt is in flight. Parallel callers wait it out rather
	// than send their own; a crashed attempt stops suppressing after the window.
	Pending = "pending"
	// Failed: the last attempt errored. Back off instead of retrying (and,
	// for a query, waiting out the eager-sync budget) on every call.
	Failed = "failed"
	// Disabled: the server has branch sync turned off for this repo/caller
	// (cmd/sync_capability.go). Unlike the others it suppresses every ref, not just
	// the recorded pair, for StateTTL — then the next attempt asks again, so
	// re-enabling on the server is picked up within one window.
	Disabled = "disabled"
)

const (
	pendingWindow = time.Minute
	failedBackoff = 2 * time.Minute
)

func statePath(repoRoot string) string {
	return filepath.Join(repoRoot, ".git", "codastre-sync-state.json")
}

// ReadState returns the recorded state, or nil when there is none (or it is
// unreadable/corrupt — a missing dedup hint only costs one redundant SYNC).
func ReadState(repoRoot string) *State {
	raw, err := os.ReadFile(statePath(repoRoot))
	if err != nil {
		return nil
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil
	}
	return &st
}

// WriteState records the outcome atomically (temp + rename) so a concurrent
// watcher never reads a half-written file. Errors are returned but callers treat
// them as non-fatal: an unrecorded sync means one extra SYNC later, not a failure.
func WriteState(repoRoot string, st State) error {
	path := statePath(repoRoot)
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".codastre-sync-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// IsRedundant reports whether the ref pair was already handled recently
// enough to skip. A different branch, a new commit, or an expired record all sync
// again. Deliberately keyed on the refs alone, not IndexID: the check has to run
// before any network call (that is the point — a redundant SYNC should cost zero
// requests), and a working copy maps to exactly one repo and base index.
func IsRedundant(st *State, toRef, toSHA string, now time.Time) bool {
	if st == nil || st.ToSHA == "" {
		return false
	}
	if st.ToRef != toRef || st.ToSHA != toSHA {
		return false
	}
	window := StateTTL
	switch st.Status {
	case Pending:
		window = pendingWindow
	case Failed:
		window = failedBackoff
	}
	return now.Sub(st.SyncedAt) < window
}

// DisabledStatus is the SYNC no-op status of a gated call.
const DisabledStatus = "sync_disabled"

// DisabledRecently reports whether the server said branch sync is off within
// the last window. It is keyed on the working copy, not the ref pair: the policy
// is about the repo and the caller, so a new branch or commit does not reopen it.
func DisabledRecently(st *State, now time.Time) bool {
	return st != nil && st.Status == Disabled && now.Sub(st.SyncedAt) < StateTTL
}
