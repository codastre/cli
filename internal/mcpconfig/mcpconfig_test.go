package mcpconfig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func fakeBinary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codastre")
	writeTestFile(t, path, "#!/bin/sh\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func scannerRunning(executable string) Scanner {
	return Scanner{
		BinaryName: "codastre",
		LookPath:   exec.LookPath,
		CurrentExecutable: func() (string, error) {
			if executable == "" {
				return "", errors.New("no executable")
			}
			return filepath.EvalSymlinks(executable)
		},
	}
}

func TestStaleEntriesSkipsAWorkingGlobalEntry(t *testing.T) {
	home := t.TempDir()
	binary := fakeBinary(t)
	writeTestFile(t, filepath.Join(home, ".claude.json"), `{
  "mcpServers": {"codastre": {"type": "stdio", "command": "`+binary+`", "args": ["serve"]}},
  "projects": {
    "/work/control-web": {"mcpServers": {"codastre-dev": {"type": "stdio", "command": "`+binary+`"}}}
  }
}`)

	stale := scannerRunning("").StaleEntries(GlobalFiles(AgentDirs{Home: home}))

	if len(stale) != 1 || stale[0].Name != "codastre-dev" || stale[0].OverridesIn != "/work/control-web" {
		t.Fatalf("only the per-project entry overrides the global setup, got %+v", stale)
	}
}

func TestRemoveEntryRemovesAClaudeProjectEntry(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".claude.json")
	writeTestFile(t, config, `{"projects": {"/work/control-web": {"mcpServers": {"codastre": {"command": "/gone/codastre"}}}}}`)

	stale := scannerRunning("").StaleEntries(GlobalFiles(AgentDirs{Home: home}))
	if len(stale) != 1 {
		t.Fatalf("want one stale entry, got %+v", stale)
	}
	if _, err := RemoveEntry(stale[0]); err != nil {
		t.Fatal(err)
	}

	if updated := readTestFile(t, config); strings.Contains(updated, "codastre") || !strings.Contains(updated, "/work/control-web") {
		t.Fatalf("only the codastre entry should be removed:\n%s", updated)
	}
}

func TestRemoveEntryRemovesACodexServerAndItsSubtables(t *testing.T) {
	repo := t.TempDir()
	config := filepath.Join(repo, ".codex", "config.toml")
	writeTestFile(t, config, `model = "o4"

[mcp_servers.codastre]
command = "/gone/codastre"
args = ["serve"]

[mcp_servers.codastre.env]
CODASTRE_CLIENT = "codex"

[mcp_servers.github]
command = "github-mcp"
`)

	stale := scannerRunning("").StaleEntries(RepoFiles(repo))
	if len(stale) != 1 || stale[0].Name != "codastre" {
		t.Fatalf("want the codastre server, got %+v", stale)
	}
	if _, err := RemoveEntry(stale[0]); err != nil {
		t.Fatal(err)
	}

	updated := readTestFile(t, config)
	if strings.Contains(updated, "codastre") || !strings.Contains(updated, "[mcp_servers.github]") || !strings.Contains(updated, `model = "o4"`) {
		t.Fatalf("only the codastre server should be removed:\n%s", updated)
	}
}

func TestBackupFileKeepsTheOlderBackupFromTheSameSecond(t *testing.T) {
	original := backupClock
	t.Cleanup(func() { backupClock = original })
	frozen := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	backupClock = func() time.Time { return frozen }
	config := filepath.Join(t.TempDir(), "mcp.json")

	writeTestFile(t, config, "first")
	first, err := BackupFile(config)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, config, "second")
	second, err := BackupFile(config)
	if err != nil {
		t.Fatal(err)
	}

	if first != second || readTestFile(t, first) != "first" {
		t.Fatalf("the backup should keep the content from before the first edit, got %q", readTestFile(t, first))
	}
}

func TestStaleEntriesKeepsARepoInstallOfThisBinary(t *testing.T) {
	repo := t.TempDir()
	binary := fakeBinary(t)
	writeTestFile(t, filepath.Join(repo, ".opencode", "opencode.json"),
		`{"mcp": {"codastre": {"type": "local", "command": ["`+binary+`", "serve"]}}}`)
	writeTestFile(t, filepath.Join(repo, ".mcp.json"),
		`{"mcpServers": {"codastre": {"type": "http", "url": "https://codastre.example.test/mcp"}}}`)

	stale := scannerRunning(binary).StaleEntries(RepoFiles(repo))

	if len(stale) != 1 || filepath.Base(stale[0].File.Path) != ".mcp.json" {
		t.Fatalf("only the entry that doesn't run this binary overrides the setup, got %+v", stale)
	}
}

func TestRemoveEntryRemovesAnOpencode2ServersEntry(t *testing.T) {
	repo := t.TempDir()
	config := filepath.Join(repo, "opencode.json")
	writeTestFile(t, config, `{
  "mcp": {
    "servers": {
      "codastre": {"type": "local", "command": ["/gone/codastre", "serve"], "disabled": false},
      "github": {"type": "remote", "url": "https://example.test/mcp"},
    },
  },
}
`)

	stale := scannerRunning("").StaleEntries(RepoFiles(repo))
	if len(stale) != 1 || strings.Join(stale[0].TablePointer, ".") != "mcp.servers" {
		t.Fatalf("want the stale entry under mcp.servers, got %+v", stale)
	}
	if _, err := RemoveEntry(stale[0]); err != nil {
		t.Fatal(err)
	}

	if updated := readTestFile(t, config); strings.Contains(updated, "codastre") || !strings.Contains(updated, `"github"`) {
		t.Fatalf("only the codastre entry should be removed:\n%s", updated)
	}
}
