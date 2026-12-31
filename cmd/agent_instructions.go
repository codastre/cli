package cmd

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/codastre/cli/internal/instructions"
	"github.com/spf13/cobra"
)

func printInstructionsResult(out io.Writer, result instructions.Result) {
	switch {
	case result.AlreadyCurrent:
		fmt.Fprintf(out, "Codastre instructions v%d already current in %s\n", instructions.Version, result.Path)
	case result.PreviousVersion == 0:
		fmt.Fprintf(out, "Added Codastre instructions v%d to %s\n", instructions.Version, result.Path)
	default:
		fmt.Fprintf(out, "Updated Codastre instructions v%d → v%d in %s\n",
			result.PreviousVersion, instructions.Version, result.Path)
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
	result, err := instructions.Write(path)
	if err != nil {
		return err
	}
	printInstructionsResult(out, result)
	return nil
}
