package mcpconfig

import (
	"strconv"
	"strings"
)

const codexServersPrefix = "[mcp_servers."

func codexServers(content string) map[string]any {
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
