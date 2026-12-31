package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/mcpconfig"
	"github.com/tailscale/hujson"
)

const jsoncOpencodeConfig = `{
  "$schema": "https://opencode.ai/config.json", // the schema
  "mcp": {
    "notion": {
      "type": "remote",
      "url": "https://mcp.notion.com/mcp",
    },
    "servers": {
      "sentry": {"type": "remote", "url": "https://mcp.sentry.dev/mcp"},
    },
  },
  "provider": {
    "edgee": {
      "options": {"baseURL": "https://edgee.io/v1"},
    },
  },
}
`

func parseOpencodeConfig(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	value, err := hujson.Parse(raw)
	if err != nil {
		t.Fatalf("written config is not valid JSONC: %v\n%s", err, raw)
	}
	var config map[string]any
	if err := json.Unmarshal(mcpconfig.StandardJSON(value), &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func TestConnectOpencodeKeepsCommentsAndTrailingCommas(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	path := filepath.Join(configDir, "opencode.json")
	writeTestFile(t, path, jsoncOpencodeConfig)

	runConnectOpencode(t, srv.URL)

	raw, _ := os.ReadFile(path)
	for _, kept := range []string{"// the schema", `"options": {"baseURL": "https://edgee.io/v1"},`, "\n      \"codastre\": {\n        \"command\": ["} {
		if !strings.Contains(string(raw), kept) {
			t.Errorf("missing %q in:\n%s", kept, raw)
		}
	}
	mcp := parseOpencodeConfig(t, path)["mcp"].(map[string]any)
	servers := mcp["servers"].(map[string]any)
	if entry, _ := servers["codastre"].(map[string]any); entry["type"] != "local" || entry["disabled"] != false {
		t.Fatalf("a config already on mcp.servers should get the entry there: %v", mcp)
	}
	if _, ok := mcp["notion"]; !ok {
		t.Fatal("existing MCP servers must be kept")
	}
}

func TestConnectOpencodeEditsAnExistingJSONCFile(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	writeTestFile(t, filepath.Join(configDir, "opencode.jsonc"), "{\n  // mine\n  \"model\": \"edgee/x\",\n}\n")

	got := runConnectOpencode(t, srv.URL)

	if fileExists(filepath.Join(configDir, "opencode.json")) {
		t.Fatal("must not create opencode.json next to opencode.jsonc")
	}
	config := parseOpencodeConfig(t, filepath.Join(configDir, "opencode.jsonc"))
	if config["model"] != "edgee/x" || config["mcp"].(map[string]any)["codastre"] == nil {
		t.Fatalf("unexpected config: %v", config)
	}
	if !strings.Contains(got, "opencode.jsonc") {
		t.Fatalf("output should name the file it edited:\n%s", got)
	}
}

func TestConnectOpencodeUpdatesANativeServersEntry(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	path := filepath.Join(configDir, "opencode.json")
	writeTestFile(t, path, `{"mcp": {"servers": {"codastre": {"type": "remote", "url": "x", "disabled": true}}}}`)

	got := runConnectOpencode(t, srv.URL)

	mcp := parseOpencodeConfig(t, path)["mcp"].(map[string]any)
	if _, legacy := mcp["codastre"]; legacy {
		t.Fatal("a native mcp.servers entry wins in opencode 2, so no legacy entry may be added")
	}
	native := mcp["servers"].(map[string]any)["codastre"].(map[string]any)
	if native["type"] != "local" || native["disabled"] != false || native["enabled"] != nil {
		t.Fatalf("native entry not updated: %v", native)
	}
	if !strings.Contains(got, "Replaced the remote entry") {
		t.Fatalf("output:\n%s", got)
	}
}

func TestConnectOpencodeWritesThroughASymlinkAndKeepsItsMode(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	dotfile := filepath.Join(t.TempDir(), "dotfiles", "opencode.json")
	writeTestFile(t, dotfile, "{}\n")
	if err := os.Chmod(dotfile, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfile, filepath.Join(configDir, "opencode.json")); err != nil {
		t.Fatal(err)
	}

	runConnectOpencode(t, srv.URL)

	if info, _ := os.Lstat(filepath.Join(configDir, "opencode.json")); info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink must be kept")
	}
	if info, _ := os.Stat(dotfile); info.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %v", info.Mode().Perm())
	}
	if parseOpencodeConfig(t, dotfile)["mcp"].(map[string]any)["codastre"] == nil {
		t.Fatal("entry not written to the symlink target")
	}
}

func fakeOpencodeVersion(t *testing.T, version string) {
	t.Helper()
	originalRunner := commandRunner
	t.Cleanup(func() { commandRunner = originalRunner })
	opencodeLookPath = func() (string, error) { return "/bin/opencode", nil }
	commandRunner = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] == "--version" {
			return []byte(version + "\n"), nil
		}
		return nil, nil
	}
}

func TestConnectOpencode2MovesTheEntryUnderServers(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	fakeOpencodeVersion(t, "opencode v2.3.0")
	path := filepath.Join(configDir, "opencode.json")
	writeTestFile(t, path, `{
  "mcp": {
    "notion": {"type": "remote", "url": "https://mcp.notion.com/mcp"},
    "codastre": {"type": "remote", "url": "x", "headers": {"Authorization": "Bearer secret"}}
  }
}
`)

	got := runConnectOpencode(t, srv.URL)

	mcp := parseOpencodeConfig(t, path)["mcp"].(map[string]any)
	if _, legacy := mcp["codastre"]; legacy {
		t.Fatalf("opencode 2 doesn't read server names under mcp, the legacy entry must go: %v", mcp)
	}
	entry := mcp["servers"].(map[string]any)["codastre"].(map[string]any)
	if entry["type"] != "local" || entry["disabled"] != false || entry["enabled"] != nil {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if _, kept := mcp["notion"]; !kept {
		t.Fatal("other MCP servers must be left alone")
	}
	if !strings.Contains(got, "Replaced the remote entry") {
		t.Fatalf("output:\n%s", got)
	}
}

func TestConnectOpencode1KeepsTheEntryUnderMCPAndSkipsReload(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	configDir, _ := fakeOpencodeEnvironment(t)
	fakeOpencodeVersion(t, "1.19.6")
	var ranReload bool
	versionRunner := commandRunner
	commandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		ranReload = ranReload || (len(args) == 1 && args[0] == "reload")
		return versionRunner(ctx, name, args...)
	}

	got := runConnectOpencode(t, srv.URL)

	if ranReload || !strings.Contains(got, "restart opencode") {
		t.Fatalf("opencode 1 reads `reload` as a project folder, so setup must not run it:\n%s", got)
	}

	mcp := parseOpencodeConfig(t, filepath.Join(configDir, "opencode.json"))["mcp"].(map[string]any)
	if entry, _ := mcp["codastre"].(map[string]any); entry["enabled"] != true || mcp["servers"] != nil {
		t.Fatalf("opencode 1 only reads mcp.<name>: %v", mcp)
	}
}
