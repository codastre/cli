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

	"github.com/codastre/cli/internal/instructions"
	"github.com/codastre/cli/internal/mcpconfig"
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
			problems = append(problems, instructions.Remove(path))
		}
	case "opencode":
		if dir, err := opencodeConfigDir(); err == nil {
			problems = append(problems, instructions.Remove(filepath.Join(dir, "AGENTS.md")), removeCodastreSkills(filepath.Join(dir, "skills")))
		}
	case "pi":
		if dir, err := piAgentDir(); err == nil {
			problems = append(problems, instructions.Remove(piContextFilePath(dir)), removeCodastreSkills(filepath.Join(dir, "skills")))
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
			instructions.Remove(filepath.Join(folder, claudeFolderInstructions)))
	case "opencode":
		instructionsFile := filepath.Join(folder, opencodeFolderInstructions)
		for _, file := range folderAgentMCPFiles(target, folder) {
			problems = append(problems, removeOpencodeInstructionsFile(file.Path, instructionsFile))
		}
		problems = append(problems, instructions.Remove(instructionsFile),
			removeCodastreSkills(filepath.Join(folder, opencodeFolderConfigDir, "skills")))
	case "pi":
		problems = append(problems, instructions.Remove(filepath.Join(folder, piFolderInstructions)),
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

func removeCodastreEntriesFrom(file mcpconfig.File) error {
	for _, entry := range mcpConfigScanner().TopLevelEntries(file) {
		if _, err := mcpconfig.RemoveEntry(entry); err != nil {
			return fmt.Errorf("%s: %w", displayPath(file.Path), err)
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
	if err := json.Unmarshal(mcpconfig.StandardJSON(root), &config); err != nil {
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
	if _, err := mcpconfig.BackupFile(path); err != nil {
		return err
	}
	return mcpconfig.WriteOpencodeConfig(path, root.Pack())
}
