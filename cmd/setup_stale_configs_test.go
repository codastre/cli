package cmd

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateMCPConfigHome(t *testing.T, repos ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("PI_CODING_AGENT_DIR", "")
	original := setupReposToScan
	t.Cleanup(func() { setupReposToScan = original })
	setupReposToScan = func() []string { return repos }
	return home
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func backupsOf(t *testing.T, path string) []string {
	t.Helper()
	backups, err := filepath.Glob(path + ".codastre-backup-*")
	if err != nil {
		t.Fatal(err)
	}
	return backups
}

const repoOpencodeWithDeletedCLI = `{
  // kept by the user
  "model": "anthropic/claude",
  "mcp": {
    "codastre": {"type": "local", "command": ["/gone/codastre", "serve"], "enabled": true},
    "github": {"type": "remote", "url": "https://example.test/mcp"}
  }
}
`

func TestSetupStaleMCPConfigsRemovesARepoEntryAndKeepsABackup(t *testing.T) {
	repo := t.TempDir()
	isolateMCPConfigHome(t, repo)
	config := filepath.Join(repo, "opencode.json")
	writeTestFile(t, config, repoOpencodeWithDeletedCLI)

	out := &bytes.Buffer{}
	setupStaleMCPConfigs(&prompter{in: bufio.NewReader(strings.NewReader("1\n")), out: out})

	updated := readTestFile(t, config)
	if strings.Contains(updated, "codastre") {
		t.Fatalf("the codastre entry should be gone:\n%s", updated)
	}
	if !strings.Contains(updated, "// kept by the user") || !strings.Contains(updated, `"github"`) {
		t.Fatalf("everything else in the file should stay:\n%s", updated)
	}
	backups := backupsOf(t, config)
	if len(backups) != 1 || readTestFile(t, backups[0]) != repoOpencodeWithDeletedCLI {
		t.Fatalf("want one backup with the original content, got %v", backups)
	}
	if !strings.Contains(out.String(), "/gone/codastre, which no longer exists") {
		t.Fatalf("output should say why the entry is stale:\n%s", out)
	}
}

func TestSetupStaleMCPConfigsNeverEditsUnderYes(t *testing.T) {
	repo := t.TempDir()
	isolateMCPConfigHome(t, repo)
	config := filepath.Join(repo, "opencode.json")
	writeTestFile(t, config, repoOpencodeWithDeletedCLI)

	out := &bytes.Buffer{}
	setupStaleMCPConfigs(&prompter{out: out, yes: true})

	if readTestFile(t, config) != repoOpencodeWithDeletedCLI || len(backupsOf(t, config)) != 0 {
		t.Fatal("--yes must leave the file untouched")
	}
	if !strings.Contains(out.String(), "opencode.json") {
		t.Fatalf("--yes should still list the entry:\n%s", out)
	}
}

func TestStaleCodastreMCPEntriesSkipsAWorkingGlobalEntry(t *testing.T) {
	home := isolateMCPConfigHome(t)
	binary := fakeInstall(t, t.TempDir(), "0.30.0")
	writeTestFile(t, filepath.Join(home, ".claude.json"), `{
  "mcpServers": {"codastre": {"type": "stdio", "command": "`+binary+`", "args": ["serve"]}},
  "projects": {
    "/work/control-web": {"mcpServers": {"codastre-dev": {"type": "stdio", "command": "`+binary+`"}}}
  }
}`)

	stale := staleCodastreMCPEntries(globalMCPConfigFiles())

	if len(stale) != 1 || stale[0].name != "codastre-dev" || stale[0].overridesIn != "/work/control-web" {
		t.Fatalf("only the per-project entry overrides the global setup, got %+v", stale)
	}
}

func TestRemoveCodastreMCPEntryRemovesAClaudeProjectEntry(t *testing.T) {
	home := isolateMCPConfigHome(t)
	config := filepath.Join(home, ".claude.json")
	writeTestFile(t, config, `{"projects": {"/work/control-web": {"mcpServers": {"codastre": {"command": "/gone/codastre"}}}}}`)

	stale := staleCodastreMCPEntries(globalMCPConfigFiles())
	if len(stale) != 1 {
		t.Fatalf("want one stale entry, got %+v", stale)
	}
	if _, err := removeCodastreMCPEntry(stale[0]); err != nil {
		t.Fatal(err)
	}

	if updated := readTestFile(t, config); strings.Contains(updated, "codastre") || !strings.Contains(updated, "/work/control-web") {
		t.Fatalf("only the codastre entry should be removed:\n%s", updated)
	}
}

func TestRemoveCodastreMCPEntryRemovesACodexServerAndItsSubtables(t *testing.T) {
	repo := t.TempDir()
	isolateMCPConfigHome(t, repo)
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

	stale := staleCodastreMCPEntries(repoMCPConfigFiles(repo))
	if len(stale) != 1 || stale[0].name != "codastre" {
		t.Fatalf("want the codastre server, got %+v", stale)
	}
	if _, err := removeCodastreMCPEntry(stale[0]); err != nil {
		t.Fatal(err)
	}

	updated := readTestFile(t, config)
	if strings.Contains(updated, "codastre") || !strings.Contains(updated, "[mcp_servers.github]") || !strings.Contains(updated, `model = "o4"`) {
		t.Fatalf("only the codastre server should be removed:\n%s", updated)
	}
}

func TestBackupConfigFileKeepsTheOlderBackupFromTheSameSecond(t *testing.T) {
	original := configBackupClock
	t.Cleanup(func() { configBackupClock = original })
	frozen := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	configBackupClock = func() time.Time { return frozen }
	config := filepath.Join(t.TempDir(), "mcp.json")

	writeTestFile(t, config, "first")
	first, err := backupConfigFile(config)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, config, "second")
	second, err := backupConfigFile(config)
	if err != nil {
		t.Fatal(err)
	}

	if first != second || readTestFile(t, first) != "first" {
		t.Fatalf("the backup should keep the content from before the first edit, got %q", readTestFile(t, first))
	}
}

func TestRemoveJSONEntryBacksUpTheFileFirst(t *testing.T) {
	config := filepath.Join(t.TempDir(), ".claude.json")
	writeTestFile(t, config, `{"mcpServers": {"codastre": {"command": "codastre"}}}`)

	removed, err := removeJSONEntry(config, "mcpServers", "codastre")
	if err != nil || !removed {
		t.Fatalf("removed=%v err=%v", removed, err)
	}

	if backups := backupsOf(t, config); len(backups) != 1 || !strings.Contains(readTestFile(t, backups[0]), "codastre") {
		t.Fatalf("want one backup holding the removed entry, got %v", backups)
	}
}

func TestDirsWithGitMetadataFindsClonesAndWorktreesButSkipsDependencies(t *testing.T) {
	root := t.TempDir()
	clone := filepath.Join(root, "team", "control-web")
	worktree := filepath.Join(root, "control-web-feature")
	vendored := filepath.Join(root, "node_modules", "dep")
	for _, dir := range []string{filepath.Join(clone, ".git"), filepath.Join(vendored, ".git")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(worktree, ".git"), "gitdir: /elsewhere\n")

	repos := dirsWithGitMetadata(root, 2)

	if len(repos) != 2 || repos[0] != worktree || repos[1] != clone {
		t.Fatalf("want the worktree and the clone, got %v", repos)
	}
}

func TestStaleCodastreMCPEntriesKeepsARepoInstallOfThisBinary(t *testing.T) {
	repo := t.TempDir()
	isolateMCPConfigHome(t, repo)
	binary := fakeInstall(t, t.TempDir(), "0.30.0")
	original := currentExecutable
	t.Cleanup(func() { currentExecutable = original })
	currentExecutable = func() (string, error) { return filepath.EvalSymlinks(binary) }
	writeTestFile(t, filepath.Join(repo, ".opencode", "opencode.json"),
		`{"mcp": {"codastre": {"type": "local", "command": ["`+binary+`", "serve"]}}}`)
	writeTestFile(t, filepath.Join(repo, ".mcp.json"),
		`{"mcpServers": {"codastre": {"type": "http", "url": "https://codastre.example.test/mcp"}}}`)

	stale := staleCodastreMCPEntries(repoMCPConfigFiles(repo))

	if len(stale) != 1 || filepath.Base(stale[0].file.path) != ".mcp.json" {
		t.Fatalf("only the entry that doesn't run this binary overrides the setup, got %+v", stale)
	}
}

func TestCodastreMCPEntryLocationNamesTheClaudeProject(t *testing.T) {
	home := isolateMCPConfigHome(t)
	writeTestFile(t, filepath.Join(home, ".claude.json"), `{"projects": {"/work/control-web": {"mcpServers": {"codastre": {"command": "/gone/codastre"}}}}}`)

	stale := staleCodastreMCPEntries(globalMCPConfigFiles())

	if len(stale) != 1 || stale[0].location() != "~/.claude.json (project /work/control-web)" {
		t.Fatalf("the location should name the project, got %+v", stale)
	}
}

func TestRemoveCodastreMCPEntryRemovesAnOpencode2ServersEntry(t *testing.T) {
	repo := t.TempDir()
	isolateMCPConfigHome(t, repo)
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

	stale := staleCodastreMCPEntries(repoMCPConfigFiles(repo))
	if len(stale) != 1 || strings.Join(stale[0].tablePointer, ".") != "mcp.servers" {
		t.Fatalf("want the stale entry under mcp.servers, got %+v", stale)
	}
	if _, err := removeCodastreMCPEntry(stale[0]); err != nil {
		t.Fatal(err)
	}

	if updated := readTestFile(t, config); strings.Contains(updated, "codastre") || !strings.Contains(updated, `"github"`) {
		t.Fatalf("only the codastre entry should be removed:\n%s", updated)
	}
}
