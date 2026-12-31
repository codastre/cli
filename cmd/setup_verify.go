package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/codastre/cli/internal/termui"
)

type doctorFinding struct {
	status string
	label  string
	detail string
}

var doctorLine = regexp.MustCompile(`^\[(ok|warn|err)\s*\]\s+(.+?)(?:\s{2,}(.*))?$`)

var verifyLabels = map[string]string{
	"server reachable": "Server reachable",
	"auth":             "Signed in",
	"keychain":         "API key stored in the keychain",
	"checkouts":        "Local repositories",
	"git":              "git",
	"node":             "Node.js",
	"mcp serve":        "Agent MCP server (codastre serve) starts",
}

var shownOnlyWhenFailing = map[string]bool{
	"languages":            true,
	"github app":           true,
	"usage tracking":       true,
	"otel content logging": true,
	"shallow clone":        true,
	staleServeLabel:        true,
}

const (
	notInARepo       = "not in a git repository"
	repoWithNoRemote = "no remote 'origin' configured"
)

func setupVerify(p *prompter) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var report bytes.Buffer
	doctor := exec.Command(exe, "doctor")
	doctor.Stdout, doctor.Stderr = &report, &report
	_ = doctor.Run()

	failed := 0
	for _, finding := range parseDoctor(report.String()) {
		line, isFailure := verifyLine(p.style, finding)
		if line == "" {
			continue
		}
		fmt.Fprintln(p.out, line)
		if isFailure {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%s failed — run `codastre doctor` for the full report", countLabel(failed, "check"))
	}
	return nil
}

func parseDoctor(report string) []doctorFinding {
	var findings []doctorFinding
	for _, line := range strings.Split(report, "\n") {
		if match := doctorLine.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			findings = append(findings, doctorFinding{status: match[1], label: match[2], detail: match[3]})
		}
	}
	return findings
}

func verifyLine(st termui.Style, finding doctorFinding) (line string, isFailure bool) {
	if strings.Contains(finding.detail, notInARepo) || strings.Contains(finding.detail, repoWithNoRemote) {
		return "", false
	}
	if finding.status == "ok" && shownOnlyWhenFailing[finding.label] {
		return "", false
	}
	if finding.status == "warn" && shownOnlyWhenFailing[finding.label] {
		return "", false
	}

	label := finding.label
	if friendly, ok := verifyLabels[label]; ok {
		label = friendly
	}
	detail := ""
	if finding.detail != "" {
		detail = "  " + st.Dim(finding.detail)
	}
	switch finding.status {
	case "ok":
		return st.OK(label) + detail, false
	case "warn":
		return st.Warn(label) + detail, false
	default:
		return st.Fail(label) + detail, true
	}
}

func printNextSteps(out io.Writer, st termui.Style, name, reloadHint string) {
	restart := reloadHint
	if restart == "" {
		restart = "Connect your agent: codastre connect <claude|pi|codex|opencode>"
	}
	allSet := "You're all set! 🎉"
	if name != "" {
		allSet = name + ", you're all set! 🎉"
	}
	fmt.Fprint(out, "\n"+st.Card([]string{
		st.Bold(allSet),
		"",
		"1. " + restart,
		"2. Ask it something that spans repos, for example:",
		st.Accent("   \"How does the endpoint behind the statistics cash"),
		st.Accent("   flow chart work? What are the main repos it touches?\""),
	}))
}
