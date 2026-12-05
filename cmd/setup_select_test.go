package cmd

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func TestMoveSelection(t *testing.T) {
	cases := []struct {
		name     string
		selected int
		key      string
		want     int
		outcome  selectionOutcome
	}{
		{"down", 0, keyDown, 1, selectionMoved},
		{"down wraps", 3, keyDown, 0, selectionMoved},
		{"up wraps", 0, keyUp, 3, selectionMoved},
		{"vim keys", 1, "k", 0, selectionMoved},
		{"number jumps", 0, "3", 2, selectionMoved},
		{"number out of range", 0, "9", 0, selectionIgnored},
		{"enter confirms", 2, "\r", 2, selectionConfirmed},
		{"escape cancels", 2, keyEscape, 2, selectionCancelled},
		{"ctrl-c interrupts", 2, keyCtrlC, 2, selectionInterrupted},
		{"other keys ignored", 1, "x", 1, selectionIgnored},
	}
	for _, c := range cases {
		got, outcome := moveSelection(c.selected, 4, c.key)
		if got != c.want || outcome != c.outcome {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", c.name, got, outcome, c.want, c.outcome)
		}
	}
}

func TestChooseByNumber(t *testing.T) {
	options := []option{{label: "A"}, {label: "B"}, {label: "C"}}
	cases := map[string]int{"\n": 1, "3\n": 2, "-\n": noChoice, "nope\n": 1, "": noChoice}
	for input, want := range cases {
		p := &prompter{in: bufio.NewReader(strings.NewReader(input)), out: &bytes.Buffer{}}
		if got := p.choose("Pick", options, 1); got != want {
			t.Errorf("input %q: got %d, want %d", input, got, want)
		}
	}
}

func TestChooseWithYesTakesThePreselection(t *testing.T) {
	p := &prompter{yes: true}
	if got := p.choose("Pick", []option{{label: "A"}, {label: "B"}}, 1); got != 1 {
		t.Fatalf("got %d", got)
	}
}

func TestAgentOptionsPreselectsTheFirstInstalledAgent(t *testing.T) {
	isolateMCPConfigHome(t)
	fakeSetupLookPath(t, "claude", "codex", "opencode")
	options, preselected := agentOptions()
	if setupAgents[preselected].target != "pi" || options[preselected].hint != "installed" {
		t.Fatalf("want pi preselected and marked installed, got %d %+v", preselected, options)
	}

	fakeSetupLookPath(t, "claude", "codex", "opencode", "pi")
	if _, preselected := agentOptions(); preselected != 0 {
		t.Fatalf("nothing installed should default to Claude Code, got %d", preselected)
	}
}
