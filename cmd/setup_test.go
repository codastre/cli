package cmd

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/termui"
)

func newPrompter(input string, yes bool) (*prompter, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &prompter{in: bufio.NewReader(strings.NewReader(input)), out: out, yes: yes}, out
}

func TestPrompterChooseYes(t *testing.T) {
	yes, no := option{label: "Yes"}, option{label: "No"}
	for input, want := range map[string]bool{"\n": true, "1\n": true, "2\n": false, "-\n": false} {
		if p, _ := newPrompter(input, false); p.chooseYes("ok?", yes, no) != want {
			t.Errorf("chooseYes(%q) = %v, want %v", input, !want, want)
		}
	}
	if p, _ := newPrompter("", false); p.chooseYes("ok?", yes, no) {
		t.Error("no input at all must not count as yes")
	}
	if p, out := newPrompter("", true); !p.chooseYes("ok?", yes, no) || out.Len() != 0 {
		t.Error("--yes should accept without prompting")
	}
}

func TestPrompterAsk(t *testing.T) {
	cases := map[string]string{"\n": "~/src", "-\n": "", "~/work\n": "~/work"}
	for input, want := range cases {
		if p, _ := newPrompter(input, false); p.ask("root", "~/src") != want {
			t.Errorf("ask(%q) want %q", input, want)
		}
	}
	if p, _ := newPrompter("", true); p.ask("root", "~/src") != "~/src" {
		t.Error("--yes should take the default")
	}
}

func fakeSetupLookPath(t *testing.T, missing ...string) {
	t.Helper()
	orig := setupLookPath
	t.Cleanup(func() { setupLookPath = orig })
	fakeClaudeDesktop(t, false)
	setupLookPath = func(name string) (string, error) {
		for _, m := range missing {
			if m == name {
				return "", errors.New("not found")
			}
		}
		return "/usr/bin/" + name, nil
	}
}

func TestSetupPrereqsNeedsGit(t *testing.T) {
	fakeSetupLookPath(t, "git")
	if err := setupPrereqs(&bytes.Buffer{}, termui.Style{}); err == nil {
		t.Fatal("want an error without git")
	}
}

func TestSetupPrereqsWarnsButContinues(t *testing.T) {
	fakeSetupLookPath(t, "node")
	out := &bytes.Buffer{}
	if err := setupPrereqs(out, termui.Style{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"✓ git", "! node", "node not found"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestLoginLinkOpenerOpensTheLinkOnce(t *testing.T) {
	var opened []string
	orig := setupOpenBrowser
	t.Cleanup(func() { setupOpenBrowser = orig })
	setupOpenBrowser = func(url string) error { opened = append(opened, url); return nil }

	out := &bytes.Buffer{}
	b := &loginLinkOpener{w: out}
	b.Write([]byte("Open:  https://dash.example/con"))
	b.Write([]byte("nect\nCode:  AB12-CD34\n"))
	b.Write([]byte("Open:  https://other\n"))

	if len(opened) != 1 || opened[0] != "https://dash.example/connect?code=AB12-CD34" {
		t.Fatalf("opened %q", opened)
	}
	if !strings.Contains(out.String(), "Code:  AB12-CD34") {
		t.Fatalf("output not passed through: %q", out)
	}
}

func TestFirstName(t *testing.T) {
	cases := []struct{ full, login, want string }{
		{"Bruno Trivellato", "bruno.trivellato", "Bruno"},
		{"", "andrea.piras", "Andrea"},
		{"  ", "lucas_carvalho", "Lucas"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := firstName(c.full, c.login); got != c.want {
			t.Errorf("firstName(%q, %q) = %q, want %q", c.full, c.login, got, c.want)
		}
	}
}

func TestWithProgressShowsEachStepThenTheCapturedOutput(t *testing.T) {
	screen, out := &bytes.Buffer{}, &bytes.Buffer{}
	p := &prompter{out: out, screen: screen, style: termui.Style{Color: true}}

	err := p.withProgress("Installing for pi…", func(w io.Writer, track stepTracker) error {
		track("Downloading the Codastre skills")(nil, "")
		track("Refreshing the plugin marketplace")(errors.New("exit status 1"), "Adding marketplace…✘ Failed to add marketplace: source differs\n")
		_, err := io.WriteString(w, "Wrote MCP server\n")
		return err
	})

	for _, want := range []string{"✓ Downloading the Codastre skills", "! Refreshing the plugin marketplace", "└ Failed to add marketplace: source differs"} {
		if !strings.Contains(termui.StripANSI(screen.String()), want) {
			t.Errorf("screen missing %q: %q", want, screen)
		}
	}
	if err != nil || out.String() != "Wrote MCP server\n" {
		t.Fatalf("err=%v out=%q", err, out)
	}
}

func TestWithProgressWithoutColorPrintsPlainSteps(t *testing.T) {
	out := &bytes.Buffer{}
	p := &prompter{out: out}
	_ = p.withProgress("x", func(w io.Writer, track stepTracker) error {
		track("Installing the Codastre plugin")(nil, "")
		_, err := io.WriteString(w, "plain\n")
		return err
	})
	if out.String() != "Installing the Codastre plugin…\nplain\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestDescribeCommand(t *testing.T) {
	cases := map[string][]string{
		"Refreshing the plugin marketplace": {"plugin", "marketplace", "update", "acme-plugins"},
		"Installing the Codastre plugin":    {"plugin", "install", "codastre@x", "--scope", "user"},
		"Checking the pi version":           {"--version"},
	}
	for want, args := range cases {
		name := "/usr/local/bin/claude"
		if want == "Checking the pi version" {
			name = "/usr/local/bin/pi"
		}
		if got := describeCommand(name, args); got != want {
			t.Errorf("describeCommand(%v) = %q, want %q", args, got, want)
		}
	}
}

func TestNextStepsGreetsByFirstName(t *testing.T) {
	out := &bytes.Buffer{}
	printNextSteps(out, termui.Style{}, "Bruno", "Restart pi to load Codastre.")
	if !strings.Contains(out.String(), "Bruno, you're all set! 🎉") {
		t.Fatalf("got:\n%s", out)
	}
	out.Reset()
	printNextSteps(out, termui.Style{}, "", "Restart pi to load Codastre.")
	if !strings.Contains(out.String(), "You're all set! 🎉") {
		t.Fatalf("got:\n%s", out)
	}
}

func TestPrintPlanListsWhatAndWhy(t *testing.T) {
	out := &bytes.Buffer{}
	printPlan(&prompter{out: out}, setupAgents[0].label, setupAgents[0].plan)
	got := out.String()
	for _, want := range []string{"We're going to install, for Claude Code:", "1. The Codastre plugin — skills", "3. Instructions in ~/.claude/CLAUDE.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
