package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tailscale/hujson"
)

const codexServersPrefix = "[mcp_servers."

type codastreMCPEntry struct {
	file           mcpConfigFile
	tablePointer   []string
	name           string
	command        string
	commandMissing bool
	runsThisBinary bool
	overridesIn    string
}

func (e codastreMCPEntry) inClaudeProject() bool {
	return len(e.tablePointer) > 0 && e.tablePointer[0] == "projects"
}

func (e codastreMCPEntry) stale() bool {
	return e.commandMissing || (e.overridesIn != "" && !e.runsThisBinary)
}

func (e codastreMCPEntry) location() string {
	if e.overridesIn != "" && e.overridesIn != e.file.overridesIn {
		return displayPath(e.file.path) + " (project " + displayPath(e.overridesIn) + ")"
	}
	return displayPath(e.file.path)
}

func (e codastreMCPEntry) problem() string {
	if e.commandMissing {
		return "runs " + e.command + ", which no longer exists"
	}
	return "overrides your global Codastre setup in " + displayPath(e.overridesIn)
}

func staleCodastreMCPEntries(files []mcpConfigFile) []codastreMCPEntry {
	var stale []codastreMCPEntry
	seen := map[string]bool{}
	for _, file := range files {
		if seen[file.path] {
			continue
		}
		seen[file.path] = true
		for _, entry := range codastreMCPEntries(file) {
			if entry.stale() {
				stale = append(stale, entry)
			}
		}
	}
	return stale
}

func codastreMCPEntries(file mcpConfigFile) []codastreMCPEntry {
	var entries []codastreMCPEntry
	for _, table := range readServerTables(file) {
		overridesIn := table.overridesIn
		if overridesIn == "" {
			overridesIn = file.overridesIn
		}
		for _, name := range sortedKeys(table.servers) {
			server, _ := table.servers[name].(map[string]any)
			command := serverCommand(server)
			if !isCodastreServer(name, command) {
				continue
			}
			entries = append(entries, codastreMCPEntry{
				file:           file,
				tablePointer:   table.pointer,
				name:           name,
				command:        command,
				commandMissing: command != "" && commandIsMissing(command),
				runsThisBinary: commandRunsThisBinary(command),
				overridesIn:    overridesIn,
			})
		}
	}
	return entries
}

func readServerTables(file mcpConfigFile) []serverTable {
	content, err := os.ReadFile(file.path)
	if err != nil {
		return nil
	}
	if file.format == tomlMCPConfig {
		return []serverTable{{servers: codexMCPServers(string(content))}}
	}
	standard, err := hujson.Standardize(append([]byte(nil), content...))
	if err != nil {
		return nil
	}
	var root map[string]any
	if json.Unmarshal(standard, &root) != nil {
		return nil
	}
	return file.tables(root)
}

func serverCommand(server map[string]any) string {
	switch command := server["command"].(type) {
	case string:
		return command
	case []any:
		if len(command) > 0 {
			first, _ := command[0].(string)
			return first
		}
	}
	return ""
}

func isCodastreServer(name, command string) bool {
	return strings.Contains(strings.ToLower(name), binaryName) || filepath.Base(command) == binaryName
}

func commandIsMissing(command string) bool {
	if filepath.IsAbs(command) {
		_, err := os.Stat(command)
		return err != nil
	}
	_, err := setupLookPath(command)
	return err != nil
}

func commandRunsThisBinary(command string) bool {
	if command == "" {
		return false
	}
	current, err := currentExecutable()
	if err != nil {
		return false
	}
	if !filepath.IsAbs(command) {
		if command, err = setupLookPath(command); err != nil {
			return false
		}
	}
	resolved, err := filepath.EvalSymlinks(command)
	return err == nil && resolved == current
}

func codexMCPServers(content string) map[string]any {
	servers := map[string]any{}
	current := ""
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			current = codexServerName(line)
			if current != "" {
				servers[current] = map[string]any{}
			}
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if current == "" || !found || strings.TrimSpace(key) != "command" {
			continue
		}
		if command, err := strconv.Unquote(strings.TrimSpace(value)); err == nil {
			servers[current] = map[string]any{"command": command}
		}
	}
	return servers
}

func codexServerName(header string) string {
	if !strings.HasPrefix(header, codexServersPrefix) || !strings.HasSuffix(header, "]") {
		return ""
	}
	name := strings.TrimSuffix(strings.TrimPrefix(header, codexServersPrefix), "]")
	if strings.ContainsAny(name, ".\"' ") {
		return ""
	}
	return name
}

func withoutCodexServer(content, name string) string {
	header := codexServersPrefix + name + "]"
	subtablePrefix := codexServersPrefix + name + "."
	var kept []string
	inRemovedServer := false
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inRemovedServer = trimmed == header || strings.HasPrefix(trimmed, subtablePrefix)
		}
		if !inRemovedServer {
			kept = append(kept, line)
		}
	}
	return strings.TrimRight(strings.Join(kept, "\n"), "\n") + "\n"
}
