package cmd

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

type planItem struct {
	what string
	why  string
}

type setupAgent struct {
	target string
	label  string
	binary string
	plan   []planItem
	reload string
	// detect overrides the PATH lookup of binary for agents that aren't a CLI.
	detect func() bool
}

var instructionsPlanWhy = "every session searches with Codastre before grep"

var setupAgents = []setupAgent{
	{"claude", "Claude Code", "claude", []planItem{
		{"The Codastre plugin", "skills and hooks that steer the agent to Codastre"},
		{"Its MCP server (codastre serve)", "gives the agent the Codastre search tools"},
		{"Instructions in ~/.claude/CLAUDE.md", instructionsPlanWhy},
	}, "Restart Claude Code (or /reload-plugins) to load Codastre.", nil},
	{"claude", "Claude Code Desktop", "", []planItem{
		{"The Codastre plugin, through the Claude app's own Claude Code", "skills and hooks that steer the agent to Codastre"},
		{"Its MCP server (codastre serve)", "gives the agent the Codastre search tools"},
		{"Instructions in ~/.claude/CLAUDE.md", instructionsPlanWhy},
	}, "Quit the Claude app (Cmd+Q) and reopen it to load Codastre.", claudeDesktopInstalled},
	{"codex", "Codex", "codex", []planItem{
		{"The MCP server in ~/.codex/config.toml", "gives Codex the Codastre search tools"},
	}, "Start a new Codex session to load Codastre.", nil},
	{"opencode", "opencode", "opencode", []planItem{
		{"The MCP server (codastre serve) in ~/.config/opencode/opencode.json",
			"gives opencode the Codastre search tools; the API key stays in your keychain"},
		{"Codastre skills in ~/.config/opencode/skills", "search tips opencode loads when it needs them"},
		{"Instructions in ~/.config/opencode/AGENTS.md", instructionsPlanWhy},
	}, "Start a new opencode session to load Codastre.", nil},
	{"pi", "pi", "pi", []planItem{
		{"The MCP server in ~/.pi/agent/mcp.json", "gives pi the Codastre search tools"},
		{"Codastre skills in ~/.pi/agent/skills", "search tips pi loads when it needs them"},
		{"Instructions in pi's AGENTS.md", instructionsPlanWhy},
	}, "Restart pi (or /reload in a session) to load Codastre.", nil},
}

func setupConnect(cmd *cobra.Command, p *prompter, serverURL string) error {
	options, preselected := agentOptions()
	chosen := p.choose("Which coding agent do you use?", options, preselected)
	if chosen == noChoice {
		fmt.Fprintln(p.out, p.style.warn("skipped — run `codastre connect <agent>` later"))
		return nil
	}
	agent := setupAgents[chosen]
	printPlan(p, agent.label, agent.plan)
	folder, install := chooseInstallScope(p, agent)
	if !install {
		fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("skipped — run `codastre connect %s` later", agent.target)))
		return nil
	}
	switchInstall := chooseInstallSwitch(p, agent, folder)
	reload := agent.reload
	if folder != "" {
		reload = fmt.Sprintf("Start a new %s session in %s to load Codastre.", agent.label, displayPath(folder))
	}
	connectServerURL = serverURL
	connectStdio = true
	connectDir = folder
	err := p.withProgress("Installing for "+agent.label+"…", func(out io.Writer, track stepTracker) error {
		original := cmd.OutOrStdout()
		cmd.SetOut(&hintFilter{w: out})
		defer cmd.SetOut(original)
		defer trackSlowCalls(track)()
		if err := runConnect(cmd, []string{agent.target}); err != nil {
			return err
		}
		p.reloadHint = reload
		return nil
	})
	if err != nil {
		return err
	}
	switchInstall.apply(cmd, p, agent)
	installed := "Codastre is installed for " + agent.label
	if folder != "" {
		installed += ", in " + displayPath(folder) + " only"
	}
	fmt.Fprintln(p.out, p.style.ok(installed))
	return nil
}

func trackSlowCalls(track stepTracker) (restore func()) {
	originalRunner, originalClone := commandRunner, gitCloneShallow
	commandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		finish := track(describeCommand(name, args) + throughWrapperSuffix(name))
		output, err := originalRunner(ctx, name, args...)
		finish(err, string(output))
		return output, err
	}
	gitCloneShallow = func(ctx context.Context, repoURL, dir string) error {
		finish := track("Downloading the Codastre skills")
		err := originalClone(ctx, repoURL, dir)
		finish(err, "")
		return err
	}
	return func() { commandRunner, gitCloneShallow = originalRunner, originalClone }
}

func describeCommand(name string, args []string) string {
	joined := strings.Join(args, " ")
	switch {
	case strings.HasPrefix(joined, "plugin marketplace list"):
		return "Checking your plugin marketplaces"
	case strings.HasPrefix(joined, "plugin marketplace update"):
		return "Refreshing the plugin marketplace"
	case strings.HasPrefix(joined, "plugin marketplace add"):
		return "Adding the plugin marketplace"
	case strings.HasPrefix(joined, "plugin install"):
		return "Installing the Codastre plugin"
	case joined == "--version":
		return "Checking the " + filepath.Base(name) + " version"
	}
	return "Running " + filepath.Base(name) + " " + joined
}

func printPlan(p *prompter, label string, plan []planItem) {
	fmt.Fprintf(p.out, "We're going to install, for %s:\n", label)
	for i, item := range plan {
		fmt.Fprintf(p.out, "  %d. %s %s\n", i+1, item.what, p.style.dim("— "+item.why))
	}
}

func agentOptions() (options []option, preselected int) {
	preselected = noChoice
	for i, agent := range setupAgents {
		hint := ""
		if agentDetected(agent) {
			hint = "installed" + installedHint(agent.target)
			if preselected == noChoice {
				preselected = i
			}
		}
		options = append(options, option{label: agent.label, hint: hint})
	}
	if preselected == noChoice {
		preselected = 0
	}
	return options, preselected
}

func agentDetected(agent setupAgent) bool {
	if agent.detect != nil {
		return agent.detect()
	}
	_, err := setupLookPath(agent.binary)
	return err == nil
}
