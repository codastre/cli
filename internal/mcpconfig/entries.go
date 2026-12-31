package mcpconfig

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/tailscale/hujson"
)

type Entry struct {
	File           File
	TablePointer   []string
	Name           string
	Command        string
	CommandMissing bool
	RunsThisBinary bool
	OverridesIn    string
}

func (e Entry) Stale() bool {
	return e.CommandMissing || (e.OverridesIn != "" && !e.RunsThisBinary)
}

func (e Entry) InClaudeProject() bool {
	return len(e.TablePointer) > 0 && e.TablePointer[0] == "projects"
}

func codastreServers(file File, content []byte, binaryName string) []Entry {
	var entries []Entry
	for _, table := range serverTables(file, content) {
		overridesIn := table.OverridesIn
		if overridesIn == "" {
			overridesIn = file.OverridesIn
		}
		for _, name := range sortedKeys(table.Servers) {
			server, _ := table.Servers[name].(map[string]any)
			command := serverCommand(server)
			if !isCodastreServer(binaryName, name, command) {
				continue
			}
			entries = append(entries, Entry{
				File:         file,
				TablePointer: table.Pointer,
				Name:         name,
				Command:      command,
				OverridesIn:  overridesIn,
			})
		}
	}
	return entries
}

func serverTables(file File, content []byte) []Table {
	if file.Format == TOML {
		return []Table{{Servers: codexServers(string(content))}}
	}
	standard, err := hujson.Standardize(append([]byte(nil), content...))
	if err != nil {
		return nil
	}
	var root map[string]any
	if json.Unmarshal(standard, &root) != nil {
		return nil
	}
	return file.Tables(root)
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

func isCodastreServer(binaryName, name, command string) bool {
	return strings.Contains(strings.ToLower(name), binaryName) || filepath.Base(command) == binaryName
}
