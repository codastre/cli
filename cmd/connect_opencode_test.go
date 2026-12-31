package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/instructions"
	"github.com/spf13/cobra"
)

func fakeOpencodeEnvironment(t *testing.T) (configDir string, clonedURL *string) {
	t.Helper()
	_, clonedURL = fakePiEnvironment(t, nil)
	originalLookPath := opencodeLookPath
	t.Cleanup(func() { opencodeLookPath = originalLookPath })
	opencodeLookPath = func() (string, error) { return "", errors.New("not found") }
	configDir = filepath.Join(t.TempDir(), "opencode")
	t.Setenv("OPENCODE_CONFIG_DIR", configDir)
	return configDir, clonedURL
}

func runConnectOpencode(t *testing.T, serverURL string) string {
	t.Helper()
	out := &bytes.Buffer{}
	c := &cobra.Command{}
	c.SetOut(out)
	if err := connectOpencode(c, "codastre", serverURL); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestOpencodeConfigDirFollowsOpencodePrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	if got, _ := opencodeConfigDir(); got != filepath.Join(home, ".config", "opencode") {
		t.Fatalf("default: got %s", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, _ := opencodeConfigDir(); got != "/xdg/opencode" {
		t.Fatalf("XDG_CONFIG_HOME: got %s", got)
	}
	t.Setenv("OPENCODE_CONFIG_DIR", "/custom")
	if got, _ := opencodeConfigDir(); got != "/custom" {
		t.Fatalf("OPENCODE_CONFIG_DIR wins: got %s", got)
	}
}

func TestConnectOpencodeWritesEntryInstructionsAndSkills(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, clonedURL := fakeOpencodeEnvironment(t)
	writeTestFile(t, filepath.Join(configDir, "AGENTS.md"), "# My rules\n")

	got := runConnectOpencode(t, srv.URL)

	var config struct {
		MCP map[string]map[string]any `json:"mcp"`
	}
	raw, _ := os.ReadFile(filepath.Join(configDir, "opencode.json"))
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if entry := config.MCP["codastre"]; entry["type"] != "local" {
		t.Fatalf("unexpected entry: %v", entry)
	}

	agents, _ := os.ReadFile(filepath.Join(configDir, "AGENTS.md"))
	if !strings.HasPrefix(string(agents), "# My rules\n") || !strings.Contains(string(agents), instructions.BeginLine()) {
		t.Fatalf("AGENTS.md should keep user content and gain the block:\n%s", agents)
	}

	if *clonedURL == "" {
		t.Fatal("skills were not fetched")
	}
	for _, skill := range []string{"codastre-search", "codastre-graph-navigation"} {
		if !fileExists(filepath.Join(configDir, "skills", skill, "SKILL.md")) {
			t.Errorf("missing skill %s", skill)
		}
	}
	if !strings.Contains(got, "Installed 2 Codastre skills") {
		t.Fatalf("output:\n%s", got)
	}
}

func TestConnectOpencodeRerunRefreshesSkillsAndKeepsOneBlock(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	staleSkill := filepath.Join(configDir, "skills", "codastre-search", "SKILL.md")

	runConnectOpencode(t, srv.URL)
	writeTestFile(t, staleSkill, "stale")
	second := runConnectOpencode(t, srv.URL)

	agents, _ := os.ReadFile(filepath.Join(configDir, "AGENTS.md"))
	if strings.Count(string(agents), instructions.BeginPrefix) != 1 {
		t.Fatalf("block duplicated:\n%s", agents)
	}
	if skill, _ := os.ReadFile(staleSkill); string(skill) == "stale" {
		t.Fatal("re-running connect should refresh the skills")
	}
	if !strings.Contains(second, "Updated MCP server") || !strings.Contains(second, "already current") {
		t.Fatalf("second run should update:\n%s", second)
	}
}

func TestConnectOpencodeNoInstructionsAndNoPluginSkipBoth(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, clonedURL := fakeOpencodeEnvironment(t)
	original := connectNoInstructions
	t.Cleanup(func() { connectNoInstructions = original })
	connectNoInstructions, connectNoPlugin = true, true

	runConnectOpencode(t, srv.URL)

	if fileExists(filepath.Join(configDir, "AGENTS.md")) || *clonedURL != "" {
		t.Fatal("--no-instructions and --no-plugin must skip AGENTS.md and the skills")
	}
	if !fileExists(filepath.Join(configDir, "opencode.json")) {
		t.Fatal("the MCP entry must still be written")
	}
}

func TestConnectOpencodeReplacesRemoteEntryReloadsAndHintsSlim(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	writeTestFile(t, filepath.Join(configDir, "opencode.json"),
		`{"mcp":{"codastre":{"type":"remote","url":"x","headers":{"Authorization":"Bearer secret"}}}}`)
	writeTestFile(t, filepath.Join(configDir, "oh-my-opencode-slim.json"), "{}")
	var ranReload bool
	originalRunner := commandRunner
	t.Cleanup(func() { commandRunner = originalRunner })
	opencodeLookPath = func() (string, error) { return "/bin/opencode", nil }
	commandRunner = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] == "--version" {
			return []byte("opencode v2.2.0\n"), nil
		}
		ranReload = name == "/bin/opencode" && len(args) == 1 && args[0] == "reload"
		return nil, nil
	}

	got := runConnectOpencode(t, srv.URL)

	raw, _ := os.ReadFile(filepath.Join(configDir, "opencode.json"))
	if strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), `"local"`) {
		t.Fatalf("the plain-text key must be gone:\n%s", raw)
	}
	if !ranReload || !strings.Contains(got, "Reloaded opencode") {
		t.Fatalf("connect should run `opencode reload`:\n%s", got)
	}
	for _, want := range []string{"Replaced the remote entry", "oh-my-opencode-slim", "Start a new opencode session"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}
