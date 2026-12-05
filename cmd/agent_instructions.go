package cmd

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

//go:embed agent_instructions.md
var agentInstructions string

const (
	agentInstructionsVersion = 3
	instructionsBeginPrefix  = "<!-- codastre:begin"
	instructionsEnd          = "<!-- codastre:end -->"
	unversionedInstructions  = 1
)

var instructionsVersionPattern = regexp.MustCompile(`^<!-- codastre:begin v(\d+)`)

type instructionsResult struct {
	path            string
	previousVersion int
	alreadyCurrent  bool
}

func instructionsBeginLine() string {
	return fmt.Sprintf("%s v%d (managed by `codastre connect`; edits inside are overwritten) -->",
		instructionsBeginPrefix, agentInstructionsVersion)
}

func instructionsBlock() string {
	return instructionsBeginLine() + "\n" + strings.TrimSpace(agentInstructions) + "\n" + instructionsEnd + "\n"
}

func installedInstructionsVersion(content string) int {
	begin := strings.Index(content, instructionsBeginPrefix)
	if begin < 0 {
		return 0
	}
	line, _, _ := strings.Cut(content[begin:], "\n")
	if match := instructionsVersionPattern.FindStringSubmatch(line); match != nil {
		version, _ := strconv.Atoi(match[1])
		return version
	}
	return unversionedInstructions
}

func withInstructions(current string) string {
	block := instructionsBlock()
	begin := strings.Index(current, instructionsBeginPrefix)
	end := strings.Index(current, instructionsEnd)
	if begin >= 0 && end > begin {
		afterBlock := strings.TrimPrefix(current[end+len(instructionsEnd):], "\n")
		return current[:begin] + block + afterBlock
	}
	switch {
	case current == "":
		return block
	case strings.HasSuffix(current, "\n"):
		return current + "\n" + block
	default:
		return current + "\n\n" + block
	}
}

func writeInstructions(path string) (instructionsResult, error) {
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return instructionsResult{}, fmt.Errorf("read %s: %w", path, err)
	}
	result := instructionsResult{path: path, previousVersion: installedInstructionsVersion(string(current))}
	updated := withInstructions(string(current))
	if updated == string(current) {
		result.alreadyCurrent = true
		return result, nil
	}
	target, mode := writeTarget(path)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return result, fmt.Errorf("create %s: %w", filepath.Dir(target), err)
	}
	return result, writeFileAtomically(target, []byte(updated), mode)
}

const newInstructionsFileMode fs.FileMode = 0o644

func writeTarget(path string) (string, fs.FileMode) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path, newInstructionsFileMode
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return resolved, newInstructionsFileMode
	}
	return resolved, info.Mode().Perm()
}

func printInstructionsResult(out io.Writer, result instructionsResult) {
	switch {
	case result.alreadyCurrent:
		fmt.Fprintf(out, "Codastre instructions v%d already current in %s\n", agentInstructionsVersion, result.path)
	case result.previousVersion == 0:
		fmt.Fprintf(out, "Added Codastre instructions v%d to %s\n", agentInstructionsVersion, result.path)
	default:
		fmt.Fprintf(out, "Updated Codastre instructions v%d → v%d in %s\n",
			result.previousVersion, agentInstructionsVersion, result.path)
	}
}

func connectClaudeWithInstructions(cmd *cobra.Command, name, mcpURL, serverURL, apiKey string) error {
	folder, err := installFolder()
	if err != nil {
		return err
	}
	connect := func() error { return connectClaude(cmd, name, mcpURL, serverURL, apiKey, connectScope, connectStdio) }
	if folder != "" {
		connect = func() error {
			return withWorkingDir(folder, func() error {
				return connectClaude(cmd, name, mcpURL, serverURL, apiKey, "project", connectStdio)
			})
		}
	}
	if err := connect(); err != nil {
		return err
	}
	if connectNoInstructions {
		return nil
	}
	return writeClaudeInstructions(cmd.OutOrStdout())
}

func claudeInstructionsPath() (string, error) {
	if folder, err := installFolder(); err != nil || folder != "" {
		return filepath.Join(folder, claudeFolderInstructions), err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".claude", "CLAUDE.md"), nil
}

func writeClaudeInstructions(out io.Writer) error {
	path, err := claudeInstructionsPath()
	if err != nil {
		return err
	}
	result, err := writeInstructions(path)
	if err != nil {
		return err
	}
	printInstructionsResult(out, result)
	return nil
}
