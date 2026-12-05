package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Claude Code Desktop (the Claude app's Code tab) ships its own `claude`, which
// it downloads on first use to
//
//	~/Library/Application Support/Claude/claude-code/<version>/<hash>/claude.app/Contents/MacOS/claude
//
// and never puts on PATH. It reads the same ~/.claude/settings.json, ~/.claude.json
// and ~/.claude/CLAUDE.md as the CLI, so a plugin installed through that binary
// is the plugin Desktop loads.

// claudeDesktopAppPaths lists where the Claude app may be installed. A var so
// tests point it at a temp dir.
var claudeDesktopAppPaths = func() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	paths := []string{"/Applications/Claude.app"}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, "Applications", "Claude.app"))
	}
	return paths
}

// claudeDesktopCodeDir is where Desktop keeps its bundled Claude Code versions.
var claudeDesktopCodeDir = func() string {
	home, err := os.UserHomeDir()
	if runtime.GOOS != "darwin" || err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Claude", "claude-code")
}

// claudeDesktopInstalled reports whether the Claude app is on this machine.
func claudeDesktopInstalled() bool {
	for _, path := range claudeDesktopAppPaths() {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// desktopClaudeBinary returns the newest `claude` Desktop has downloaded.
func desktopClaudeBinary() (string, error) {
	root := claudeDesktopCodeDir()
	if root == "" {
		return "", errors.New("no Claude Code Desktop on this platform")
	}
	versions, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	var names []string
	for _, v := range versions {
		if v.IsDir() && parseVersion(v.Name()) != nil {
			names = append(names, v.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return versionLess(names[j], names[i]) })
	for _, name := range names {
		matches, _ := filepath.Glob(filepath.Join(root, name, "*", "claude.app", "Contents", "MacOS", "claude"))
		for _, bin := range matches {
			if info, err := os.Stat(bin); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
				return bin, nil
			}
		}
	}
	return "", fmt.Errorf("no Claude Code binary under %s", root)
}

func parseVersion(s string) []int {
	parts := strings.Split(s, ".")
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		nums[i] = n
	}
	return nums
}

func versionLess(a, b string) bool {
	va, vb := parseVersion(a), parseVersion(b)
	for i := 0; i < len(va) && i < len(vb); i++ {
		if va[i] != vb[i] {
			return va[i] < vb[i]
		}
	}
	return len(va) < len(vb)
}

// resolveClaudeBinary finds a `claude` to run plugin commands with: the one on
// PATH, else the one Claude Code Desktop bundles. desktop reports the latter.
func resolveClaudeBinary() (bin string, desktop bool, err error) {
	if bin, err := claudeLookPath(); err == nil {
		return bin, false, nil
	}
	if bin, err := desktopClaudeBinary(); err == nil {
		return bin, true, nil
	}
	return "", false, errors.New("`claude` not found on PATH and no Claude Code Desktop binary")
}
