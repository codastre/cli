package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tailscale/hujson"
)

func removeEveryFolderInstall(cmd *cobra.Command, target string) error {
	var problems []error
	for _, file := range globalAgentMCPFiles(target) {
		problems = append(problems, removeCodastreEntriesFrom(file))
	}
	switch target {
	case "claude":
		problems = append(problems, uninstallClaudePlugin(cmd, "user", ""))
		if path, err := globalClaudeInstructionsPath(); err == nil {
			problems = append(problems, removeInstructionsFrom(path))
		}
	case "opencode":
		if dir, err := opencodeConfigDir(); err == nil {
			problems = append(problems, removeInstructionsFrom(filepath.Join(dir, "AGENTS.md")), removeCodastreSkills(filepath.Join(dir, "skills")))
		}
	case "pi":
		if dir, err := piAgentDir(); err == nil {
			problems = append(problems, removeInstructionsFrom(piContextFilePath(dir)), removeCodastreSkills(filepath.Join(dir, "skills")))
		}
	}
	return errors.Join(problems...)
}

func removeFolderInstall(cmd *cobra.Command, target, folder string) error {
	var problems []error
	for _, file := range folderAgentMCPFiles(target, folder) {
		problems = append(problems, removeCodastreEntriesFrom(file))
	}
	switch target {
	case "claude":
		problems = append(problems, uninstallClaudePlugin(cmd, "local", folder),
			removeInstructionsFrom(filepath.Join(folder, claudeFolderInstructions)))
	case "opencode":
		instructions := filepath.Join(folder, opencodeFolderInstructions)
		for _, file := range folderAgentMCPFiles(target, folder) {
			problems = append(problems, removeOpencodeInstructionsFile(file.path, instructions))
		}
		problems = append(problems, removeInstructionsFrom(instructions),
			removeCodastreSkills(filepath.Join(folder, opencodeFolderConfigDir, "skills")))
	case "pi":
		problems = append(problems, removeInstructionsFrom(filepath.Join(folder, piFolderInstructions)),
			removeCodastreSkills(filepath.Join(folder, piFolderAgentDir, "skills")))
	}
	problems = append(problems, forgetFolderInstall(target, folder))
	return errors.Join(problems...)
}

func globalClaudeInstructionsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "CLAUDE.md"), nil
}

func removeCodastreEntriesFrom(file mcpConfigFile) error {
	for _, entry := range topLevelCodastreEntries(file) {
		if _, err := removeCodastreMCPEntry(entry); err != nil {
			return fmt.Errorf("%s: %w", displayPath(file.path), err)
		}
	}
	return nil
}

var uninstallClaudePlugin = func(cmd *cobra.Command, scope, folder string) error {
	var problems []error
	for _, plugin := range claudePluginInstalls() {
		if plugin.scope != scope || (folder != "" && plugin.projectPath != folder) {
			continue
		}
		bin, _, err := resolveClaudeBinary()
		if err != nil {
			return err
		}
		uninstall := func() error {
			output, err := runClaude(cmd, bin, []string{"plugin", "uninstall", plugin.key, "--scope", scope})
			if err != nil {
				return fmt.Errorf("claude plugin uninstall: %v: %s", err, strings.TrimSpace(string(output)))
			}
			return nil
		}
		if folder != "" {
			problems = append(problems, withWorkingDir(folder, uninstall))
		} else {
			problems = append(problems, uninstall())
		}
	}
	return errors.Join(problems...)
}

func withoutInstructions(current string) string {
	begin := strings.Index(current, instructionsBeginPrefix)
	end := strings.Index(current, instructionsEnd)
	if begin < 0 || end < begin {
		return current
	}
	after := strings.TrimLeft(current[end+len(instructionsEnd):], "\n")
	before := strings.TrimRight(current[:begin], "\n")
	switch {
	case before == "":
		return after
	case after == "":
		return before + "\n"
	}
	return before + "\n\n" + after
}

func removeInstructionsFrom(path string) error {
	current, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	updated := withoutInstructions(string(current))
	if updated == string(current) {
		return nil
	}
	if strings.TrimSpace(updated) == "" {
		return removeFileAndEmptyParent(path)
	}
	if _, err := backupConfigFile(path); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(updated), 0o644)
}

func removeFileAndEmptyParent(path string) error {
	if err := os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(path))
	return nil
}

func removeCodastreSkills(skillsDir string) error {
	var problems []error
	for _, skill := range findCodastreSkills(skillsDir) {
		problems = append(problems, os.RemoveAll(skill))
	}
	return errors.Join(problems...)
}

func removeOpencodeInstructionsFile(path, instructionsFile string) error {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := hujson.Parse(content)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	var config struct {
		Instructions []string `json:"instructions"`
	}
	if err := json.Unmarshal(standardJSON(root), &config); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	index := slices.Index(config.Instructions, instructionsFile)
	if index < 0 {
		return nil
	}
	patch, _ := json.Marshal([]map[string]string{{"op": "remove", "path": "/instructions/" + strconv.Itoa(index)}})
	if err := root.Patch(patch); err != nil {
		return fmt.Errorf("update %s: %w", path, err)
	}
	if _, err := backupConfigFile(path); err != nil {
		return err
	}
	return writeOpencodeConfig(path, root.Pack())
}
