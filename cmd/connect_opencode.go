package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/codastre/cli/internal/instructions"
	"github.com/codastre/cli/internal/mcpconfig"
	"github.com/spf13/cobra"
)

const (
	opencodeReloadTimeout       = 10 * time.Second
	opencodeVersionTimeout      = 5 * time.Second
	opencodeServersShapeMajor   = 2
	unknownOpencodeMajorVersion = 0
)

var opencodeVersionPattern = regexp.MustCompile(`v?(\d+)\.\d+`)

var opencodeSlimConfigNames = []string{"oh-my-opencode-slim.json", "oh-my-opencode-slim.jsonc"}

var opencodeLookPath = func() (string, error) { return exec.LookPath("opencode") }

// connectOpencode merges an MCP entry into opencode.json(c) in the opencode config dir:
// always a "local" (command) entry that launches `codastre serve`, under mcp.servers on opencode 2.
// It then adds the instructions block to AGENTS.md and the Codastre skills next to it.
func connectOpencode(cmd *cobra.Command, name, serverURL string) error {
	out := cmd.OutOrStdout()
	location, err := opencodeInstallLocation()
	if err != nil {
		return err
	}
	configDir := location.configDir
	path := mcpconfig.OpencodeConfigFile(configDir)
	isOpencode2 := opencodeMajorVersion(cmd) >= opencodeServersShapeMajor
	update, err := mcpconfig.WriteOpencodeMCPEntry(path, name, opencodeEntry(serverURL), isOpencode2)
	if err != nil {
		return err
	}
	verb := "Wrote"
	if update.Existed {
		verb = "Updated"
	}
	fmt.Fprintf(out, "%s MCP server %q → %s\n", verb, name, path)
	if update.Previous["type"] == "remote" {
		fmt.Fprintln(out, "Replaced the remote entry and its plain-text API key with the local `codastre serve` proxy.")
	}

	if !connectNoInstructions {
		result, err := instructions.Write(location.instructionsFile)
		if err != nil {
			return err
		}
		printInstructionsResult(out, result)
		if location.folder != "" {
			if err := mcpconfig.AddOpencodeInstructionsFile(path, location.instructionsFile); err != nil {
				return err
			}
		}
	}

	if connectNoPlugin {
		fmt.Fprintln(out, "Skipped the Codastre skills (--no-plugin).")
	} else {
		installCodastreSkills(cmd, filepath.Join(configDir, "skills"), serverURL)
	}
	reloaded := isOpencode2 && reloadOpencode(cmd)
	printOpencodeSlimHint(out, configDir, name)
	printOpencodeNextSteps(out, reloaded)
	return nil
}

type opencodeInstall struct {
	configDir        string
	instructionsFile string
	folder           string
}

func opencodeInstallLocation() (opencodeInstall, error) {
	folder, err := installFolder()
	if err != nil {
		return opencodeInstall{}, err
	}
	if folder != "" {
		return opencodeInstall{
			configDir:        filepath.Join(folder, opencodeFolderConfigDir),
			instructionsFile: filepath.Join(folder, opencodeFolderInstructions),
			folder:           folder,
		}, nil
	}
	configDir, err := opencodeConfigDir()
	return opencodeInstall{configDir: configDir, instructionsFile: filepath.Join(configDir, "AGENTS.md")}, err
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

func opencodeMajorVersion(cmd *cobra.Command) int {
	bin, err := opencodeLookPath()
	if err != nil {
		return unknownOpencodeMajorVersion
	}
	ctx, cancel := context.WithTimeout(cmdContext(cmd), opencodeVersionTimeout)
	defer cancel()
	output, err := commandRunner(ctx, bin, "--version")
	match := opencodeVersionPattern.FindStringSubmatch(string(output))
	if err != nil || match == nil {
		return unknownOpencodeMajorVersion
	}
	major, _ := strconv.Atoi(match[1])
	return major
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
