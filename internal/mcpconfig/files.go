package mcpconfig

import (
	"path/filepath"
	"sort"
)

type Format int

const (
	JSON Format = iota
	TOML
)

var OpencodeConfigNames = []string{"opencode.json", "opencode.jsonc"}

type File struct {
	Path        string
	Format      Format
	Tables      func(root map[string]any) []Table
	OverridesIn string
}

type Table struct {
	Pointer     []string
	Servers     map[string]any
	OverridesIn string
}

// AgentDirs leaves a directory empty when the agent's location could not be resolved.
type AgentDirs struct {
	Home     string
	Opencode string
	Pi       string
}

func GlobalFiles(dirs AgentDirs) []File {
	files := []File{
		{Path: filepath.Join(dirs.Home, ".claude.json"), Tables: ClaudeUserServerTables},
		{Path: filepath.Join(dirs.Home, ".claude", "mcp_settings.json"), Tables: ServerTablesUnder("mcpServers")},
		{Path: filepath.Join(dirs.Home, ".cursor", "mcp.json"), Tables: ServerTablesUnder("mcpServers")},
		{Path: filepath.Join(dirs.Home, ".codex", "config.toml"), Format: TOML},
	}
	if dirs.Opencode != "" {
		files = append(files, OpencodeFiles(dirs.Opencode, "")...)
	}
	if dirs.Pi != "" {
		files = append(files, File{Path: filepath.Join(dirs.Pi, "mcp.json"), Tables: ServerTablesUnder("mcpServers")})
	}
	return files
}

func RepoFiles(repo string) []File {
	files := []File{
		{Path: filepath.Join(repo, ".mcp.json"), Tables: ServerTablesUnder("mcpServers"), OverridesIn: repo},
		{Path: filepath.Join(repo, ".cursor", "mcp.json"), Tables: ServerTablesUnder("mcpServers"), OverridesIn: repo},
		{Path: filepath.Join(repo, ".vscode", "mcp.json"), Tables: ServerTablesUnder("servers"), OverridesIn: repo},
		{Path: filepath.Join(repo, ".codex", "config.toml"), Format: TOML, OverridesIn: repo},
	}
	files = append(files, OpencodeFiles(repo, repo)...)
	return append(files, OpencodeFiles(filepath.Join(repo, ".opencode"), repo)...)
}

func OpencodeFiles(dir, overridesIn string) []File {
	files := make([]File, 0, len(OpencodeConfigNames))
	for _, name := range OpencodeConfigNames {
		files = append(files, File{Path: filepath.Join(dir, name), Tables: opencodeServerTables, OverridesIn: overridesIn})
	}
	return files
}

func ServerTablesUnder(key string) func(map[string]any) []Table {
	return func(root map[string]any) []Table {
		servers, _ := root[key].(map[string]any)
		if len(servers) == 0 {
			return nil
		}
		return []Table{{Pointer: []string{key}, Servers: servers}}
	}
}

func opencodeServerTables(root map[string]any) []Table {
	mcp, _ := root["mcp"].(map[string]any)
	var tables []Table
	servers, hasServersShape := mcp["servers"].(map[string]any)
	if hasServersShape && servers["type"] == nil && len(servers) > 0 {
		tables = append(tables, Table{Pointer: []string{"mcp", "servers"}, Servers: servers})
	}
	legacy := map[string]any{}
	for name, server := range mcp {
		if name != "servers" {
			legacy[name] = server
		}
	}
	if len(legacy) > 0 {
		tables = append(tables, Table{Pointer: []string{"mcp"}, Servers: legacy})
	}
	return tables
}

func ClaudeUserServerTables(root map[string]any) []Table {
	tables := ServerTablesUnder("mcpServers")(root)
	projects, _ := root["projects"].(map[string]any)
	for _, project := range sortedKeys(projects) {
		settings, _ := projects[project].(map[string]any)
		servers, _ := settings["mcpServers"].(map[string]any)
		if len(servers) == 0 {
			continue
		}
		tables = append(tables, Table{
			Pointer:     []string{"projects", project, "mcpServers"},
			Servers:     servers,
			OverridesIn: project,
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
