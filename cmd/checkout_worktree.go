package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Worktree-first layouts keep one bare repository per repo and every branch in
// its own linked worktree:
//
//	~/src/api/.git      bare (core.bare=true), or a `gitdir: ./.bare` file
//	~/src/api/master    linked worktree
//	~/src/api/feat-x    linked worktree
//
// The container has a `.git` and an origin, so it looks like a clone, but it
// has no working tree: registering it makes every snippet read miss with
// file_not_found_in_checkout. The files live in the worktrees, so a bare
// container resolves to the worktree on its default branch instead.

var errBareNoWorktree = errors.New("bare repository with no worktree to read files from")

// isBareRepo reports whether git sees dir as a repository with no working tree.
func isBareRepo(dir string) bool {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--is-bare-repository").Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

type worktreeEntry struct {
	path   string
	branch string // short name; "" when detached
}

// bareWorktree picks the worktree of a bare repository to hydrate from: the
// one on the repo's default branch, else one on main/master, else one in a
// main/master folder, else the first by path. Worktrees whose directory is gone
// are skipped, since reading from them would fail the same way the bare root does.
func bareWorktree(bare string) (string, error) {
	out, err := exec.Command("git", "-C", bare, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return "", errBareNoWorktree
	}
	var candidates []worktreeEntry
	for _, wt := range parseWorktrees(string(out)) {
		if info, err := os.Stat(wt.path); err == nil && info.IsDir() {
			candidates = append(candidates, wt)
		}
	}
	if len(candidates) == 0 {
		return "", errBareNoWorktree
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].path < candidates[j].path })

	defaultBranch := bareDefaultBranch(bare)
	preferences := []func(worktreeEntry) bool{
		func(w worktreeEntry) bool { return defaultBranch != "" && w.branch == defaultBranch },
		func(w worktreeEntry) bool { return w.branch == "main" || w.branch == "master" },
		func(w worktreeEntry) bool {
			base := filepath.Base(w.path)
			return base == "main" || base == "master"
		},
	}
	for _, prefer := range preferences {
		for _, wt := range candidates {
			if prefer(wt) {
				return wt.path, nil
			}
		}
	}
	return candidates[0].path, nil
}

// parseWorktrees reads `git worktree list --porcelain`, dropping the bare entry
// itself: it is the container, not a place files can be read from.
func parseWorktrees(porcelain string) []worktreeEntry {
	var out []worktreeEntry
	for _, block := range strings.Split(strings.TrimSpace(porcelain), "\n\n") {
		var wt worktreeEntry
		bare := false
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "worktree "):
				wt.path = strings.TrimPrefix(line, "worktree ")
			case strings.HasPrefix(line, "branch "):
				wt.branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
			case line == "bare":
				bare = true
			}
		}
		if wt.path != "" && !bare {
			out = append(out, wt)
		}
	}
	return out
}

// bareDefaultBranch is the branch HEAD points at. In a bare clone that is the
// remote's default branch, since there are no remote-tracking refs to ask.
func bareDefaultBranch(bare string) string {
	out, err := exec.Command("git", "-C", bare, "symbolic-ref", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
