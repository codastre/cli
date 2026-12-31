package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/termui"
)

func checkPathForApps(t *testing.T, shellFinds func(current string) string) string {
	t.Helper()
	dir := t.TempDir()
	current := filepath.Join(dir, "codastre")
	writeTestFile(t, current, "#!/bin/sh\n")
	resolved, _ := filepath.EvalSymlinks(current)
	origExe, origLookup := currentExecutable, loginShellCodastre
	t.Cleanup(func() { currentExecutable, loginShellCodastre = origExe, origLookup })
	currentExecutable = func() (string, error) { return resolved, nil }
	loginShellCodastre = func(context.Context, string) string { return shellFinds(resolved) }
	t.Setenv("SHELL", "/bin/zsh")

	out := &bytes.Buffer{}
	setupPathForApps(&prompter{out: out, style: termui.NewStyle(out)})
	return out.String()
}

func TestSetupPathForAppsWhenTheLoginShellFindsThisCodastre(t *testing.T) {
	got := checkPathForApps(t, func(current string) string { return current })
	if !strings.Contains(got, "codastre is on PATH for your apps") {
		t.Fatalf("want an ok line, got:\n%s", got)
	}
}

func TestSetupPathForAppsWhenTheLoginShellDoesNotFindCodastre(t *testing.T) {
	got := checkPathForApps(t, func(string) string { return "" })
	if !strings.Contains(got, "your apps won't find codastre") || !strings.Contains(got, "export PATH=") {
		t.Fatalf("want a warning with the fix, got:\n%s", got)
	}
}

func TestLastAbsolutePathSkipsShellNoise(t *testing.T) {
	got := lastAbsolutePath("[oh-my-zsh] It's time to update!\n/Users/x/.local/bin/codastre\n")
	if got != "/Users/x/.local/bin/codastre" {
		t.Fatalf("lastAbsolutePath = %q", got)
	}
}

func TestAppLaunchEnvLeavesOutOurPath(t *testing.T) {
	t.Setenv("PATH", "/tmp/installer-only/bin:/usr/bin")
	t.Setenv("HOME", "/Users/someone")
	env := strings.Join(appLaunchEnv(), "\n")
	if strings.Contains(env, "PATH=") || !strings.Contains(env, "HOME=/Users/someone") {
		t.Fatalf("appLaunchEnv must keep HOME and drop PATH, got:\n%s", env)
	}
}

func checkPathWithARealLoginShell(t *testing.T, profile string) string {
	t.Helper()
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("needs /bin/bash")
	}
	home := t.TempDir()
	installDir := filepath.Join(home, "codastre-bin")
	writeTestFile(t, filepath.Join(installDir, "codastre"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(installDir, "codastre"), 0o755); err != nil {
		t.Fatal(err)
	}
	if profile != "" {
		writeTestFile(t, filepath.Join(home, ".bash_profile"), strings.ReplaceAll(profile, "INSTALL_DIR", installDir))
	}
	resolved, _ := filepath.EvalSymlinks(filepath.Join(installDir, "codastre"))
	origExe := currentExecutable
	t.Cleanup(func() { currentExecutable = origExe })
	currentExecutable = func() (string, error) { return resolved, nil }
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("PATH", installDir+":/usr/bin:/bin")

	out := &bytes.Buffer{}
	setupPathForApps(&prompter{out: out, style: termui.NewStyle(out)})
	return out.String()
}

func TestSetupPathForAppsWithARealLoginShellThatAddsTheFolder(t *testing.T) {
	got := checkPathWithARealLoginShell(t, `export PATH="INSTALL_DIR:$PATH"`+"\n")
	if !strings.Contains(got, "codastre is on PATH for your apps") {
		t.Fatalf("want an ok line, got:\n%s", got)
	}
}

func TestSetupPathForAppsIgnoresOurOwnPathWithARealLoginShell(t *testing.T) {
	got := checkPathWithARealLoginShell(t, "")
	if !strings.Contains(got, "your apps won't find codastre") {
		t.Fatalf("setup's own PATH has the folder but the profile doesn't; want a warning, got:\n%s", got)
	}
}
