package cmd

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRepoDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestBranchSyncDisabledReadsCheckoutState(t *testing.T) {
	root := newRepoDir(t)
	co := localCheckout{root: root, branch: "feat/b", head: "bbb"}
	if branchSyncDisabled(co, true) {
		t.Fatal("no state yet: want enabled")
	}
	recordSyncDisabled(syncRecorder{log: io.Discard, root: root, toName: "feat/a", toSHA: "aaa"}, "idx")
	if !branchSyncDisabled(co, true) {
		t.Fatal("recorded on another branch: want disabled for the whole checkout")
	}
	if branchSyncDisabled(co, false) {
		t.Fatal("a query not targeting the checkout is never affected")
	}
}

// With branch sync off, doctor must not advise `codastre sync --once` (it would
// do nothing) nor warn about an operator's deliberate choice.
func TestIndexLagVerdictSyncOff(t *testing.T) {
	f := indexLag{branch: "feat/x", head: "h", baseRef: "main", baseSHA: "b", ahead: 40, syncOff: true}.verdict()
	if !f.ok {
		t.Fatalf("want informational, got warning: %s", f.detail)
	}
	if want := "branch sync is disabled"; !strings.Contains(f.detail, want) {
		t.Fatalf("detail %q lacks %q", f.detail, want)
	}
}
