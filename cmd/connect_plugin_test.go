package cmd

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// fakeMarketplaces is what the fake `claude plugin marketplace list --json` prints.
var fakeMarketplaces = "[]"

// fakeClaude stands in for the `claude` binary: it records each invocation and
// fails the ones whose joined args start with a prefix in failOn.
func fakeClaude(t *testing.T, found bool, failOn ...string) *[]string {
	t.Helper()
	var calls []string
	t.Cleanup(func() { fakeMarketplaces = "[]" })
	origRun, origLook, origNode := commandRunner, claudeLookPath, nodeLookPath
	t.Cleanup(func() { commandRunner, claudeLookPath, nodeLookPath = origRun, origLook, origNode })
	origManaged := managedSettingsPath
	t.Cleanup(func() { managedSettingsPath = origManaged })
	managedDir := t.TempDir()
	managedSettingsPath = func() string { return filepath.Join(managedDir, "managed-settings.json") }
	fakeClaudeDesktop(t, false)
	nodeLookPath = func() (string, error) { return "/usr/local/bin/node", nil }
	claudeLookPath = func() (string, error) {
		if !found {
			return "", errors.New("not found")
		}
		return "/usr/local/bin/claude", nil
	}
	commandRunner = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		for _, p := range failOn {
			if strings.HasPrefix(joined, p) {
				return []byte("boom"), errors.New("exit status 1")
			}
		}
		if joined == "plugin marketplace list --json" {
			return []byte(fakeMarketplaces), nil
		}
		return nil, nil
	}
	return &calls
}

func runInstall(t *testing.T, serverURL string) string {
	t.Helper()
	out := &bytes.Buffer{}
	c := &cobra.Command{}
	c.SetOut(out)
	installClaudePlugin(c, serverURL)
	return out.String()
}

func TestInstallClaudePluginAtUserScope(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	calls := fakeClaude(t, true)

	got := runInstall(t, srv.URL)
	want := []string{
		"plugin marketplace list --json",
		"plugin marketplace add https://github.com/acme-private/ai-marketplace.git",
		"plugin install codastre@acme-plugins --scope user",
	}
	if strings.Join(*calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %q, want %q", *calls, want)
	}
	if !strings.Contains(got, "Installed plugin codastre@acme-plugins") {
		t.Fatalf("missing success line:\n%s", got)
	}
}

func TestInstallClaudePluginRefreshesAnAlreadyAddedMarketplace(t *testing.T) {
	// A shared company marketplace, added earlier under another spelling of its
	// source: matched by name, refreshed rather than re-added.
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	calls := fakeClaude(t, true)
	fakeMarketplaces = `[{"name":"other","source":"github","repo":"x/y"},
		{"name":"acme-plugins","source":"github","repo":"acme-private/ai-marketplace"}]`

	got := runInstall(t, srv.URL)
	want := []string{
		"plugin marketplace list --json",
		"plugin marketplace update acme-plugins",
		"plugin install codastre@acme-plugins --scope user",
	}
	if strings.Join(*calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %q, want %q", *calls, want)
	}
	if !strings.Contains(got, "Installed plugin") {
		t.Fatalf("missing success line:\n%s", got)
	}
}

func TestInstallClaudePluginSurvivesAFailedRefresh(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeClaude(t, true, "plugin marketplace update")
	fakeMarketplaces = `[{"name":"acme-plugins"}]`

	if got := runInstall(t, srv.URL); !strings.Contains(got, "Installed plugin") {
		t.Fatalf("an offline refresh must not stop the install:\n%s", got)
	}
}

func TestInstallClaudePluginToleratesExistingMarketplace(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	calls := fakeClaude(t, true, "plugin marketplace add")

	got := runInstall(t, srv.URL)
	if len(*calls) != 3 || !strings.Contains(got, "Installed plugin") {
		t.Fatalf("a failing marketplace add must not stop the install; calls=%q out:\n%s", *calls, got)
	}
}

func TestInstallClaudePluginFailureFallsBackToCommands(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeClaude(t, true, "plugin install")

	got := runInstall(t, srv.URL)
	for _, want := range []string{"warning:", "boom", "claude plugin install codastre@acme-plugins --scope user"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
}

func TestInstallClaudePluginWarnsWithoutNode(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeClaude(t, true)
	nodeLookPath = func() (string, error) { return "", errors.New("not found") }

	got := runInstall(t, srv.URL)
	if !strings.Contains(got, "Installed plugin") || !strings.Contains(got, "warning: `node` not found") {
		t.Fatalf("want install + node warning:\n%s", got)
	}
}

func TestNodeInstallCommands(t *testing.T) {
	cases := []struct {
		goos, goarch string
		brew         bool
		want         string
	}{
		{"darwin", "arm64", true, "brew install node"},
		{"darwin", "amd64", true, "brew install node"},
		{"darwin", "arm64", false, "open https://nodejs.org/en/download"},
		{"windows", "amd64", false, "winget install OpenJS.NodeJS.LTS"},
		{"linux", "amd64", false, "sudo apt-get install -y nodejs || sudo dnf install -y nodejs"},
	}
	for _, c := range cases {
		if got := nodeInstallCommands(c.goos, c.goarch, c.brew); got[0] != c.want {
			t.Errorf("%s/%s brew=%v: got %q, want %q", c.goos, c.goarch, c.brew, got[0], c.want)
		}
	}
	if got := nodeInstallCommands("darwin", "arm64", true); len(got) != 2 || !strings.Contains(got[1], "~/.zshrc") {
		t.Errorf("apple silicon + brew should also put brew on the ~/.zshrc PATH: %q", got)
	}
}

func TestInstallClaudePluginNoNodeWarningWhenNodePresent(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeClaude(t, true)

	if got := runInstall(t, srv.URL); strings.Contains(got, "`node` not found") {
		t.Fatalf("unexpected node warning:\n%s", got)
	}
}

func TestInstallClaudePluginWithoutClaudeBinary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	calls := fakeClaude(t, false)

	got := runInstall(t, srv.URL)
	if len(*calls) != 0 {
		t.Fatalf("ran commands without a claude binary: %q", *calls)
	}
	if !strings.Contains(got, "not found on PATH") ||
		!strings.Contains(got, "codastre@"+hostedIntegrations.MarketplaceName+" --scope user") {
		t.Fatalf("want skip notice + hosted commands, got:\n%s", got)
	}
}

// connectClaudeWithPlugin runs connectClaude (user scope, HTTP) against a fake
// `claude` and a temp HOME seeded with stale codastre entries in both the user
// and local files. defaultServer is what a bare `codastre serve` would resolve.
func connectClaudeWithPlugin(t *testing.T, defaultServer string, failOn ...string) (home, out string) {
	t.Helper()
	srv := integrationsDiscoveryServer(t)
	t.Cleanup(srv.Close)
	home = t.TempDir()
	t.Setenv("HOME", home)
	if defaultServer == "" {
		defaultServer = srv.URL
	}
	t.Setenv("CODASTRE_SERVER", defaultServer)
	fakeClaude(t, true, failOn...)

	stale := map[string]any{"mcpServers": map[string]any{"codastre": map[string]any{"type": "http"}}}
	for _, p := range []string{filepath.Join(home, ".claude.json"), filepath.Join(home, ".claude", "mcp_settings.json")} {
		if _, err := readJSONFile(p); err != nil { // creates the parent dir
			t.Fatal(err)
		}
		if err := writeJSONFile(p, stale); err != nil {
			t.Fatal(err)
		}
	}

	buf := &bytes.Buffer{}
	c := &cobra.Command{}
	c.SetOut(buf)
	if err := connectClaude(c, "codastre", srv.URL+"/mcp", srv.URL, "k", "user", false); err != nil {
		t.Fatalf("connectClaude: %v", err)
	}
	return home, buf.String()
}

func hasCodastreEntry(t *testing.T, path string) bool {
	t.Helper()
	data, err := readJSONFile(path)
	if err != nil {
		t.Fatal(err)
	}
	servers, _ := data["mcpServers"].(map[string]any)
	_, ok := servers["codastre"]
	return ok
}

func TestConnectClaudeLeavesMCPEntryToThePlugin(t *testing.T) {
	home, out := connectClaudeWithPlugin(t, "")

	for _, p := range []string{filepath.Join(home, ".claude.json"), filepath.Join(home, ".claude", "mcp_settings.json")} {
		if hasCodastreEntry(t, p) {
			t.Fatalf("%s still has a codastre entry; the plugin provides it:\n%s", p, out)
		}
	}
	if !strings.Contains(out, "no separate entry written") {
		t.Fatalf("missing the plugin note:\n%s", out)
	}
	for _, stale := range []string{"always uses the local proxy", "launch your agent from inside the repository"} {
		if strings.Contains(out, stale) {
			t.Fatalf("outdated hint %q still printed:\n%s", stale, out)
		}
	}
}

func TestConnectClaudeKeepsEntryWhenServerDiffersFromPluginDefault(t *testing.T) {
	home, out := connectClaudeWithPlugin(t, "https://other.example.com")

	if !hasCodastreEntry(t, filepath.Join(home, ".claude.json")) {
		t.Fatalf("--server differs from the plugin's default; connect must write its own entry:\n%s", out)
	}
	if !strings.Contains(out, "alongside the plugin") {
		t.Fatalf("want a duplicate-server note, got:\n%s", out)
	}
}

func TestConnectClaudeWritesEntryWhenPluginInstallFails(t *testing.T) {
	home, out := connectClaudeWithPlugin(t, "", "plugin install")

	if !hasCodastreEntry(t, filepath.Join(home, ".claude.json")) {
		t.Fatalf("plugin install failed; connect must fall back to its own entry:\n%s", out)
	}
	if strings.Contains(out, "alongside the plugin") {
		t.Fatalf("no plugin installed, yet printed the duplicate note:\n%s", out)
	}
}

func TestInstallClaudePluginRefreshesAMarketplaceDeclaredInSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeTestFile(t, filepath.Join(home, ".claude", "settings.json"),
		`{"extraKnownMarketplaces":{"acme-plugins":{"source":{"source":"git","url":"git@github.com:acme-private/ai-marketplace.git"}}}}`)
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	calls := fakeClaude(t, true)

	runInstall(t, srv.URL)

	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "plugin marketplace update acme-plugins") || strings.Contains(joined, "plugin marketplace add") {
		t.Fatalf("a marketplace declared in settings must be refreshed, not re-added:\n%s", joined)
	}
}

func TestInstallClaudePluginWarnsWhenDiscoveryFails(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	calls := fakeClaude(t, true)

	got := runInstall(t, srv.URL)

	if !strings.Contains(got, "warning: could not reach") || !strings.Contains(strings.Join(*calls, "\n"), "codastre/integrations") {
		t.Fatalf("want a visible fallback to the public marketplace:\n%s\ncalls: %v", got, *calls)
	}
}

func TestInstallClaudePluginRefreshesAMarketplaceDeclaredInManagedSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	calls := fakeClaude(t, true)
	writeTestFile(t, managedSettingsPath(),
		`{"extraKnownMarketplaces":{"acme-plugins":{"source":{"source":"github","repo":"acme-private/ai-marketplace"}}}}`)

	runInstall(t, srv.URL)

	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "plugin marketplace update acme-plugins") || strings.Contains(joined, "plugin marketplace add") {
		t.Fatalf("a marketplace declared in managed settings must be refreshed, not re-added:\n%s", joined)
	}
}

func TestInstallClaudePluginFallbackSkipsAddForAKnownMarketplace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeClaude(t, true, "plugin install")
	fakeMarketplaces = `[{"name":"acme-plugins"}]`

	got := runInstall(t, srv.URL)

	if strings.Contains(got, "claude plugin marketplace add") || !strings.Contains(got, "claude plugin install codastre@acme-plugins") {
		t.Fatalf("a known marketplace must not be re-added in the manual commands:\n%s", got)
	}
}

func TestInstallClaudePluginRetriesInTheTerminalWhenClaudeNeedsOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	calls := fakeClaude(t, true)
	captured := commandRunner
	wrapperAnswered := false
	commandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if !wrapperAnswered && strings.Join(args, " ") == "plugin install codastre@acme-plugins --scope user" {
			_, _ = captured(ctx, name, args...)
			return []byte("Error: IO error: not a terminal"), errors.New("exit status 1")
		}
		return captured(ctx, name, args...)
	}
	origInteractive := interactiveRunner
	t.Cleanup(func() { interactiveRunner = origInteractive })
	var interactive []string
	interactiveRunner = func(ctx context.Context, _ string, args ...string) error {
		if _, hasDeadline := ctx.Deadline(); hasDeadline {
			t.Errorf("the terminal question must wait for the user with no timeout")
		}
		interactive = append(interactive, strings.Join(args, " "))
		wrapperAnswered = true
		return errors.New("EINVAL: invalid argument, kqueue")
	}

	got := runInstall(t, srv.URL)

	if len(interactive) != 1 || interactive[0] != "--version" || !strings.Contains(got, "Installed plugin") {
		t.Fatalf("want one retry in the terminal and a successful install; calls=%q interactive=%q out:\n%s",
			*calls, interactive, got)
	}
}

func TestClaudeWrapperNameDetectsTheEdgeeShim(t *testing.T) {
	dir := t.TempDir()
	shim := filepath.Join(dir, "claude")
	writeTestFile(t, shim, "#!/usr/bin/env bash\nexec edgee launch claude -- \"$@\"\n")
	plain := filepath.Join(dir, "claude-plain")
	writeTestFile(t, plain, "#!/usr/bin/env node\n")

	if got := claudeWrapperName(shim); got != "Edgee" {
		t.Fatalf("claudeWrapperName(edgee shim) = %q, want Edgee", got)
	}
	if got := claudeWrapperName(plain); got != "" {
		t.Fatalf("claudeWrapperName(plain claude) = %q, want empty", got)
	}
}
