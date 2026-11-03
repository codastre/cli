package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func makeClone(t *testing.T, dir, remote string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", remote}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestFoldersWithReposCountsAndOrdersByRepoCount(t *testing.T) {
	home := t.TempDir()
	makeClone(t, filepath.Join(home, "small", "one"), "git@github.com:acme/one.git")
	makeClone(t, filepath.Join(home, "big", "a"), "git@github.com:acme/a.git")
	makeClone(t, filepath.Join(home, "big", "b"), "git@github.com:acme/b.git")
	empty := filepath.Join(home, "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}

	folders := foldersWithRepos([]string{
		filepath.Join(home, "small"), filepath.Join(home, "big"), empty,
		filepath.Join(home, "missing"), filepath.Join(home, "big"),
	})

	if len(folders) != 2 {
		t.Fatalf("want 2 folders with repos, got %+v", folders)
	}
	if filepath.Base(folders[0].dir) != "big" || folders[0].repos != 2 || folders[1].repos != 1 {
		t.Fatalf("want big (2) before small (1), got %+v", folders)
	}
}
