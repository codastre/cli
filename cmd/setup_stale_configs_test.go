package cmd

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestCodastreMCPEntryLocationNamesTheClaudeProject(t *testing.T) {
	home := isolateMCPConfigHome(t)
	writeTestFile(t, filepath.Join(home, ".claude.json"), `{"projects": {"/work/control-web": {"mcpServers": {"codastre": {"command": "/gone/codastre"}}}}}`)

	stale := mcpConfigScanner().StaleEntries(globalMCPConfigFiles())

	if len(stale) != 1 || mcpEntryLocation(stale[0]) != "~/.claude.json (project /work/control-web)" {
		t.Fatalf("the location should name the project, got %+v", stale)
	}
}
