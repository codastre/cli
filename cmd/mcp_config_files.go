package cmd

import (
	"os"
	"path/filepath"
	"sort"
)

type mcpConfigFormat int

const (
	jsonMCPConfig mcpConfigFormat = iota
	tomlMCPConfig
)

type mcpConfigFile struct {
	path        string
	format      mcpConfigFormat
	tables      func(root map[string]any) []serverTable
	overridesIn string
}

type serverTable struct {
	pointer     []string
	servers     map[string]any
	overridesIn string
}

func globalMCPConfigFiles() []mcpConfigFile {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	files := []mcpConfigFile{
		{path: filepath.Join(home, ".claude.json"), tables: claudeUserServerTables},
		{path: filepath.Join(home, ".claude", "mcp_settings.json"), tables: serverTablesUnder("mcpServers")},
		{path: filepath.Join(home, ".cursor", "mcp.json"), tables: serverTablesUnder("mcpServers")},
		{path: filepath.Join(home, ".codex", "config.toml"), format: tomlMCPConfig},
	}
	if dir, err := opencodeConfigDir(); err == nil {
		files = append(files, opencodeConfigFiles(dir, "")...)
	}
	if dir, err := piAgentDir(); err == nil {
		files = append(files, mcpConfigFile{path: filepath.Join(dir, "mcp.json"), tables: serverTablesUnder("mcpServers")})
	}
	return files
}

func repoMCPConfigFiles(repo string) []mcpConfigFile {
	files := []mcpConfigFile{
		{path: filepath.Join(repo, ".mcp.json"), tables: serverTablesUnder("mcpServers"), overridesIn: repo},
		{path: filepath.Join(repo, ".cursor", "mcp.json"), tables: serverTablesUnder("mcpServers"), overridesIn: repo},
		{path: filepath.Join(repo, ".vscode", "mcp.json"), tables: serverTablesUnder("servers"), overridesIn: repo},
		{path: filepath.Join(repo, ".codex", "config.toml"), format: tomlMCPConfig, overridesIn: repo},
	}
	files = append(files, opencodeConfigFiles(repo, repo)...)
	return append(files, opencodeConfigFiles(filepath.Join(repo, ".opencode"), repo)...)
}

func opencodeConfigFiles(dir, overridesIn string) []mcpConfigFile {
	files := make([]mcpConfigFile, 0, len(opencodeConfigNames))
	for _, name := range opencodeConfigNames {
		files = append(files, mcpConfigFile{path: filepath.Join(dir, name), tables: opencodeServerTables, overridesIn: overridesIn})
	}
	return files
}

func opencodeServerTables(root map[string]any) []serverTable {
	mcp, _ := root["mcp"].(map[string]any)
	var tables []serverTable
	servers, hasServersShape := mcp["servers"].(map[string]any)
	if hasServersShape && servers["type"] == nil && len(servers) > 0 {
		tables = append(tables, serverTable{pointer: []string{"mcp", "servers"}, servers: servers})
	}
	legacy := map[string]any{}
	for name, server := range mcp {
		if name != "servers" {
			legacy[name] = server
		}
	}
	if len(legacy) > 0 {
		tables = append(tables, serverTable{pointer: []string{"mcp"}, servers: legacy})
	}
	return tables
}

func serverTablesUnder(key string) func(map[string]any) []serverTable {
	return func(root map[string]any) []serverTable {
		servers, _ := root[key].(map[string]any)
		if len(servers) == 0 {
			return nil
		}
		return []serverTable{{pointer: []string{key}, servers: servers}}
	}
}

func claudeUserServerTables(root map[string]any) []serverTable {
	tables := serverTablesUnder("mcpServers")(root)
	projects, _ := root["projects"].(map[string]any)
	for _, project := range sortedKeys(projects) {
		settings, _ := projects[project].(map[string]any)
		servers, _ := settings["mcpServers"].(map[string]any)
		if len(servers) == 0 {
			continue
		}
		tables = append(tables, serverTable{
			pointer:     []string{"projects", project, "mcpServers"},
			servers:     servers,
			overridesIn: project,
		})
	}
	return tables
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
