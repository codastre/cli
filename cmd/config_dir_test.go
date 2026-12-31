package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/config"
	"github.com/codastre/cli/internal/termui"
)

// lockedConfigHome points HOME at a dir whose ~/.config cannot be written —
// the root-owned ~/.config a `sudo` install leaves behind.
func lockedConfigHome(t *testing.T) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODASTRE_SERVER", "")
	locked := filepath.Join(home, ".config")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	return home
}

func TestRememberServerFailsLoudlyWhenTheConfigDirIsLocked(t *testing.T) {
	lockedConfigHome(t)
	out := &bytes.Buffer{}

	err := rememberServer(out, "https://codastre.example.com", "codastre.example.com")
	if err == nil {
		t.Fatal("a server URL that could not be saved must fail login")
	}
	for _, want := range []string{"https://codastre.example.com was not saved", "cannot write ~/.config/codastre",
		"permission denied", `sudo chown -R "$(whoami)" ~/.config`, "CODASTRE_SERVER"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("login error is missing %q:\n%v", want, err)
		}
	}
	if !strings.Contains(out.String(), "API key stored for codastre.example.com") {
		t.Errorf("the stored key should still be reported:\n%s", out)
	}
	if strings.Contains(out.String(), "saved as default") {
		t.Errorf("login claimed the server was saved:\n%s", out)
	}
}

func TestSetupConfigDirStopsBeforeSignIn(t *testing.T) {
	lockedConfigHome(t)
	err := setupConfigDir(&bytes.Buffer{}, termui.Style{})
	if err == nil || !strings.Contains(err.Error(), "sudo chown") {
		t.Fatalf("setupConfigDir = %v, want the chown fix", err)
	}
}

func TestServerURLSourceNamesWhereTheURLCameFrom(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODASTRE_SERVER", "")
	if got := serverURLSource(); !strings.Contains(got, "the default — no server configured") {
		t.Errorf("no env, no config → %q", got)
	}
	if err := config.SetServerURL("https://srv"); err != nil {
		t.Fatal(err)
	}
	if got := serverURLSource(); got != "from ~/.config/codastre/config.json" {
		t.Errorf("config → %q", got)
	}
	t.Setenv("CODASTRE_SERVER", "https://env")
	if got := serverURLSource(); got != "from $CODASTRE_SERVER" {
		t.Errorf("env → %q", got)
	}
}
