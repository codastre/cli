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

	"github.com/codastre/cli/internal/buildinfo"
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
		fmt.Fprintln(p.out, p.style.ok("no other Codastre install"))
		return nil
	}

	title := "found another Codastre install:"
	if len(others) > 1 {
		title = fmt.Sprintf("found %d other Codastre installs:", len(others))
	}
	fmt.Fprintln(p.out, p.style.warn(title))
	for _, other := range others {
		fmt.Fprintf(p.out, "    • %s  %s\n", displayPath(other.path), p.style.dim(versionLabel(other.version)))
	}

	var updatable []otherInstall
	for _, other := range others {
		if other.viaBrew {
			fmt.Fprintln(p.out, p.style.dim("  "+displayPath(other.path)+" came from Homebrew: run `brew uninstall codastre` to remove it"))
			continue
		}
		updatable = append(updatable, other)
	}
	if len(updatable) == 0 {
		return nil
	}

	target := thisVersionName()
	if p.yes {
		fmt.Fprintln(p.out, p.style.dim("--yes doesn't change them. To update them yourself:"))
		for _, other := range updatable {
			fmt.Fprintln(p.out, "  "+replaceCommand(other, current))
		}
		return nil
	}

	question, yes, no := "Can I update it?", "Yes, update it to "+target, "No, keep the old one"
	if len(updatable) > 1 {
		question, yes, no = "Can I update them?", "Yes, update them to "+target, "No, keep the old ones"
	}
	update := p.chooseYes(question,
		option{label: yes, hint: "`codastre` then runs this version everywhere"},
		option{label: no})
	if !update {
		for _, other := range updatable {
			if other.shadowsUs {
				fmt.Fprintln(p.out, p.style.warn("kept: `codastre` still runs the old one ("+versionLabel(other.version)+")"))
			}
		}
		return nil
	}
	for _, other := range updatable {
		if err := replaceInstall(p, other, current); err != nil {
			fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("could not update %s: %v", displayPath(other.path), err)))
			continue
		}
		fmt.Fprintln(p.out, p.style.ok(fmt.Sprintf("updated %s to %s", displayPath(other.path), target)))
	}
	return nil
}

func versionLabel(version string) string {
	if version == "" {
		return "version unknown"
	}
	return "version " + version
}

func thisVersionName() string {
	version, _, _ := buildinfo.Resolve()
	if version == "" || version == "dev" {
		return "this build"
	}
	return version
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
		return ""
	}
	fields := strings.Fields(string(output))
	if len(fields) < 2 || fields[0] != binaryName || fields[1] == "dev" {
		return ""
	}
	return fields[1]
}

var runSudo = func(p *prompter, args ...string) error {
	sudo := exec.Command("sudo", args...)
	sudo.Stdin, sudo.Stdout, sudo.Stderr = p.terminal, p.screen, p.screen
	return sudo.Run()
}

func replaceInstall(p *prompter, other otherInstall, current string) error {
	if other.viaBrew {
		return fmt.Errorf("installed with Homebrew — run `brew uninstall codastre`")
	}
	err := pointInstallAt(other.path, current)
	if errors.Is(err, fs.ErrPermission) {
		command := replacementArgs(other.path, current)
		fmt.Fprintln(p.out, p.style.dim("needs your password (sudo "+strings.Join(command, " ")+")"))
		return runSudo(p, command...)
	}
	return err
}

func pointInstallAt(path, current string) error {
	staged := path + ".codastre-new"
	_ = os.Remove(staged)
	if err := stageReplacement(staged, current); err != nil {
		return err
	}
	if err := os.Rename(staged, path); err != nil {
		_ = os.Remove(staged)
		return err
	}
	return nil
}

func stageReplacement(staged, current string) error {
	if !isTemporaryBinary(current) {
		return os.Symlink(stableLinkTarget(current), staged)
	}
	if err := copyFile(current, staged); err != nil {
		return err
	}
	return os.Chmod(staged, 0o755)
}

var temporaryDirs = func() []string {
	dirs := []string{os.TempDir(), "/tmp", "/private/tmp"}
	if resolved, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		dirs = append(dirs, resolved)
	}
	return dirs
}

func isTemporaryBinary(path string) bool {
	for _, dir := range temporaryDirs() {
		if strings.HasPrefix(path, strings.TrimRight(dir, "/")+"/") {
			return true
		}
	}
	return false
}

func replacementArgs(path, current string) []string {
	if isTemporaryBinary(current) {
		return []string{"cp", current, path}
	}
	return []string{"ln", "-sf", stableLinkTarget(current), path}
}

func stableLinkTarget(current string) string {
	if prefix, _, inCellar := strings.Cut(current, "/Cellar/"); inCellar {
		return filepath.Join(prefix, "bin", binaryName)
	}
	return current
}

func replaceCommand(other otherInstall, current string) string {
	if other.viaBrew {
		return "brew uninstall codastre"
	}
	return strings.Join(replacementArgs(other.path, current), " ")
}
