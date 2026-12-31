package mcpconfig

import (
	"encoding/json"
	"strings"

	"github.com/tailscale/hujson"
)

func withoutEntry(entry Entry, content []byte) ([]byte, error) {
	if entry.File.Format == TOML {
		return []byte(withoutCodexServer(string(content), entry.Name)), nil
	}
	value, err := hujson.Parse(content)
	if err != nil {
		return nil, err
	}
	removal, err := json.Marshal([]map[string]string{{
		"op":   "remove",
		"path": jsonPointer(append(append([]string{}, entry.TablePointer...), entry.Name)),
	}})
	if err != nil {
		return nil, err
	}
	if err := value.Patch(removal); err != nil {
		return nil, err
	}
	return value.Pack(), nil
}

func jsonPointer(segments []string) string {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	var pointer strings.Builder
	for _, segment := range segments {
		pointer.WriteString("/" + escape.Replace(segment))
	}
	return pointer.String()
}
