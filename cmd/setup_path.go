package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const loginShellLookupTimeout = 10 * time.Second

// Apps like Claude Code desktop, VS Code and Conductor build PATH from a login shell, not from ours.
var loginShellCodastre = func(ctx context.Context, shell string) string {
	lookup := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "command -v "+binaryName)
	lookup.Env = appLaunchEnv()
	// An interactive profile can leave a background child holding stdout open
	// after the shell exits; stop waiting for it once the shell is gone.
	lookup.WaitDelay = time.Second
	output, _ := lookup.Output()
	return lastAbsolutePath(string(output))
}

// Apps start from launchd's near-empty environment, so our PATH must not leak into the check.
func appLaunchEnv() []string {
	env := []string{"DISABLE_AUTO_UPDATE=true"}
	for _, name := range []string{"HOME", "USER", "LOGNAME", "SHELL", "TERM", "LANG", "TMPDIR"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func lastAbsolutePath(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, "/") {
			return line
		}
	}
	return ""
}

func setupPathForApps(p *prompter) {
	current, err := currentExecutable()
	shell := os.Getenv("SHELL")
	if err != nil || shell == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), loginShellLookupTimeout)
	defer cancel()
	found := loginShellCodastre(ctx, shell)
	resolved, _ := filepath.EvalSymlinks(found)

	switch {
	case found == "":
		fmt.Fprintln(p.out, p.style.warn("your apps won't find codastre: "+filepath.Dir(current)+" isn't on your shell's PATH"))
		fmt.Fprintln(p.out, p.style.dim(fmt.Sprintf("add this to your shell profile, then restart your apps: export PATH=\"%s:$PATH\"", filepath.Dir(current))))
	case resolved != current:
		fmt.Fprintln(p.out, p.style.warn("your apps will run "+found+", not this codastre ("+current+")"))
	default:
		fmt.Fprintln(p.out, p.style.ok("codastre is on PATH for your apps"))
	}
}
