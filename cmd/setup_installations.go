package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const binaryName = "codastre"

var extraInstallDirs = []string{"~/go/bin", "~/.local/bin", "~/bin", "/usr/local/bin", "/opt/homebrew/bin"}

type otherInstall struct {
	path      string
	version   string
	viaBrew   bool
	shadowsUs bool
}

var currentExecutable = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

func setupOtherInstalls(p *prompter) error {
	current, err := currentExecutable()
	if err != nil {
		return nil
	}
	others := findOtherInstalls(current, filepath.SplitList(os.Getenv("PATH")))
	if len(others) == 0 {
		fmt.Fprintln(p.out, p.style.ok("no other codastre installs"))
		return nil
	}

	fmt.Fprintf(p.out, "%s\n", p.style.warn(fmt.Sprintf("found %s besides this one (%s):",
		countLabel(len(others), "other codastre install"), current)))
	for _, other := range others {
		note := ""
		if other.shadowsUs {
			note = p.style.dim(" — runs instead of this one (earlier in PATH)")
		}
		fmt.Fprintf(p.out, "  %s  %s%s\n", other.path, p.style.dim(other.version), note)
	}
	fmt.Fprintln(p.out)

	if p.yes {
		fmt.Fprintln(p.out, p.style.dim("--yes doesn't delete other installs. Remove them yourself:"))
		for _, other := range others {
			fmt.Fprintln(p.out, "  "+removeCommand(other))
		}
		return nil
	}

	for _, other := range others {
		if !p.confirm(fmt.Sprintf("Remove %s?", other.path)) {
			if other.shadowsUs {
				fmt.Fprintln(p.out, p.style.warn("kept — your shell will keep running the old version"))
			}
			continue
		}
		if err := removeInstall(p, other); err != nil {
			fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("could not remove %s: %v", other.path, err)))
			continue
		}
		fmt.Fprintln(p.out, p.style.ok("removed "+other.path))
	}
	fmt.Fprintln(p.out, p.style.dim("Open a new terminal (or run `hash -r`) so your shell forgets the old path."))
	return nil
}

func findOtherInstalls(current string, pathDirs []string) []otherInstall {
	seen := map[string]bool{current: true}
	var others []otherInstall
	currentSeenInPath := false
	for i, dir := range append(append([]string{}, pathDirs...), extraInstallDirs...) {
		inPath := i < len(pathDirs)
		candidate := filepath.Join(expandHome(dir), binaryName)
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			continue
		}
		if resolved == current {
			if inPath {
				currentSeenInPath = true
			}
			continue
		}
		if seen[resolved] || !isExecutableFile(resolved) {
			continue
		}
		seen[resolved] = true
		others = append(others, otherInstall{
			path:      candidate,
			version:   installVersion(candidate),
			viaBrew:   strings.Contains(resolved, "/Cellar/"),
			shadowsUs: inPath && !currentSeenInPath,
		})
	}
	return others
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func installVersion(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return "unknown version"
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return line
}

var runSudoRemove = func(p *prompter, path string) error {
	sudo := exec.Command("sudo", "rm", "-f", path)
	sudo.Stdin, sudo.Stdout, sudo.Stderr = p.terminal, p.screen, p.screen
	return sudo.Run()
}

func removeInstall(p *prompter, other otherInstall) error {
	if other.viaBrew {
		return fmt.Errorf("installed with Homebrew — run `brew uninstall codastre`")
	}
	err := os.Remove(other.path)
	if errors.Is(err, fs.ErrPermission) {
		fmt.Fprintln(p.out, p.style.dim("needs your password (sudo rm -f "+other.path+")"))
		return runSudoRemove(p, other.path)
	}
	return err
}

func removeCommand(other otherInstall) string {
	if other.viaBrew {
		return "brew uninstall codastre"
	}
	return "rm -f " + other.path
}
