package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

const opencodeReloadTimeout = 10 * time.Second

var opencodeSlimConfigNames = []string{"oh-my-opencode-slim.json", "oh-my-opencode-slim.jsonc"}

var opencodeLookPath = func() (string, error) { return exec.LookPath("opencode") }

// connectOpencode merges an MCP entry into opencode.json(c) in the opencode config dir:
// always a "local" (command) entry that launches `codastre serve`.
// It then adds the instructions block to AGENTS.md and the Codastre skills next to it.
func connectOpencode(cmd *cobra.Command, name, serverURL string) error {
	out := cmd.OutOrStdout()
	configDir, err := opencodeConfigDir()
	if err != nil {
		return err
	}
	path := opencodeConfigFile(configDir)
	update, err := writeOpencodeMCPEntry(path, name, opencodeEntry(serverURL))
	if err != nil {
		return err
	}
	verb := "Wrote"
	if update.existed {
		verb = "Updated"
	}
	fmt.Fprintf(out, "%s MCP server %q → %s\n", verb, name, path)
	if update.previous["type"] == "remote" {
		fmt.Fprintln(out, "Replaced the remote entry and its plain-text API key with the local `codastre serve` proxy.")
	}

	if !connectNoInstructions {
		result, err := writeInstructions(filepath.Join(configDir, "AGENTS.md"))
		if err != nil {
			return err
		}
		printInstructionsResult(out, result)
	}

	if connectNoPlugin {
		fmt.Fprintln(out, "Skipped the Codastre skills (--no-plugin).")
	} else {
		installCodastreSkills(cmd, filepath.Join(configDir, "skills"), serverURL)
	}
	reloaded := reloadOpencode(cmd)
	printOpencodeSlimHint(out, configDir, name)
	printOpencodeNextSteps(out, reloaded)
	return nil
}

func opencodeConfigDir() (string, error) {
	if dir := os.Getenv("OPENCODE_CONFIG_DIR"); dir != "" {
		return expandHome(dir), nil
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "opencode"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".config", "opencode"), nil
}

func reloadOpencode(cmd *cobra.Command) bool {
	bin, err := opencodeLookPath()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(cmdContext(cmd), opencodeReloadTimeout)
	defer cancel()
	if _, err := commandRunner(ctx, bin, "reload"); err != nil {
		return false
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Reloaded opencode's background service (`opencode reload`).")
	return true
}

func printOpencodeSlimHint(out io.Writer, configDir, name string) {
	for _, slimConfig := range opencodeSlimConfigNames {
		if !fileExists(filepath.Join(configDir, slimConfig)) {
			continue
		}
		fmt.Fprintf(out, "\noh-my-opencode-slim: sub-agents only see the MCP servers in their `mcps` list.\n"+
			"  Add %q to the explorer's `mcps` in %s so it searches with Codastre.\n", name, slimConfig)
		return
	}
}

func printOpencodeNextSteps(out io.Writer, reloaded bool) {
	if reloaded {
		fmt.Fprintln(out, "\nStart a new opencode session, then check with `opencode mcp list`.")
	} else {
		fmt.Fprintln(out, "\nRun `opencode reload` (opencode 2.x) or restart opencode, then check with `opencode mcp list`.")
	}
	fmt.Fprintln(out, "Update: re-run this command; it refreshes the MCP entry, the instructions and the skills.")
	fmt.Fprintln(out, "Undo: remove mcp.codastre from opencode.json, the codastre:begin/end block and the codastre-* skills.")
}
