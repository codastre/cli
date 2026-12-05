package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

func writeOpencodeMCPEntry(path, name string, entry map[string]any, preferServersShape bool) (opencodeMCPUpdate, error) {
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
	update, err := upsertOpencodeMCPEntry(&root, name, entry, preferServersShape)
	if err != nil {
		return update, fmt.Errorf("update %s: %w", path, err)
	}
	return update, writeOpencodeConfig(path, root.Pack())
}

func upsertOpencodeMCPEntry(root *hujson.Value, name string, entry map[string]any, preferServersShape bool) (opencodeMCPUpdate, error) {
	rootObject, ok := root.Value.(*hujson.Object)
	if !ok {
		return opencodeMCPUpdate{}, errors.New("the config is not a JSON object")
	}
	memberIndent, unit := objectIndent(rootObject, "", defaultJSONIndentUnit)
	if preferServersShape || hasServersShape(root) {
		return upsertServersShapeEntry(root, rootObject, name, entry, memberIndent, unit)
	}
	if legacy := root.Find("/mcp/" + name); legacy != nil {
		return replaceJSONValue(legacy, entry, memberIndent+unit, unit)
	}
	mcpObject, err := mcpObjectOf(root)
	switch {
	case err != nil:
		return opencodeMCPUpdate{}, err
	case mcpObject == nil:
		return opencodeMCPUpdate{}, appendJSONMember(rootObject, "", unit, "mcp", map[string]any{name: entry})
	default:
		return opencodeMCPUpdate{}, appendJSONMember(mcpObject, memberIndent, unit, name, entry)
	}
}

func upsertServersShapeEntry(root *hujson.Value, rootObject *hujson.Object, name string, entry map[string]any,
	memberIndent, unit string) (opencodeMCPUpdate, error) {
	serversEntry := serversShapeEntry(entry)
	mcpObject, err := mcpObjectOf(root)
	if err != nil {
		return opencodeMCPUpdate{}, err
	}
	update := opencodeMCPUpdate{}
	if mcpObject != nil {
		if previous, removed := removeJSONMember(mcpObject, name); removed {
			update = opencodeMCPUpdate{previous: previous, existed: true}
		}
	}
	if existing := root.Find("/mcp/servers/" + name); existing != nil {
		return replaceJSONValue(existing, serversEntry, memberIndent+unit+unit, unit)
	}
	switch servers := root.Find("/mcp/servers"); {
	case mcpObject == nil:
		return update, appendJSONMember(rootObject, "", unit, "mcp", map[string]any{"servers": map[string]any{name: serversEntry}})
	case servers == nil:
		return update, appendJSONMember(mcpObject, memberIndent, unit, "servers", map[string]any{name: serversEntry})
	default:
		serversObject, ok := servers.Value.(*hujson.Object)
		if !ok {
			return update, errors.New(`"mcp.servers" is not a JSON object`)
		}
		return update, appendJSONMember(serversObject, memberIndent+unit, unit, name, serversEntry)
	}
}

func mcpObjectOf(root *hujson.Value) (*hujson.Object, error) {
	mcp := root.Find("/mcp")
	if mcp == nil {
		return nil, nil
	}
	mcpObject, ok := mcp.Value.(*hujson.Object)
	if !ok {
		return nil, errors.New(`"mcp" is not a JSON object`)
	}
	return mcpObject, nil
}

func hasServersShape(root *hujson.Value) bool {
	servers := root.Find("/mcp/servers")
	return servers != nil && !isLegacyMCPEntry(servers)
}

func removeJSONMember(object *hujson.Object, key string) (previous map[string]any, removed bool) {
	for i, member := range object.Members {
		var memberName string
		if json.Unmarshal(standardJSON(member.Name), &memberName) != nil || memberName != key {
			continue
		}
		_ = json.Unmarshal(standardJSON(member.Value), &previous)
		isLast := i == len(object.Members)-1
		object.Members = append(object.Members[:i], object.Members[i+1:]...)
		if isLast && i > 0 {
			object.Members[i-1].Value.AfterExtra = member.Value.AfterExtra
		}
		return previous, true
	}
	return nil, false
}

func isLegacyMCPEntry(servers *hujson.Value) bool {
	var probe struct{ Type string }
	return json.Unmarshal(standardJSON(*servers), &probe) == nil && probe.Type != ""
}

func serversShapeEntry(entry map[string]any) map[string]any {
	serversEntry := map[string]any{}
	for key, value := range entry {
		serversEntry[key] = value
	}
	delete(serversEntry, "enabled")
	serversEntry["disabled"] = false
	return serversEntry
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

func addOpencodeInstructionsFile(path, instructionsFile string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	root, err := hujson.Parse(content)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	var config struct {
		Instructions *[]string `json:"instructions"`
	}
	if err := json.Unmarshal(standardJSON(root), &config); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	operation := map[string]any{"op": "add", "path": "/instructions", "value": []string{instructionsFile}}
	if config.Instructions != nil {
		if slices.Contains(*config.Instructions, instructionsFile) {
			return nil
		}
		operation = map[string]any{"op": "add", "path": "/instructions/-", "value": instructionsFile}
	}
	patch, err := json.Marshal([]map[string]any{operation})
	if err != nil {
		return err
	}
	if err := root.Patch(patch); err != nil {
		return fmt.Errorf("update %s: %w", path, err)
	}
	root.Format()
	return writeOpencodeConfig(path, root.Pack())
}
