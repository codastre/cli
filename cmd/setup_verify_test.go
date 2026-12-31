package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/termui"
)

const doctorReport = `[ok  ] server reachable  HTTP 200
[ok  ] auth
[ok  ] github app
[ok  ] languages  enabled: go, java
[ok  ] keychain
[err ] repo  not in a git repository
[ok  ] checkouts  74 registered checkouts
[ok  ] git  git version 2.51.0
[warn] node  not on PATH — the plugin's hooks need it
[ok  ] usage tracking  local log off
[ok  ] index lag  not in a git repository
[ok  ] mcp serve  ~/.local/bin/codastre serve answered (6 tools)
`

func TestVerifyKeepsWhatMattersAndIgnoresRunningOutsideARepo(t *testing.T) {
	var lines []string
	failed := 0
	for _, finding := range parseDoctor(doctorReport) {
		line, isFailure := verifyLine(termui.Style{}, finding)
		if line != "" {
			lines = append(lines, line)
		}
		if isFailure {
			failed++
		}
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{"✓ Server reachable", "✓ Signed in", "✓ Local repositories  74 registered checkouts", "! Node.js", "✓ Agent MCP server (codastre serve) starts"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, hidden := range []string{"repo", "index lag", "languages", "usage tracking", "github app"} {
		if strings.Contains(got, hidden+" ") || strings.HasSuffix(got, hidden) {
			t.Errorf("%q should be hidden:\n%s", hidden, got)
		}
	}
	if failed != 0 {
		t.Fatalf("running outside a repo must not fail setup, got %d failures", failed)
	}
}

func TestVerifyShowsRealErrors(t *testing.T) {
	findings := parseDoctor("[err ] auth  API key invalid\n[err ] languages  probe failed\n")
	for _, finding := range findings {
		if line, isFailure := verifyLine(termui.Style{}, finding); line == "" || !isFailure {
			t.Errorf("%+v should be shown as a failure", finding)
		}
	}
}

func TestHintFilterDropsHintsSetupCovers(t *testing.T) {
	out := &bytes.Buffer{}
	f := &hintFilter{w: out}
	f.Write([]byte("Logged in. API key stored for x\n"))
	f.Write([]byte("\nNo local checkouts registered yet, so search results will name files\nwithout showing their code. Register every clone under one root:\n  codastre checkout scan ~/src\n"))
	f.Write([]byte("Installed plugin codastre@x.\n\nLocal proxy: launch your agent from inside the repository so `codastre serve`\ncan unmask paths, hydrate snippets, and auto-sync your branch.\n"))
	f.Write([]byte("Open:  https://example/connect"))

	if want := "Logged in. API key stored for x\nOpen:  https://example/connect"; out.String() != want {
		t.Fatalf("got %q\nwant %q", out.String(), want)
	}
}

func TestHintFilterDropsRoutineConnectLinesButKeepsWarnings(t *testing.T) {
	out := &bytes.Buffer{}
	f := &hintFilter{w: out}
	f.Write([]byte("\nInstalling the Codastre plugin for Claude Code (from the Acme AI Marketplace)…\n" +
		"Installed plugin codastre@acme (local scope). Restart Claude Code to load it.\n" +
		"Skip this next time with --no-plugin.\n" +
		"The plugin registers its own `codastre serve` MCP server; no separate entry written.\n" +
		"warning: `claude plugin install` failed: exit 1\n" +
		"Added Codastre instructions v3 to /x/.claude/rules/codastre.md\n"))

	if want := "warning: `claude plugin install` failed: exit 1\n"; out.String() != want {
		t.Fatalf("got %q\nwant %q", out.String(), want)
	}
}

func TestVerifyIgnoresARepoWithNoRemote(t *testing.T) {
	findings := parseDoctor("[err ] repo  no remote 'origin' configured\n")
	if len(findings) != 1 {
		t.Fatalf("want one finding, got %+v", findings)
	}
	if line, isFailure := verifyLine(termui.Style{}, findings[0]); line != "" || isFailure {
		t.Fatalf("a repo with no remote should not fail setup, got %q", line)
	}
}
