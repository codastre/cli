package cmd

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeInstall(t *testing.T, dir, version string) string {
	t.Helper()
	path := filepath.Join(dir, binaryName)
	writeTestFile(t, path, "#!/bin/sh\necho 'codastre "+version+"'\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func withoutExtraInstallDirs(t *testing.T) {
	t.Helper()
	original := extraInstallDirs
	t.Cleanup(func() { extraInstallDirs = original })
	extraInstallDirs = nil
}

func TestFindOtherInstallsFlagsCopiesThatShadowThisOne(t *testing.T) {
	withoutExtraInstallDirs(t)
	root := t.TempDir()
	goBin, current, later := filepath.Join(root, "gobin"), filepath.Join(root, "local"), filepath.Join(root, "later")
	old := fakeInstall(t, goBin, "0.11.1")
	this := fakeInstall(t, current, "0.27.0-beta.1")
	fakeInstall(t, later, "0.20.0")
	thisResolved, _ := filepath.EvalSymlinks(this)

	others := findOtherInstalls(thisResolved, []string{goBin, current, later})

	if len(others) != 2 {
		t.Fatalf("want 2 other installs, got %+v", others)
	}
	if others[0].path != old || !others[0].shadowsUs || others[0].version != "0.11.1" {
		t.Errorf("the copy earlier in PATH should shadow this one: %+v", others[0])
	}
	if others[1].shadowsUs {
		t.Errorf("a copy later in PATH does not shadow this one: %+v", others[1])
	}
}

func TestFindOtherInstallsIgnoresThisBinaryAndDuplicates(t *testing.T) {
	withoutExtraInstallDirs(t)
	dir := t.TempDir()
	this := fakeInstall(t, dir, "0.27.0-beta.1")
	thisResolved, _ := filepath.EvalSymlinks(this)

	if others := findOtherInstalls(thisResolved, []string{dir, dir}); len(others) != 0 {
		t.Fatalf("want none, got %+v", others)
	}
}

func withTemporaryDirs(t *testing.T, dirs ...string) {
	t.Helper()
	original := temporaryDirs
	t.Cleanup(func() { temporaryDirs = original })
	temporaryDirs = func() []string { return dirs }
}

func TestSetupOtherInstallsLinksWhatTheUserConfirmsToThisBinary(t *testing.T) {
	withoutExtraInstallDirs(t)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	old := fakeInstall(t, filepath.Join(root, "gobin"), "0.11.1")
	this := filepath.Join(root, "local", binaryName)
	t.Setenv("PATH", filepath.Dir(old)+string(os.PathListSeparator)+filepath.Dir(this))
	fakeInstall(t, filepath.Dir(this), "0.27.0-beta.1")
	original := currentExecutable
	t.Cleanup(func() { currentExecutable = original })
	currentExecutable = func() (string, error) { return this, nil }
	withTemporaryDirs(t)

	out := &bytes.Buffer{}
	p := &prompter{in: bufio.NewReader(strings.NewReader("1\n")), out: out}
	if err := setupOtherInstalls(p); err != nil {
		t.Fatal(err)
	}

	if target, err := os.Readlink(old); err != nil || target != this {
		t.Fatalf("the old path should now link to this binary, got %q, %v\n%s", target, err, out)
	}
	if strings.Contains(out.String(), "hash -r") || !strings.Contains(out.String(), "updated "+old) {
		t.Fatalf("no new terminal should be needed:\n%s", out)
	}
}

func TestPointInstallAtCopiesATemporaryBinary(t *testing.T) {
	dir := t.TempDir()
	current := fakeInstall(t, filepath.Join(dir, "current"), "0.31.0")
	old := fakeInstall(t, filepath.Join(dir, "old"), "0.11.1")
	resolved, _ := filepath.EvalSymlinks(current)
	resolvedDir, _ := filepath.EvalSymlinks(dir)
	withTemporaryDirs(t, resolvedDir)

	if err := pointInstallAt(old, resolved); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(old); err != nil || info.Mode()&os.ModeSymlink != 0 || !isExecutableFile(old) {
		t.Fatalf("a temporary binary should be copied, not linked: %v %v", info, err)
	}
	if !strings.Contains(installVersion(old), "0.31.0") {
		t.Fatalf("the old path should run the new version, got %q", installVersion(old))
	}
}

func TestStableLinkTargetAvoidsTheVersionedCellarPath(t *testing.T) {
	if got := stableLinkTarget("/opt/homebrew/Cellar/codastre/0.30.0/bin/codastre"); got != "/opt/homebrew/bin/codastre" {
		t.Fatalf("got %s", got)
	}
	if got := stableLinkTarget("/Users/me/.local/bin/codastre"); got != "/Users/me/.local/bin/codastre" {
		t.Fatalf("got %s", got)
	}
}

func TestSetupOtherInstallsNeverTouchesUnderYes(t *testing.T) {
	withoutExtraInstallDirs(t)
	root := t.TempDir()
	old := fakeInstall(t, filepath.Join(root, "gobin"), "0.11.1")
	this := fakeInstall(t, filepath.Join(root, "local"), "0.27.0-beta.1")
	t.Setenv("PATH", filepath.Dir(old)+string(os.PathListSeparator)+filepath.Dir(this))
	original := currentExecutable
	t.Cleanup(func() { currentExecutable = original })
	currentExecutable = func() (string, error) { return filepath.EvalSymlinks(this) }

	out := &bytes.Buffer{}
	if err := setupOtherInstalls(&prompter{out: out, yes: true}); err != nil {
		t.Fatal(err)
	}

	if info, _ := os.Lstat(old); info.Mode()&os.ModeSymlink != 0 || !strings.Contains(out.String(), old) {
		t.Fatalf("--yes must keep the copy and print how to replace it:\n%s", out)
	}
}
