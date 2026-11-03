package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tailscale/hujson"
)

const (
	defaultJSONIndentUnit                 = "  "
	newOpencodeConfigFileMode fs.FileMode = 0o600
)

var opencodeConfigNames = []string{"opencode.json", "opencode.jsonc"}

func opencodeConfigFile(configDir string) string {
	for _, name := range opencodeConfigNames {
		if path := filepath.Join(configDir, name); fileExists(path) {
			return path
		}
	}
	return filepath.Join(configDir, opencodeConfigNames[0])
}

type opencodeMCPUpdate struct {
	previous map[string]any
	existed  bool
}

func writeOpencodeMCPEntry(path, name string, entry map[string]any) (opencodeMCPUpdate, error) {
	content, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return opencodeMCPUpdate{}, fmt.Errorf("read %s: %w", path, err)
	}
	if strings.TrimSpace(string(content)) == "" {
		content = []byte("{}\n")
	}
	root, err := hujson.Parse(content)
	if err != nil {
		return opencodeMCPUpdate{}, fmt.Errorf("parse %s: %w", path, err)
	}
	update, err := upsertOpencodeMCPEntry(&root, name, entry)
	if err != nil {
		return update, fmt.Errorf("update %s: %w", path, err)
	}
	return update, writeOpencodeConfig(path, root.Pack())
}

func upsertOpencodeMCPEntry(root *hujson.Value, name string, entry map[string]any) (opencodeMCPUpdate, error) {
	rootObject, ok := root.Value.(*hujson.Object)
	if !ok {
		return opencodeMCPUpdate{}, errors.New("the config is not a JSON object")
	}
	memberIndent, unit := objectIndent(rootObject, "", defaultJSONIndentUnit)

	if native := root.Find("/mcp/servers/" + name); native != nil && !isLegacyMCPEntry(root.Find("/mcp/servers")) {
		return replaceJSONValue(native, nativeOpencodeEntry(entry), memberIndent+unit+unit, unit)
	}
	if legacy := root.Find("/mcp/" + name); legacy != nil {
		return replaceJSONValue(legacy, entry, memberIndent+unit, unit)
	}
	mcp := root.Find("/mcp")
	if mcp == nil {
		return opencodeMCPUpdate{}, appendJSONMember(rootObject, "", unit, "mcp", map[string]any{name: entry})
	}
	mcpObject, ok := mcp.Value.(*hujson.Object)
	if !ok {
		return opencodeMCPUpdate{}, errors.New(`"mcp" is not a JSON object`)
	}
	return opencodeMCPUpdate{}, appendJSONMember(mcpObject, memberIndent, unit, name, entry)
}

func isLegacyMCPEntry(servers *hujson.Value) bool {
	var probe struct{ Type string }
	return json.Unmarshal(standardJSON(*servers), &probe) == nil && probe.Type != ""
}

func nativeOpencodeEntry(entry map[string]any) map[string]any {
	native := map[string]any{}
	for key, value := range entry {
		native[key] = value
	}
	delete(native, "enabled")
	native["disabled"] = false
	return native
}

func replaceJSONValue(target *hujson.Value, entry map[string]any, indent, unit string) (opencodeMCPUpdate, error) {
	update := opencodeMCPUpdate{existed: true}
	_ = json.Unmarshal(standardJSON(*target), &update.previous)
	replacement, err := indentedJSONValue(entry, indent, unit)
	if err != nil {
		return update, err
	}
	target.Value = replacement.Value
	return update, nil
}

func appendJSONMember(object *hujson.Object, parentIndent, unit, key string, value any) error {
	memberIndent, _ := objectIndent(object, parentIndent, unit)
	name, err := hujson.Parse([]byte(fmt.Sprintf("%q", key)))
	if err != nil {
		return err
	}
	name.BeforeExtra = hujson.Extra("\n" + memberIndent)
	member, err := indentedJSONValue(value, memberIndent, unit)
	if err != nil {
		return err
	}
	member.BeforeExtra = hujson.Extra(" ")
	if count := len(object.Members); count > 0 && object.Members[count-1].Value.AfterExtra != nil {
		member.AfterExtra = hujson.Extra{}
	}
	if len(object.Members) == 0 {
		object.AfterExtra = hujson.Extra("\n" + parentIndent)
	}
	object.Members = append(object.Members, hujson.ObjectMember{Name: name, Value: member})
	return nil
}

func objectIndent(object *hujson.Object, parentIndent, fallbackUnit string) (memberIndent, unit string) {
	if len(object.Members) == 0 {
		return parentIndent + fallbackUnit, fallbackUnit
	}
	before := string(object.Members[0].Name.BeforeExtra)
	memberIndent = before[strings.LastIndex(before, "\n")+1:]
	unit = strings.TrimPrefix(memberIndent, parentIndent)
	if unit == "" || strings.TrimSpace(memberIndent) != "" {
		return parentIndent + fallbackUnit, fallbackUnit
	}
	return memberIndent, unit
}

func indentedJSONValue(value any, indent, unit string) (hujson.Value, error) {
	encoded, err := json.MarshalIndent(value, indent, unit)
	if err != nil {
		return hujson.Value{}, err
	}
	return hujson.Parse(encoded)
}

func standardJSON(value hujson.Value) []byte {
	clone := value.Clone()
	clone.Standardize()
	return clone.Pack()
}

func writeOpencodeConfig(path string, content []byte) error {
	target, mode := writeTarget(path)
	if !fileExists(target) {
		mode = newOpencodeConfigFileMode
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(target), err)
	}
	return writeFileAtomically(target, content, mode)
}
