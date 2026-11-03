package cmd

import (
	"fmt"
	"os"

	"github.com/codastre/cli/internal/config"
	"github.com/spf13/cobra"
)

const hostedServerURL = "https://api.codastre.com"

// configDirError explains why ~/.config/codastre cannot be written and how to
// fix it. The usual cause is a ~/.config created by a `sudo` install and so
// owned by root: the CLI then cannot remember the server URL, register
// checkouts or keep setup logs, and every app-launched `codastre serve` falls
// back to the hosted server.
func configDirError(err error) error {
	return fmt.Errorf("cannot write %s: %w\n"+
		"  The folder (or ~/.config above it) is probably owned by another user, often root after a `sudo` install.\n"+
		"  Fix: sudo chown -R \"$(whoami)\" ~/.config, then re-run the command.\n"+
		"  Workaround for the server URL only: export CODASTRE_SERVER=<url> in your shell profile.",
		displayPath(config.Dir()), err)
}

// checkConfigDirWritable is the preflight form of configDirError: nil when the
// config root is writable.
func checkConfigDirWritable() error {
	if err := config.CheckWritable(); err != nil {
		return configDirError(err)
	}
	return nil
}

// serverSource is serverURLSource for a command whose --server flag may have
// overridden the default.
func serverSource(cmd *cobra.Command) string {
	if f := cmd.Flags().Lookup("server"); f != nil && f.Changed {
		return "from --server"
	}
	return serverURLSource()
}

// serverURLSource names where defaultServerURL's answer comes from, so an error
// about the wrong host says why that host was picked.
func serverURLSource() string {
	if os.Getenv("CODASTRE_SERVER") != "" {
		return "from $CODASTRE_SERVER"
	}
	if _, ok := config.ServerURL(); ok {
		return "from " + displayPath(config.Dir()) + "/config.json"
	}
	return "the default — no server configured in $CODASTRE_SERVER or " + displayPath(config.Dir()) + "/config.json"
}
