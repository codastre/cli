package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func writeClaudePlugins(t *testing.T, home, entries string) {
	t.Helper()
	writeTestFile(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"),
		`{"version": 2, "plugins": {"codastre@acme": [`+entries+`], "other@acme": [{"scope": "user"}]}}`)
}

func TestDetectInstallsReadsClaudePluginScopes(t *testing.T) {
	home := isolateMCPConfigHome(t)
	writeClaudePlugins(t, home, `{"scope": "user"}, {"scope": "local", "projectPath": "/work/demo"}`)

	got := detectInstalls("claude")

	if !got.everyFolder || len(got.folders) != 1 || got.folders[0] != "/work/demo" {
		t.Fatalf("got %+v", got)
	}
	if got.describe() != "Codastre in every folder and in /work/demo" {
		t.Fatalf("got %q", got.describe())
	}
}

func TestDetectInstallsReadsGlobalConfigsAndRecordedFolders(t *testing.T) {
	home := isolateMCPConfigHome(t)
	folder := t.TempDir()
	writeTestFile(t, filepath.Join(home, ".config", "opencode", "opencode.json"), `{"mcp": {"codastre": {"command": ["codastre", "serve"]}}}`)
	if err := rememberFolderInstall("opencode", folder); err != nil {
		t.Fatal(err)
	}

	if got := detectInstalls("opencode"); !got.everyFolder || len(got.folders) != 1 || got.folders[0] != folder {
		t.Fatalf("got %+v", got)
	}
	if got := detectInstalls("codex"); got.found() {
		t.Fatalf("codex has no install, got %+v", got)
	}
}

func TestDescribeInstalls(t *testing.T) {
	cases := map[string]existingInstalls{
		"":                         {},
		"Codastre in every folder": {everyFolder: true},
		"Codastre in /a only":      {folders: []string{"/a"}},
		"Codastre in 2 folders":    {folders: []string{"/a", "/b"}},
		"Codastre in every folder and in 2 folders": {everyFolder: true, folders: []string{"/a", "/b"}},
	}
	for want, installs := range cases {
		if got := installs.describe(); got != want {
			t.Errorf("%+v: got %q, want %q", installs, got, want)
		}
	}
}

func TestChooseInstallSwitchOffersToRemoveTheEveryFolderInstall(t *testing.T) {
	home := isolateMCPConfigHome(t)
	writeTestFile(t, filepath.Join(home, ".config", "opencode", "opencode.json"), `{"mcp": {"codastre": {"command": ["codastre"]}}}`)
	p, out := answering("1\n")

	got := chooseInstallSwitch(p, opencodeAgent, "/work/demo")

	if !got.removeEveryFolder || !strings.Contains(out.String(), "already installed for every folder") {
		t.Fatalf("got %+v\n%s", got, out)
	}
	if got := chooseInstallSwitch(&prompter{out: &bytes.Buffer{}, yes: true}, opencodeAgent, "/work/demo"); got.removeEveryFolder {
		t.Fatal("--yes must keep the every-folder install")
	}
}

func TestChooseInstallSwitchOffersToRemoveFolderInstallsWhenGoingGlobal(t *testing.T) {
	isolateMCPConfigHome(t)
	folder := t.TempDir()
	if err := rememberFolderInstall("opencode", folder); err != nil {
		t.Fatal(err)
	}
	p, _ := answering("1\n")

	if got := chooseInstallSwitch(p, opencodeAgent, ""); len(got.removeFolders) != 1 || got.removeFolders[0] != folder {
		t.Fatalf("got %+v", got)
	}
}

func TestRemoveFolderInstallUndoesAnOpencodeFolderInstall(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeOpencodeEnvironment(t)
	t.Setenv("HOME", t.TempDir())
	folder := t.TempDir()
	withConnectDir(t, folder)
	runConnectOpencode(t, srv.URL)
	if err := rememberFolderInstall("opencode", folder); err != nil {
		t.Fatal(err)
	}

	if err := removeFolderInstall(&cobra.Command{}, "opencode", folder); err != nil {
		t.Fatal(err)
	}

	config := readTestFile(t, filepath.Join(folder, ".opencode", "opencode.json"))
	if strings.Contains(config, `"codastre"`) || strings.Contains(config, opencodeFolderInstructions) {
		t.Fatalf("the MCP entry and the instructions file should be gone:\n%s", config)
	}
	if fileExists(filepath.Join(folder, opencodeFolderInstructions)) || len(findCodastreSkills(filepath.Join(folder, ".opencode", "skills"))) != 0 {
		t.Fatal("the instructions file and the skills should be removed")
	}
	if len(loadFolderInstalls()["opencode"]) != 0 {
		t.Fatal("the folder should be forgotten")
	}
}

func TestRemoveEveryFolderInstallUndoesAPiInstall(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	agentDir, _ := fakePiEnvironment(t, nil)
	writeTestFile(t, filepath.Join(agentDir, "AGENTS.md"), "# Mine\n")
	c := &cobra.Command{}
	c.SetOut(&bytes.Buffer{})
	if err := connectPi(c, "codastre", srv.URL); err != nil {
		t.Fatal(err)
	}

	if err := removeEveryFolderInstall(c, "pi"); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(readTestFile(t, filepath.Join(agentDir, "mcp.json")), `"codastre"`) {
		t.Fatal("the MCP entry should be gone")
	}
	if agents := readTestFile(t, filepath.Join(agentDir, "AGENTS.md")); agents != "# Mine\n" {
		t.Fatalf("only the Codastre block should be removed, got %q", agents)
	}
	if len(findCodastreSkills(filepath.Join(agentDir, "skills"))) != 0 {
		t.Fatal("the skills should be removed")
	}
}

func TestRemoveClaudeInstallsUninstallTheRightPluginScope(t *testing.T) {
	home := isolateMCPConfigHome(t)
	folder := t.TempDir()
	writeTestFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "# Mine\n\n"+instructionsBlock())
	writeTestFile(t, filepath.Join(folder, claudeFolderInstructions), instructionsBlock())
	var uninstalled []string
	original := uninstallClaudePlugin
	t.Cleanup(func() { uninstallClaudePlugin = original })
	uninstallClaudePlugin = func(_ *cobra.Command, scope, folder string) error {
		uninstalled = append(uninstalled, scope+":"+folder)
		return nil
	}

	if err := removeEveryFolderInstall(&cobra.Command{}, "claude"); err != nil {
		t.Fatal(err)
	}
	if err := removeFolderInstall(&cobra.Command{}, "claude", folder); err != nil {
		t.Fatal(err)
	}

	if strings.Join(uninstalled, ",") != "user:,local:"+folder {
		t.Fatalf("uninstalled %v", uninstalled)
	}
	if got := readTestFile(t, filepath.Join(home, ".claude", "CLAUDE.md")); got != "# Mine\n" {
		t.Fatalf("only the block should leave CLAUDE.md, got %q", got)
	}
	if _, err := os.Stat(filepath.Join(folder, ".claude", "rules")); err == nil {
		t.Fatal("the folder's rule file, its backup and the emptied rules folder should all be gone")
	}
}

func TestWithoutInstructionsKeepsTheUsersText(t *testing.T) {
	block := instructionsBlock()
	cases := map[string]string{
		block:                         "",
		"# Mine\n\n" + block:          "# Mine\n",
		block + "\n# After\n":         "# After\n",
		"# A\n\n" + block + "\n# B\n": "# A\n\n# B\n",
		"no block here\n":             "no block here\n",
	}
	for input, want := range cases {
		if got := withoutInstructions(input); got != want {
			t.Errorf("withoutInstructions(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRemoveFolderInstallUndoesAnOpencode2FolderInstall(t *testing.T) {
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()
	fakeOpencodeEnvironment(t)
	fakeOpencodeVersion(t, "opencode v2.3.0")
	t.Setenv("HOME", t.TempDir())
	folder := t.TempDir()
	withConnectDir(t, folder)
	runConnectOpencode(t, srv.URL)
	configPath := filepath.Join(folder, ".opencode", "opencode.json")
	if !strings.Contains(readTestFile(t, configPath), `"servers"`) {
		t.Fatalf("opencode 2 should get the entry under mcp.servers:\n%s", readTestFile(t, configPath))
	}
	if len(topLevelCodastreEntries(folderAgentMCPFiles("opencode", folder)[0])) != 1 {
		t.Fatal("install detection should find the mcp.servers entry")
	}
	if err := rememberFolderInstall("opencode", folder); err != nil {
		t.Fatal(err)
	}

	if err := removeFolderInstall(&cobra.Command{}, "opencode", folder); err != nil {
		t.Fatal(err)
	}

	if config := readTestFile(t, configPath); strings.Contains(config, `"codastre"`) {
		t.Fatalf("the mcp.servers entry should be gone:\n%s", config)
	}
}
