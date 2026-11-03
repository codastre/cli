package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const wrapperThatAsksOnce = `#!/bin/sh
if [ "$1" = "--version" ]; then touch "$WRAPPER_ANSWERED"; echo "2.1.0"; exit 0; fi
[ -f "$WRAPPER_ANSWERED" ] || { echo "Error: IO error: not a terminal"; exit 1; }
[ "$*" = "plugin marketplace list --json" ] && echo "[]"
exit 0
`

func TestPluginInstallThroughAWrapperThatAsksSlowerThanTheTimeout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("WRAPPER_ANSWERED", filepath.Join(dir, "answered"))
	claude := filepath.Join(dir, "claude")
	if err := os.WriteFile(claude, []byte(wrapperThatAsksOnce), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := integrationsDiscoveryServer(t)
	defer srv.Close()

	origLook, origNode, origInteractive, origTimeout, origManaged :=
		claudeLookPath, nodeLookPath, interactiveRunner, pluginInstallTimeout, managedSettingsPath
	t.Cleanup(func() {
		claudeLookPath, nodeLookPath, interactiveRunner, pluginInstallTimeout, managedSettingsPath =
			origLook, origNode, origInteractive, origTimeout, origManaged
	})
	claudeLookPath = func() (string, error) { return claude, nil }
	nodeLookPath = func() (string, error) { return "/usr/bin/node", nil }
	managedSettingsPath = func() string { return filepath.Join(dir, "managed-settings.json") }
	pluginInstallTimeout = 50 * time.Millisecond
	interactiveRunner = func(ctx context.Context, name string, args ...string) error {
		time.Sleep(4 * pluginInstallTimeout)
		return exec.CommandContext(ctx, name, args...).Run()
	}

	if got := runInstall(t, srv.URL); !strings.Contains(got, "Installed plugin") {
		t.Fatalf("a user answering slower than the timeout must still get the plugin:\n%s", got)
	}
}
