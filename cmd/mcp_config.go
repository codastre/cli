package cmd

import (
	"os"

	"github.com/codastre/cli/internal/mcpconfig"
)

func mcpConfigScanner() mcpconfig.Scanner {
	return mcpconfig.Scanner{BinaryName: binaryName, LookPath: setupLookPath, CurrentExecutable: currentExecutable}
}

func globalMCPConfigFiles() []mcpconfig.File {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dirs := mcpconfig.AgentDirs{Home: home}
	if dir, err := opencodeConfigDir(); err == nil {
		dirs.Opencode = dir
	}
	if dir, err := piAgentDir(); err == nil {
		dirs.Pi = dir
	}
	return mcpconfig.GlobalFiles(dirs)
}

func mcpEntryLocation(e mcpconfig.Entry) string {
	if e.OverridesIn != "" && e.OverridesIn != e.File.OverridesIn {
		return displayPath(e.File.Path) + " (project " + displayPath(e.OverridesIn) + ")"
	}
	return displayPath(e.File.Path)
}

func mcpEntryProblem(e mcpconfig.Entry) string {
	if e.CommandMissing {
		return "runs " + e.Command + ", which no longer exists"
	}
	return "overrides your global Codastre setup in " + displayPath(e.OverridesIn)
}
