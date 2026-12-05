package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	claudeFolderInstructions   = ".claude/rules/codastre.md"
	claudeFolderMCPConfig      = ".mcp.json"
	codexFolderConfig          = ".codex/config.toml"
	opencodeFolderConfigDir    = ".opencode"
	opencodeFolderInstructions = ".opencode/codastre.md"
	piFolderAgentDir           = ".pi"
	piFolderInstructions       = ".pi/APPEND_SYSTEM.md"
)

type folderInstall struct {
	plan     func(folder string) []planItem
	creates  []string
	trustTip string
}

var folderInstalls = map[string]folderInstall{
	"claude": {
		plan: func(folder string) []planItem {
			return []planItem{
				{"The Codastre plugin, turned on for " + displayPath(folder) + " only", "skills and hooks that steer the agent to Codastre"},
				{"Its MCP server (codastre serve)", "gives the agent the Codastre search tools"},
				{"Instructions in " + inFolder(folder, claudeFolderInstructions), instructionsPlanWhy},
			}
		},
		creates: []string{claudeFolderInstructions, claudeFolderMCPConfig},
	},
	"codex": {
		plan: func(folder string) []planItem {
			return []planItem{{"The MCP server in " + inFolder(folder, codexFolderConfig), "gives Codex the Codastre search tools"}}
		},
		creates:  []string{codexFolderConfig},
		trustTip: "Codex reads this folder's config only once you trust the folder.",
	},
	"opencode": {
		plan: func(folder string) []planItem {
			return []planItem{
				{"The MCP server (codastre serve) in " + inFolder(folder, opencodeFolderConfigDir, "opencode.json"),
					"gives opencode the Codastre search tools; the API key stays in your keychain"},
				{"Codastre skills in " + inFolder(folder, opencodeFolderConfigDir, "skills"), "search tips opencode loads when it needs them"},
				{"Instructions in " + inFolder(folder, opencodeFolderInstructions), instructionsPlanWhy},
			}
		},
		creates: []string{
			".opencode/opencode.json", ".opencode/opencode.jsonc", opencodeFolderInstructions, ".opencode/skills/codastre-*",
		},
	},
	"pi": {
		plan: func(folder string) []planItem {
			return []planItem{
				{"The MCP server in " + inFolder(folder, piFolderAgentDir, "mcp.json"), "gives pi the Codastre search tools"},
				{"Codastre skills in " + inFolder(folder, piFolderAgentDir, "skills"), "search tips pi loads when it needs them"},
				{"Instructions in " + inFolder(folder, piFolderInstructions), instructionsPlanWhy},
			}
		},
		creates:  []string{".pi/mcp.json", piFolderInstructions, ".pi/skills/codastre-*"},
		trustTip: "pi loads this folder's MCP server and skills only once you trust the folder.",
	},
}

func codexInstallConfigPath() (string, error) {
	folder, err := installFolder()
	if err != nil || folder == "" {
		return codexConfigPath()
	}
	return filepath.Join(folder, codexFolderConfig), nil
}

func inFolder(folder string, parts ...string) string {
	return displayPath(filepath.Join(append([]string{folder}, parts...)...))
}

func installFolder() (string, error) {
	if connectDir == "" {
		return "", nil
	}
	folder, err := filepath.Abs(expandHome(connectDir))
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return "", fmt.Errorf("--dir %s is not a folder", connectDir)
	}
	return folder, nil
}

func withWorkingDir(dir string, run func() error) error {
	previous, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	defer os.Chdir(previous)
	return run()
}

func keepFolderInstallOutOfGit(folder, target string) {
	install, ok := folderInstalls[target]
	if !ok {
		return
	}
	exclude, err := gitExcludeFile(folder)
	if err != nil {
		return
	}
	current, _ := os.ReadFile(exclude)
	existing := map[string]bool{}
	for _, line := range strings.Split(string(current), "\n") {
		existing[strings.TrimSpace(line)] = true
	}
	var missing []string
	for _, path := range install.creates {
		if pattern := "/" + path; !existing[pattern] {
			missing = append(missing, pattern)
		}
	}
	if len(missing) == 0 {
		return
	}
	prefix := ""
	if len(current) > 0 && !strings.HasSuffix(string(current), "\n") {
		prefix = "\n"
	}
	addition := prefix + "# codastre setup (one-folder install)\n" + strings.Join(missing, "\n") + "\n"
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.WriteString(addition)
}

func trackedFolderInstallFiles(folder, target string) []string {
	install, ok := folderInstalls[target]
	if !ok || folder == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := append([]string{"-C", folder, "ls-files", "--"}, install.creates...)
	output, err := exec.CommandContext(ctx, "git", args...).Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(output))
}

func gitExcludeFile(folder string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	topLevel, err := exec.CommandContext(ctx, "git", "-C", folder, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", err
	}
	if resolvedFolder, _ := filepath.EvalSymlinks(folder); strings.TrimSpace(string(topLevel)) != resolvedFolder {
		return "", fmt.Errorf("%s is not the top of its repository", folder)
	}
	exclude, err := exec.CommandContext(ctx, "git", "-C", folder, "rev-parse", "--git-path", "info/exclude").Output()
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(string(exclude))
	if !filepath.IsAbs(path) {
		path = filepath.Join(folder, path)
	}
	return path, nil
}
