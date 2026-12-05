package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// fakeClaudeDesktop points Desktop detection at temp dirs, so tests never see
// the Claude app of the machine running them. It returns the code dir that
// addDesktopBinary fills.
func fakeClaudeDesktop(t *testing.T, appInstalled bool) string {
	t.Helper()
	origApps, origCode := claudeDesktopAppPaths, claudeDesktopCodeDir
	t.Cleanup(func() { claudeDesktopAppPaths, claudeDesktopCodeDir = origApps, origCode })
	root := t.TempDir()
	app := filepath.Join(root, "Claude.app")
	if appInstalled {
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	codeDir := filepath.Join(root, "claude-code")
	claudeDesktopAppPaths = func() []string { return []string{app} }
	claudeDesktopCodeDir = func() string { return codeDir }
	return codeDir
}

func addDesktopBinary(t *testing.T, codeDir, version string) string {
	t.Helper()
	dir := filepath.Join(codeDir, version, "5af865b9901c", "claude.app", "Contents", "MacOS")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestDesktopClaudeBinaryPicksTheNewestVersion(t *testing.T) {
	codeDir := fakeClaudeDesktop(t, true)
	addDesktopBinary(t, codeDir, "2.1.9")
	want := addDesktopBinary(t, codeDir, "2.1.309")
	addDesktopBinary(t, codeDir, "2.1.10")
	// A newer version still downloading has no binary yet; junk is ignored.
	for _, d := range []string{"2.2.0/abc", "notes"} {
		if err := os.MkdirAll(filepath.Join(codeDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := desktopClaudeBinary()
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestDesktopClaudeBinaryWithoutDownload(t *testing.T) {
	fakeClaudeDesktop(t, true)
	if _, err := desktopClaudeBinary(); err == nil {
		t.Fatal("want an error when Desktop hasn't downloaded Claude Code")
	}
}

func TestResolveClaudeBinaryPrefersPath(t *testing.T) {
	fakeClaude(t, true)
	addDesktopBinary(t, fakeClaudeDesktop(t, true), "2.1.309")
	if bin, desktop, err := resolveClaudeBinary(); err != nil || desktop || bin != "/usr/local/bin/claude" {
		t.Fatalf("got %q desktop=%v err=%v", bin, desktop, err)
	}
}

func TestInstallClaudePluginUsesTheDesktopBinary(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	t.Setenv("HOME", t.TempDir())
	calls := fakeClaude(t, false)
	bin := addDesktopBinary(t, fakeClaudeDesktop(t, true), "2.1.309")
	var ran []string
	inner := commandRunner
	commandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		ran = append(ran, name)
		return inner(ctx, name, args...)
	}

	out := &bytes.Buffer{}
	c := &cobra.Command{}
	c.SetOut(out)
	if !installClaudePlugin(c, srv.URL) {
		t.Fatalf("want the plugin installed through Desktop's claude:\n%s", out)
	}
	for _, name := range ran {
		if name != bin {
			t.Fatalf("ran %q, want Desktop's %q", name, bin)
		}
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "plugin install codastre@") ||
		!strings.Contains(out.String(), "Claude Code Desktop bundles") {
		t.Fatalf("calls %q, output:\n%s", *calls, out)
	}
}

func TestAgentOptionsPreselectsDesktopWhenOnlyTheAppIsInstalled(t *testing.T) {
	isolateMCPConfigHome(t)
	fakeSetupLookPath(t, "claude", "codex", "opencode", "pi")
	fakeClaudeDesktop(t, true)
	options, preselected := agentOptions()
	agent := setupAgents[preselected]
	if agent.label != "Claude Code Desktop" || agent.target != "claude" || options[preselected].hint != "installed" {
		t.Fatalf("want Claude Code Desktop preselected, got %d %+v", preselected, options)
	}
}

func TestCheckClaudeCode(t *testing.T) {
	fakeClaude(t, false)
	codeDir := fakeClaudeDesktop(t, false)
	if _, found := checkClaudeCode(); found {
		t.Fatal("no Claude anywhere: the finding must be skipped")
	}

	codeDir = fakeClaudeDesktop(t, true)
	if f, found := checkClaudeCode(); !found || f.ok || !f.warning {
		t.Fatalf("app without its Claude Code should warn, got %+v", f)
	}

	addDesktopBinary(t, codeDir, "2.1.309")
	if f, _ := checkClaudeCode(); !f.ok || !strings.Contains(f.detail, "Claude Code Desktop") {
		t.Fatalf("Desktop-only should pass, got %+v", f)
	}

	fakeClaude(t, true)
	if f, _ := checkClaudeCode(); !f.ok || f.detail != "/usr/local/bin/claude" {
		t.Fatalf("CLI should pass with its path, got %+v", f)
	}
}

func TestInstallClaudePluginAsksToOpenTheCodeTabFirst(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	t.Setenv("HOME", t.TempDir())
	calls := fakeClaude(t, false)
	fakeClaudeDesktop(t, true)

	out := &bytes.Buffer{}
	c := &cobra.Command{}
	c.SetOut(out)
	if installClaudePlugin(c, srv.URL) || len(*calls) != 0 {
		t.Fatalf("nothing to run the install with, yet calls=%q", *calls)
	}
	if !strings.Contains(out.String(), "open its Code tab once") {
		t.Fatalf("output:\n%s", out)
	}
}
