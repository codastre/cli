package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/codastre/cli/internal/mcpconfig"
)

type existingInstalls struct {
	everyFolder bool
	folders     []string
}

func (e existingInstalls) found() bool {
	return e.everyFolder || len(e.folders) > 0
}

func (e existingInstalls) describe() string {
	var folders string
	switch len(e.folders) {
	case 0:
	case 1:
		folders = displayPath(e.folders[0])
	default:
		folders = countLabel(len(e.folders), "folder")
	}
	switch {
	case e.everyFolder && folders != "":
		return "Codastre in every folder and in " + folders
	case e.everyFolder:
		return "Codastre in every folder"
	case len(e.folders) == 1:
		return "Codastre in " + folders + " only"
	case folders != "":
		return "Codastre in " + folders
	}
	return ""
}

type claudePluginInstall struct {
	key         string
	scope       string
	projectPath string
}

func claudePluginInstalls() []claudePluginInstall {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	content, err := os.ReadFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"))
	if err != nil {
		return nil
	}
	var file struct {
		Plugins map[string][]struct {
			Scope       string `json:"scope"`
			ProjectPath string `json:"projectPath"`
		} `json:"plugins"`
	}
	if json.Unmarshal(content, &file) != nil {
		return nil
	}
	var installs []claudePluginInstall
	for _, key := range sortedPluginKeys(file.Plugins) {
		if !strings.HasPrefix(key, binaryName+"@") {
			continue
		}
		for _, entry := range file.Plugins[key] {
			installs = append(installs, claudePluginInstall{key: key, scope: entry.Scope, projectPath: entry.ProjectPath})
		}
	}
	return installs
}

func sortedPluginKeys[V any](plugins map[string]V) []string {
	keys := make([]string, 0, len(plugins))
	for key := range plugins {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func detectInstalls(target string) existingInstalls {
	var installs existingInstalls
	for _, folder := range loadFolderInstalls()[target] {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			installs.folders = append(installs.folders, folder)
		}
	}
	if target == "claude" {
		for _, plugin := range claudePluginInstalls() {
			switch {
			case plugin.scope == "user":
				installs.everyFolder = true
			case plugin.projectPath != "" && !slices.Contains(installs.folders, plugin.projectPath):
				installs.folders = append(installs.folders, plugin.projectPath)
			}
		}
	}
	for _, file := range globalAgentMCPFiles(target) {
		if len(mcpConfigScanner().TopLevelEntries(file)) > 0 {
			installs.everyFolder = true
		}
	}
	slices.Sort(installs.folders)
	return installs
}

func globalAgentMCPFiles(target string) []mcpconfig.File {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	switch target {
	case "claude":
		return []mcpconfig.File{{Path: filepath.Join(home, ".claude.json"), Tables: mcpconfig.ServerTablesUnder("mcpServers")}}
	case "codex":
		return []mcpconfig.File{{Path: filepath.Join(home, ".codex", "config.toml"), Format: mcpconfig.TOML}}
	case "opencode":
		if dir, err := opencodeConfigDir(); err == nil {
			return mcpconfig.OpencodeFiles(dir, "")
		}
	case "pi":
		if dir, err := piAgentDir(); err == nil {
			return []mcpconfig.File{{Path: filepath.Join(dir, "mcp.json"), Tables: mcpconfig.ServerTablesUnder("mcpServers")}}
		}
	}
	return nil
}

func folderAgentMCPFiles(target, folder string) []mcpconfig.File {
	switch target {
	case "claude":
		return []mcpconfig.File{{Path: filepath.Join(folder, claudeFolderMCPConfig), Tables: mcpconfig.ServerTablesUnder("mcpServers")}}
	case "codex":
		return []mcpconfig.File{{Path: filepath.Join(folder, codexFolderConfig), Format: mcpconfig.TOML}}
	case "opencode":
		return mcpconfig.OpencodeFiles(filepath.Join(folder, opencodeFolderConfigDir), "")
	case "pi":
		return []mcpconfig.File{{Path: filepath.Join(folder, piFolderAgentDir, "mcp.json"), Tables: mcpconfig.ServerTablesUnder("mcpServers")}}
	}
	return nil
}

func installedHint(target string) string {
	description := detectInstalls(target).describe()
	if description == "" {
		return ""
	}
	return fmt.Sprintf(" · %s", description)
}
