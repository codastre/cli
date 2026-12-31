package cmd

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/instructions"
	"github.com/spf13/cobra"
)

func withConnectDir(t *testing.T, dir string) {
	t.Helper()
	original := connectDir
	t.Cleanup(func() { connectDir = original })
	connectDir = dir
}

func TestConnectOpencodeWithDirInstallsInsideTheFolderOnly(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	globalDir, _ := fakeOpencodeEnvironment(t)
	folder := t.TempDir()
	withConnectDir(t, folder)

	runConnectOpencode(t, srv.URL)

	config := readTestFile(t, filepath.Join(folder, ".opencode", "opencode.json"))
	instructionsFile := filepath.Join(folder, opencodeFolderInstructions)
	if !strings.Contains(config, `"codastre"`) || !strings.Contains(config, instructionsFile) {
		t.Fatalf("the MCP entry and the instructions file should be in the folder's opencode.json:\n%s", config)
	}
	if !strings.Contains(readTestFile(t, instructionsFile), instructions.BeginLine()) {
		t.Fatal("the instructions should be in <folder>/.opencode/codastre.md")
	}
	if fileExists(filepath.Join(folder, "AGENTS.md")) {
		t.Fatal("the folder's own AGENTS.md must not be touched")
	}
	if !fileExists(filepath.Join(folder, ".opencode", "skills", "codastre-search", "SKILL.md")) {
		t.Fatal("the skills should be in <folder>/.opencode/skills")
	}
	if _, err := os.Stat(globalDir); err == nil {
		t.Fatal("nothing should be written to the global opencode config")
	}

	runConnectOpencode(t, srv.URL)
	if strings.Count(readTestFile(t, filepath.Join(folder, ".opencode", "opencode.json")), instructionsFile) != 1 {
		t.Fatal("re-running should not list the instructions file twice")
	}
}

func TestConnectCodexWithDirWritesTheFolderConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	folder := t.TempDir()
	withConnectDir(t, folder)

	c := &cobra.Command{}
	c.SetOut(&bytes.Buffer{})
	if err := connectCodex(c, "codastre", "", "https://codastre.test", "", true); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(readTestFile(t, filepath.Join(folder, codexFolderConfig)), "[mcp_servers.codastre]") {
		t.Fatal("the MCP server should be in <folder>/.codex/config.toml")
	}
	if fileExists(filepath.Join(os.Getenv("HOME"), ".codex", "config.toml")) {
		t.Fatal("nothing should be written to the global Codex config")
	}
}

func TestConnectPiWithDirWritesTheFolderPiDir(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	globalDir, _ := fakePiEnvironment(t, nil)
	folder := t.TempDir()
	withConnectDir(t, folder)

	c := &cobra.Command{}
	c.SetOut(&bytes.Buffer{})
	if err := connectPi(c, "codastre", srv.URL); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(readTestFile(t, filepath.Join(folder, ".pi", "mcp.json")), `"codastre"`) {
		t.Fatal("the MCP server should be in <folder>/.pi/mcp.json")
	}
	if !strings.Contains(readTestFile(t, filepath.Join(folder, piFolderInstructions)), instructions.BeginLine()) {
		t.Fatal("the instructions should be in <folder>/.pi/APPEND_SYSTEM.md")
	}
	if _, err := os.Stat(globalDir); err == nil {
		t.Fatal("nothing should be written to the global pi dir")
	}
}

func TestConnectClaudeWithDirWritesInsideTheFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	folder, _ := filepath.EvalSymlinks(t.TempDir())
	withConnectDir(t, folder)
	original := connectNoPlugin
	t.Cleanup(func() { connectNoPlugin = original })
	connectNoPlugin = true

	c := &cobra.Command{}
	c.SetOut(&bytes.Buffer{})
	if err := connectClaudeWithInstructions(c, "codastre", "https://codastre.test/mcp", "https://codastre.test", "key"); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(readTestFile(t, filepath.Join(folder, claudeFolderMCPConfig)), `"codastre"`) {
		t.Fatal("without the plugin, the MCP server should be in <folder>/.mcp.json")
	}
	if !strings.Contains(readTestFile(t, filepath.Join(folder, claudeFolderInstructions)), instructions.BeginLine()) {
		t.Fatal("the instructions should be in <folder>/.claude/rules/codastre.md")
	}
	if fileExists(filepath.Join(home, ".claude", "CLAUDE.md")) || fileExists(filepath.Join(home, ".claude.json")) {
		t.Fatal("nothing should be written to the global Claude config")
	}
	if wd, _ := os.Getwd(); wd == folder {
		t.Fatal("the working directory should be restored")
	}
}

func TestClaudePluginScopeIsLocalForAFolderInstall(t *testing.T) {
	withConnectDir(t, "")
	if claudePluginScope() != "user" {
		t.Fatal("a global install uses the user scope")
	}
	withConnectDir(t, t.TempDir())
	if claudePluginScope() != "local" {
		t.Fatal("a folder install uses the local scope")
	}
}

func TestKeepFolderInstallOutOfGitAddsTheFilesOnce(t *testing.T) {
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	if output, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}

	keepFolderInstallOutOfGit(repo, "opencode")
	keepFolderInstallOutOfGit(repo, "opencode")

	exclude := readTestFile(t, filepath.Join(repo, ".git", "info", "exclude"))
	if strings.Count(exclude, "/.opencode/codastre.md\n") != 1 || strings.Contains(exclude, "/.opencode/\n") {
		t.Fatalf("want only Codastre's own files excluded, once:\n%s", exclude)
	}
}

func answering(answers string) (*prompter, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &prompter{in: bufio.NewReader(strings.NewReader(answers)), out: out}, out
}

var opencodeAgent = setupAgent{target: "opencode", label: "opencode"}

func TestChooseInstallScopeRecommendsEveryFolder(t *testing.T) {
	p, _ := answering("1\n")
	if folder, install := chooseInstallScope(p, opencodeAgent); folder != "" || !install {
		t.Fatalf("want a global install, got folder=%q install=%v", folder, install)
	}
	if folder, install := chooseInstallScope(&prompter{out: &bytes.Buffer{}, yes: true}, opencodeAgent); folder != "" || !install {
		t.Fatalf("--yes should install for every folder, got folder=%q install=%v", folder, install)
	}
}

func TestChooseInstallScopeOneFolderWarnsThenInstallsThere(t *testing.T) {
	folder := t.TempDir()
	p, out := answering("2\n" + folder + "\n1\n")

	got, install := chooseInstallScope(p, opencodeAgent)

	if got != folder || !install {
		t.Fatalf("want %s, got folder=%q install=%v", folder, got, install)
	}
	if !strings.Contains(out.String(), "only in sessions you start in") {
		t.Fatalf("the user should be warned:\n%s", out)
	}
}

func TestChooseInstallScopeOneFolderCanSwitchBackToEveryFolder(t *testing.T) {
	p, _ := answering("2\n" + t.TempDir() + "\n2\n")
	if folder, install := chooseInstallScope(p, opencodeAgent); folder != "" || !install {
		t.Fatalf("want a global install, got folder=%q install=%v", folder, install)
	}
}

func TestChooseInstallScopeNotNowSkips(t *testing.T) {
	p, _ := answering("3\n")
	if _, install := chooseInstallScope(p, opencodeAgent); install {
		t.Fatal("Not now should skip the install")
	}
}

func TestChooseInstallScopeFallsBackToEveryFolderForAMissingFolder(t *testing.T) {
	p, out := answering("2\n/does/not/exist\n")
	if folder, install := chooseInstallScope(p, opencodeAgent); folder != "" || !install {
		t.Fatalf("want a global install, got folder=%q install=%v", folder, install)
	}
	if !strings.Contains(out.String(), "is not a folder") {
		t.Fatalf("output should say why:\n%s", out)
	}
}

func TestEveryConnectTargetHasAFolderInstall(t *testing.T) {
	for _, agent := range setupAgents {
		if _, ok := folderInstalls[agent.target]; !ok {
			t.Errorf("%s has no folder install", agent.label)
		}
	}
}

func gitRepoTracking(t *testing.T, files map[string]string) string {
	t.Helper()
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	for path, content := range files {
		writeTestFile(t, filepath.Join(repo, path), content)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "init", "--allow-empty"}} {
		if output, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	return repo
}

func TestTrackedFolderInstallFilesListsOnlyCodastreFilesGitTracks(t *testing.T) {
	repo := gitRepoTracking(t, map[string]string{".codex/config.toml": "model = \"o4\"\n", "README.md": "x"})

	if tracked := trackedFolderInstallFiles(repo, "codex"); len(tracked) != 1 || tracked[0] != ".codex/config.toml" {
		t.Fatalf("want the tracked Codex config, got %v", tracked)
	}
	if tracked := trackedFolderInstallFiles(repo, "opencode"); len(tracked) != 0 {
		t.Fatalf("opencode would create only new files, got %v", tracked)
	}
}

func TestRunConnectWithDirRefusesToEditTrackedFilesWithoutTheFlag(t *testing.T) {
	repo := gitRepoTracking(t, map[string]string{".codex/config.toml": "model = \"o4\"\n"})
	withConnectDir(t, repo)
	original := connectEditTrackedFiles
	t.Cleanup(func() { connectEditTrackedFiles = original })
	connectEditTrackedFiles = false

	err := runConnect(&cobra.Command{}, []string{"codex"})

	if err == nil || !strings.Contains(err.Error(), "--edit-tracked-files") {
		t.Fatalf("want a refusal naming the flag, got %v", err)
	}
}

func TestConfirmOneFolderInstallAsksBeforeEditingTrackedFiles(t *testing.T) {
	repo := gitRepoTracking(t, map[string]string{".codex/config.toml": "model = \"o4\"\n"})
	original := connectEditTrackedFiles
	t.Cleanup(func() { connectEditTrackedFiles = original })
	connectEditTrackedFiles = false
	p, out := answering("2\n" + repo + "\n1\n")

	folder, install := chooseInstallScope(p, setupAgent{target: "codex", label: "Codex"})

	if folder != repo || !install || !connectEditTrackedFiles {
		t.Fatalf("accepting should allow the edit, got folder=%q install=%v edit=%v", folder, install, connectEditTrackedFiles)
	}
	if !strings.Contains(out.String(), ".codex/config.toml") || !strings.Contains(out.String(), "edit those tracked files") {
		t.Fatalf("the tracked file should be named in the question:\n%s", out)
	}
}
