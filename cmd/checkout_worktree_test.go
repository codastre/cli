package cmd

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/codastre/cli/internal/checkouts"
	"github.com/spf13/cobra"
)

const bareOrigin = "git@github.com:acme/api.git"

// bareContainer builds a worktree-first layout at root/api: a bare repository
// with a `master` worktree on the default branch and an `a-feat` worktree that
// sorts before it, so picking the first worktree by path would be wrong.
// dotBare stores the repository in .bare behind a `gitdir:` file instead of a
// bare .git directory; both layouts are common.
func bareContainer(t *testing.T, root string, dotBare bool) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src")
	if err := os.MkdirAll(filepath.Join(src, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, src, "init", "-q", "-b", "master")
	if err := os.WriteFile(filepath.Join(src, "app", "x.rb"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, src, "add", ".")
	runGit(t, src, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "init")

	container := filepath.Join(root, "api")
	if err := os.MkdirAll(container, 0o755); err != nil {
		t.Fatal(err)
	}
	if dotBare {
		runGit(t, container, "clone", "-q", "--bare", src, ".bare")
		if err := os.WriteFile(filepath.Join(container, ".git"), []byte("gitdir: ./.bare\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		runGit(t, container, "clone", "-q", "--bare", src, ".git")
	}
	runGit(t, container, "remote", "set-url", "origin", bareOrigin)
	runGit(t, container, "worktree", "add", "-q", "-b", "feat", filepath.Join(container, "a-feat"))
	runGit(t, container, "worktree", "add", "-q", filepath.Join(container, "master"), "master")
	return container
}

func sameDir(t *testing.T, got, want string) bool {
	t.Helper()
	g, _ := filepath.EvalSymlinks(got)
	w, _ := filepath.EvalSymlinks(want)
	return g == w
}

func TestFindRepos_BareContainerResolvesToDefaultBranchWorktree(t *testing.T) {
	for name, dotBare := range map[string]bool{"bare .git dir": false, ".bare + gitdir file": true} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			container := bareContainer(t, root, dotBare)

			got := foundURLs(t, root, 2)
			dir, ok := got["github.com/acme/api"]
			if !ok {
				t.Fatalf("bare container not found: %v", got)
			}
			// The container has no files; hydration must read from the worktree.
			if !sameDir(t, dir, filepath.Join(container, "master")) {
				t.Fatalf("acme/api resolved to %s, want the master worktree", dir)
			}
			if len(got) != 1 {
				t.Errorf("found %d repos, want 1: %v", len(got), got)
			}
		})
	}
}

func TestRepoAt_BareWithoutWorktreeIsRejected(t *testing.T) {
	root := t.TempDir()
	container := bareContainer(t, root, false)
	for _, wt := range []string{"master", "a-feat"} {
		runGit(t, container, "worktree", "remove", "--force", filepath.Join(container, wt))
	}
	if _, _, err := repoAt(container); !errors.Is(err, errBareNoWorktree) {
		t.Fatalf("err = %v, want errBareNoWorktree", err)
	}
}

func TestDirMatchesRepo_BareContainerIsStale(t *testing.T) {
	container := bareContainer(t, t.TempDir(), false)
	if dirMatchesRepo(container, "github.com/acme/api") {
		t.Error("a bare container must not count as a valid checkout")
	}
	if !dirMatchesRepo(filepath.Join(container, "master"), "github.com/acme/api") {
		t.Error("the master worktree should count as a valid checkout")
	}
}

func TestCheckoutScan_ReplacesRegisteredBareContainer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	container := bareContainer(t, root, false)
	// What `scan` registered before this fix: the container itself.
	if err := checkouts.Remember("github.com/acme/api", container); err != nil {
		t.Fatal(err)
	}

	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	if err := runCheckoutScan(cmd, []string{root}); err != nil {
		t.Fatal(err)
	}
	dir, _ := checkouts.Lookup("github.com/acme/api")
	if !sameDir(t, dir, filepath.Join(container, "master")) {
		t.Fatalf("registry points at %s, want the master worktree", dir)
	}
}

func TestCheckoutSet_AcceptsExplicitLinkedWorktree(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := scanFixture(t)
	wt := filepath.Join(root, "api-wt")

	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := runCheckoutSet(cmd, []string{wt}); err != nil {
		t.Fatal(err)
	}
	dir, _ := checkouts.Lookup("github.com/acme/api")
	if !sameDir(t, dir, wt) {
		t.Fatalf("registry points at %s, want %s", dir, wt)
	}
	// set replaces, so pointing back at the main clone moves the entry.
	if err := runCheckoutSet(cmd, []string{filepath.Join(root, "api")}); err != nil {
		t.Fatal(err)
	}
	if dir, _ := checkouts.Lookup("github.com/acme/api"); !sameDir(t, dir, filepath.Join(root, "api")) {
		t.Fatalf("registry points at %s after re-set, want the main clone", dir)
	}
}

func TestParseWorktrees_DropsBareEntry(t *testing.T) {
	got := parseWorktrees("worktree /src/api\nbare\n\n" +
		"worktree /src/api/master\nHEAD abc\nbranch refs/heads/master\n\n" +
		"worktree /src/api/tmp\nHEAD def\ndetached\n")
	if len(got) != 2 || got[0].branch != "master" || got[1].branch != "" {
		t.Fatalf("parseWorktrees = %+v", got)
	}
}
