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

func TestPiContextFilePathFollowsPiPrecedence(t *testing.T) {
	dir := t.TempDir()
	if got := piContextFilePath(dir); got != filepath.Join(dir, "AGENTS.md") {
		t.Fatalf("no file yet: got %s", got)
	}
	writeTestFile(t, filepath.Join(dir, "CLAUDE.md"), "x")
	if got := piContextFilePath(dir); got != filepath.Join(dir, "CLAUDE.md") {
		t.Fatalf("existing CLAUDE.md: got %s", got)
	}
	writeTestFile(t, filepath.Join(dir, "AGENTS.override.md"), "x")
	if got := piContextFilePath(dir); got != filepath.Join(dir, "AGENTS.override.md") {
		t.Fatalf("override wins: got %s", got)
	}
}

func TestGitCloneURL(t *testing.T) {
	for source, want := range map[string]string{
		"codastre/integrations":                  "https://github.com/codastre/integrations.git",
		"https://github.com/acme/market.git":     "https://github.com/acme/market.git",
		"git@github.com:acme-private/market.git": "git@github.com:acme-private/market.git",
	} {
		if got := gitCloneURL(source); got != want {
			t.Errorf("gitCloneURL(%q) = %q, want %q", source, got, want)
		}
	}
}

func fakePiEnvironment(t *testing.T, cloneErr error) (agentDir string, clonedURL *string) {
	t.Helper()
	agentDir = filepath.Join(t.TempDir(), "agent")
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)

	origLook, origClone, origNoPlugin := piLookPath, gitCloneShallow, connectNoPlugin
	t.Cleanup(func() { piLookPath, gitCloneShallow, connectNoPlugin = origLook, origClone, origNoPlugin })
	piLookPath = func() (string, error) { return "", errors.New("not found") }

	var url string
	gitCloneShallow = func(_ context.Context, repoURL, dir string) error {
		url = repoURL
		if cloneErr != nil {
			return cloneErr
		}
		writeTestFile(t, filepath.Join(dir, "plugins/codastre/skills/codastre-search/SKILL.md"), "---\nname: codastre-search\n---\n")
		writeTestFile(t, filepath.Join(dir, "plugins/codastre/skills/codastre-graph-navigation/SKILL.md"), "---\nname: g\n---\n")
		writeTestFile(t, filepath.Join(dir, "plugins/other/skills/unrelated/SKILL.md"), "x")
		return nil
	}
	return agentDir, &url
}

func runConnectPi(t *testing.T, serverURL string) string {
	t.Helper()
	out := &bytes.Buffer{}
	c := &cobra.Command{}
	c.SetOut(out)
	if err := connectPi(c, "codastre", serverURL); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestConnectPiWritesEntrySectionAndSkills(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, clonedURL := fakePiEnvironment(t, nil)
	writeTestFile(t, filepath.Join(agentDir, "AGENTS.md"), "# My rules\n")

	got := runConnectPi(t, srv.URL)

	var config struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	raw, _ := os.ReadFile(filepath.Join(agentDir, "mcp.json"))
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	entry := config.MCPServers["codastre"]
	if entry["exposure"] != "direct" || entry["description"] != piServerDescription {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if args, _ := entry["args"].([]any); len(args) < 3 || args[0] != "serve" || args[2] != srv.URL {
		t.Fatalf("serve args should pin the server: %v", entry["args"])
	}

	agents, _ := os.ReadFile(filepath.Join(agentDir, "AGENTS.md"))
	if !strings.HasPrefix(string(agents), "# My rules\n") || !strings.Contains(string(agents), instructions.BeginLine()) {
		t.Fatalf("AGENTS.md should keep user content and gain the block:\n%s", agents)
	}

	if *clonedURL != "https://github.com/acme-private/ai-marketplace.git" {
		t.Fatalf("cloned %q", *clonedURL)
	}
	for _, skill := range []string{"codastre-search", "codastre-graph-navigation"} {
		if !fileExists(filepath.Join(agentDir, "skills", skill, "SKILL.md")) {
			t.Errorf("missing skill %s", skill)
		}
	}
	if fileExists(filepath.Join(agentDir, "skills", "unrelated", "SKILL.md")) {
		t.Error("copied a non-Codastre skill")
	}
	if !strings.Contains(got, "Installed 2 Codastre skills") {
		t.Fatalf("output:\n%s", got)
	}
}

func TestConnectPiIsIdempotent(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, _ := fakePiEnvironment(t, nil)

	runConnectPi(t, srv.URL)
	second := runConnectPi(t, srv.URL)

	agents, _ := os.ReadFile(filepath.Join(agentDir, "AGENTS.md"))
	if strings.Count(string(agents), instructions.BeginPrefix) != 1 {
		t.Fatalf("block duplicated:\n%s", agents)
	}
	if !strings.Contains(second, "Updated MCP server") {
		t.Fatalf("second run should update:\n%s", second)
	}
}

func TestConnectPiSurvivesAFailedClone(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, _ := fakePiEnvironment(t, errors.New("auth required"))

	got := runConnectPi(t, srv.URL)

	if !fileExists(filepath.Join(agentDir, "mcp.json")) || !strings.Contains(got, "skipped the Codastre skills") {
		t.Fatalf("MCP entry must still be written and the skip explained:\n%s", got)
	}
}

func TestConnectPiReportsSkillsThatFailToCopy(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, _ := fakePiEnvironment(t, nil)
	writeTestFile(t, filepath.Join(agentDir, "skills"), "a file where the skills folder should be")

	got := runConnectPi(t, srv.URL)

	if strings.Count(got, "warning: could not install skill") != 2 || !strings.Contains(got, "Installed 0 Codastre skills") {
		t.Fatalf("copy failures must be reported and not counted:\n%s", got)
	}
}

func TestConnectPiNoPluginSkipsSkillsButKeepsInstructions(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, clonedURL := fakePiEnvironment(t, nil)
	connectNoPlugin = true

	runConnectPi(t, srv.URL)

	if *clonedURL != "" || !fileExists(filepath.Join(agentDir, "AGENTS.md")) {
		t.Fatal("--no-plugin should skip the skills and still write the instructions")
	}
}

func TestConnectPiNoInstructionsSkipsTheBlock(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, _ := fakePiEnvironment(t, nil)
	original := connectNoInstructions
	t.Cleanup(func() { connectNoInstructions = original })
	connectNoInstructions = true

	runConnectPi(t, srv.URL)

	if fileExists(filepath.Join(agentDir, "AGENTS.md")) {
		t.Fatal("--no-instructions must not write AGENTS.md")
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
