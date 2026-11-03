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
	if others[0].path != old || !others[0].shadowsUs || others[0].version != "codastre 0.11.1" {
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

func TestSetupOtherInstallsRemovesWhatTheUserConfirms(t *testing.T) {
	withoutExtraInstallDirs(t)
	root := t.TempDir()
	old := fakeInstall(t, filepath.Join(root, "gobin"), "0.11.1")
	this := fakeInstall(t, filepath.Join(root, "local"), "0.27.0-beta.1")
	t.Setenv("PATH", filepath.Dir(old)+string(os.PathListSeparator)+filepath.Dir(this))
	original := currentExecutable
	t.Cleanup(func() { currentExecutable = original })
	currentExecutable = func() (string, error) { return filepath.EvalSymlinks(this) }

	out := &bytes.Buffer{}
	p := &prompter{in: bufio.NewReader(strings.NewReader("y\n")), out: out}
	if err := setupOtherInstalls(p); err != nil {
		t.Fatal(err)
	}

	if fileExists(old) || !strings.Contains(out.String(), "removed "+old) {
		t.Fatalf("old copy should be removed:\n%s", out)
	}
}

func TestSetupOtherInstallsNeverDeletesUnderYes(t *testing.T) {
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

	if !fileExists(old) || !strings.Contains(out.String(), "rm -f "+old) {
		t.Fatalf("--yes must keep the copy and print how to remove it:\n%s", out)
	}
}
