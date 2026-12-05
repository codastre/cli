package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// pluginInstallTimeout bounds each `claude plugin …` call. Adding a marketplace
// clones a git repository, so this is generous — but a connect must not hang on it.
var pluginInstallTimeout = 2 * time.Minute

// commandRunner runs an external command and returns its combined output. A var
// so tests can stand in for the `claude` binary.
var commandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

var interactiveRunner = func(ctx context.Context, name string, args ...string) error {
	terminal, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer terminal.Close()
	fmt.Fprintln(terminal, terminalQuestionIntro(name))
	command := exec.CommandContext(ctx, name, args...)
	command.Stdin, command.Stdout, command.Stderr = terminal, terminal, terminal
	err = terminalHandoff(command.Run)
	if err == nil {
		fmt.Fprintln(terminal, "All good, continuing the Codastre setup…")
	} else {
		fmt.Fprintln(terminal, "Continuing the Codastre setup…")
	}
	return err
}

func terminalQuestionIntro(bin string) string {
	if wrapper := claudeWrapperName(bin); wrapper != "" {
		return "Your `claude` runs through " + wrapper + ", which has a question for you. Answer it and Codastre will continue:"
	}
	return "`claude` needs your terminal to ask something. Answer it and Codastre will continue:"
}

// terminalHandoff lets setup pause its spinner while a command owns the terminal.
var terminalHandoff = func(run func() error) error { return run() }

// claudeLookPath locates the `claude` binary. A var for the same reason.
var claudeLookPath = func() (string, error) { return exec.LookPath("claude") }

// nodeLookPath locates `node`, which runs the plugin's hooks.
var nodeLookPath = func() (string, error) { return exec.LookPath("node") }

// brewLookPath locates Homebrew, which decides the suggested node install.
var brewLookPath = func() (string, error) { return exec.LookPath("brew") }

// nodeInstallCommands returns copy-pasteable commands that install node.
func nodeInstallCommands(goos, goarch string, hasBrew bool) []string {
	switch {
	case goos == "darwin" && hasBrew && goarch == "arm64":
		// Claude Code Desktop reads PATH from ~/.zshrc, where brew isn't by default.
		return []string{
			"brew install node",
			`grep -q "brew shellenv" ~/.zshrc || echo 'eval "$(/opt/homebrew/bin/brew shellenv)"' >> ~/.zshrc`,
		}
	case goos == "darwin" && hasBrew:
		return []string{"brew install node"}
	case goos == "darwin":
		return []string{"open https://nodejs.org/en/download"}
	case goos == "windows":
		return []string{"winget install OpenJS.NodeJS.LTS"}
	default:
		return []string{"sudo apt-get install -y nodejs || sudo dnf install -y nodejs"}
	}
}

// printNodeMissing warns that the plugin's hooks can't run and prints the fix.
func printNodeMissing(w io.Writer) {
	_, brewErr := brewLookPath()
	fmt.Fprintln(w, "warning: `node` not found on PATH — the Codastre plugin's hooks need Node.js "+
		"(the MCP tools still work). Fix it with:")
	fmt.Fprintln(w)
	for _, c := range nodeInstallCommands(runtime.GOOS, runtime.GOARCH, brewErr == nil) {
		fmt.Fprintf(w, "  %s\n", c)
	}
	fmt.Fprintln(w, "\nThen check with `node --version` in a new terminal and restart Claude Code.")
}

// pluginInstallArgs returns the two `claude plugin` invocations that install the
// Codastre integration at user scope (every project on this machine).
func claudePluginScope() string {
	if connectDir != "" {
		return "local"
	}
	return "user"
}

func pluginInstallArgs(src integrationsSource) [][]string {
	return [][]string{
		{"plugin", "marketplace", "add", src.Source},
		{"plugin", "install", "codastre@" + src.MarketplaceName, "--scope", claudePluginScope()},
	}
}

// installClaudePlugin installs the Codastre integration for Claude Code through
// its plugin marketplace and reports whether it did. Without `claude` on PATH it
// uses the one Claude Code Desktop bundles (claude_desktop.go). Best-effort: any
// failure (no `claude` at all, offline, marketplace error) degrades to printing
// the manual commands rather than failing the connect, which then writes its own entry.
func installClaudePlugin(cmd *cobra.Command, serverURL string) bool {
	out := cmd.OutOrStdout()
	discovery := discoverWithRetry(cmd, serverURL)
	if discovery == nil {
		fmt.Fprintf(out, "\nwarning: could not reach %s/v1/system/discovery — falling back to the public "+
			"Codastre marketplace (%s).\n", serverURL, hostedIntegrations.Label)
	}
	src := resolveIntegrationsSource(discovery)

	bin, desktop, err := resolveClaudeBinary()
	if err != nil {
		if claudeDesktopInstalled() {
			fmt.Fprintf(out, "\nThe Claude app hasn't downloaded Claude Code yet — open its Code tab once, then re-run this.")
		}
		fmt.Fprintf(out, "\n`claude` not found on PATH — skipped installing the Codastre plugin.\n")
		printIntegrationCommands(cmd, src, marketplaceDeclaredInSettings(src.MarketplaceName))
		return false
	}

	if desktop {
		fmt.Fprintf(out, "\nNo `claude` on PATH — using the one Claude Code Desktop bundles (%s).", displayPath(bin))
	}
	fmt.Fprintf(out, "\nInstalling the Codastre plugin for Claude Code (from %s)…\n", src.Label)
	// The marketplace may already be on this machine — a company marketplace is
	// usually shared by several plugins. Refresh it rather than re-adding, so the
	// install sees the current catalog. Either way this step is non-fatal: a stale
	// or unreachable marketplace can still serve the install, which decides.
	marketplace := []string{"plugin", "marketplace", "add", src.Source}
	marketplaceKnown := marketplaceAdded(cmd, bin, src.MarketplaceName)
	if marketplaceKnown {
		marketplace = []string{"plugin", "marketplace", "update", src.MarketplaceName}
	}
	_, _ = runClaude(cmd, bin, marketplace)

	install := pluginInstallArgs(src)[1]
	if output, err := runClaude(cmd, bin, install); err != nil {
		fmt.Fprintf(out, "warning: `claude %s` failed: %v\n", strings.Join(install, " "), err)
		if msg := strings.TrimSpace(string(output)); msg != "" {
			fmt.Fprintf(out, "  %s\n", strings.ReplaceAll(msg, "\n", "\n  "))
		}
		printIntegrationCommands(cmd, src, marketplaceKnown)
		if desktop {
			fmt.Fprintf(out, "\n(with Claude Code Desktop, `claude` is %q)\n", bin)
		}
		return false
	}
	fmt.Fprintf(out, "Installed plugin codastre@%s (%s scope). Restart Claude Code to load it.\n"+
		"Skip this next time with --no-plugin.\n", src.MarketplaceName, claudePluginScope())
	if _, err := nodeLookPath(); err != nil {
		printNodeMissing(out)
	}
	return true
}

// runClaude runs one `claude` invocation under pluginInstallTimeout.
func runClaude(cmd *cobra.Command, bin string, args []string) ([]byte, error) {
	output, err := runClaudeWithTimeout(cmd, bin, args)
	if err != nil && strings.Contains(string(output), "not a terminal") {
		answerWrapperQuestionInTerminal(cmdContext(cmd), bin)
		return runClaudeWithTimeout(cmd, bin, args)
	}
	return output, err
}

func runClaudeWithTimeout(cmd *cobra.Command, bin string, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(cmdContext(cmd), pluginInstallTimeout)
	defer cancel()
	return commandRunner(ctx, bin, args...)
}

// Real plugin commands crash when given a tty (Bun kqueue), so only `--version` runs there.
func answerWrapperQuestionInTerminal(ctx context.Context, bin string) {
	_ = interactiveRunner(ctx, bin, "--version")
}

// marketplaceAdded reports whether Claude Code already has a marketplace named
// name. Matched by name, not source: the name is what `install codastre@<name>`
// resolves, and one marketplace can be spelled as several sources (owner/repo,
// https, ssh). False when the list can't be read — `add` is then the fallback.
func marketplaceAdded(cmd *cobra.Command, bin, name string) bool {
	if marketplaceDeclaredInSettings(name) {
		return true
	}
	output, err := runClaude(cmd, bin, []string{"plugin", "marketplace", "list", "--json"})
	if err != nil {
		return false
	}
	var marketplaces []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(output, &marketplaces) != nil {
		return false
	}
	for _, m := range marketplaces {
		if m.Name == name {
			return true
		}
	}
	return false
}

// pluginEntrySuffices reports whether the plugin's MCP entry — a bare `codastre
// serve`, which resolves its server from $CODASTRE_SERVER or the config `login`
// wrote — is equivalent to the entry connect was asked for. A different --server
// or baked snippet flags are things only connect's own entry can carry.
func pluginEntrySuffices(serverURL string) bool {
	return serverURL == strings.TrimRight(defaultServerURL(), "/") &&
		connectMaxSnippetLines == 0 && !connectNoSnippets
}

// useClaudePluginEntry leaves the MCP server to the plugin: it removes any entry
// a previous connect wrote under name (in scope, plus the local file for user
// scope, mirroring connectClaude) so Claude Code doesn't list Codastre twice.
func useClaudePluginEntry(cmd *cobra.Command, name, scope, path string) error {
	out := cmd.OutOrStdout()
	paths := []string{path}
	if scope == "user" {
		if localPath, err := claudePathForScope("local"); err == nil {
			paths = append(paths, localPath)
		}
	}
	for _, p := range paths {
		removed, err := removeJSONEntry(p, "mcpServers", name)
		if err != nil {
			return err
		}
		if removed {
			fmt.Fprintf(out, "Removed MCP server %q from %s — the plugin provides it now.\n", name, p)
		}
	}
	fmt.Fprintln(out, "The plugin registers its own `codastre serve` MCP server; no separate entry written.")
	return nil
}

// printIntegrationCommands prints the manual install commands for src.
func printIntegrationCommands(cmd *cobra.Command, src integrationsSource, marketplaceKnown bool) {
	out := cmd.OutOrStdout()
	commands := pluginInstallArgs(src)
	if marketplaceKnown {
		commands = commands[1:]
		fmt.Fprintf(out, "Install it yourself with:\n\n")
	} else {
		fmt.Fprintf(out, "Install it yourself with (skip the first if the marketplace is already added):\n\n")
	}
	for _, args := range commands {
		fmt.Fprintf(out, "  claude %s\n", strings.Join(args, " "))
	}
}

// cmdContext returns the command's context, or Background when there is none:
// cobra only populates it during Execute, so a command constructed directly
// (tests, or any non-Execute caller) carries nil, and context.WithTimeout panics on that.
func cmdContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// discoverWithTimeout fetches server discovery with a short deadline; nil on failure.
func discoverWithTimeout(cmd *cobra.Command, serverURL string) *serverDiscovery {
	ctx, cancel := context.WithTimeout(cmdContext(cmd), 3*time.Second)
	defer cancel()
	return discover(ctx, serverURL)
}

const discoveryAttempts = 2

func discoverWithRetry(cmd *cobra.Command, serverURL string) *serverDiscovery {
	for attempt := 0; attempt < discoveryAttempts; attempt++ {
		if discovery := discoverWithTimeout(cmd, serverURL); discovery != nil {
			return discovery
		}
	}
	return nil
}

func marketplaceDeclaredInSettings(name string) bool {
	paths := []string{managedSettingsPath()}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".claude", "settings.json"))
	}
	for _, path := range paths {
		if settingsDeclareMarketplace(path, name) {
			return true
		}
	}
	return false
}

func settingsDeclareMarketplace(path, name string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	settings, err := readJSONFile(path)
	if err != nil {
		return false
	}
	declared, _ := settings["extraKnownMarketplaces"].(map[string]any)
	_, ok := declared[name]
	return ok
}

var managedSettingsPath = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/ClaudeCode/managed-settings.json"
	case "windows":
		return `C:\Program Files\ClaudeCode\managed-settings.json`
	default:
		return "/etc/claude-code/managed-settings.json"
	}
}
