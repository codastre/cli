package cmd

import (
	"bufio"
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/codastre/cli/internal/staleserve"
)

func withStaleServes(t *testing.T, found []staleserve.Process, findErr error) *[]staleserve.Process {
	t.Helper()
	origFind, origStop := findStaleServes, stopServes
	t.Cleanup(func() { findStaleServes, stopServes = origFind, origStop })
	findStaleServes = func() ([]staleserve.Process, error) { return found, findErr }
	var stopped []staleserve.Process
	stopServes = func(processes []staleserve.Process) (int, error) {
		stopped = append(stopped, processes...)
		return len(processes), nil
	}
	return &stopped
}

func promptAnswering(answer string, yes bool) (*prompter, *bytes.Buffer) {
	var out bytes.Buffer
	return &prompter{in: bufio.NewReader(strings.NewReader(answer)), out: &out, yes: yes}, &out
}

var twoStale = []staleserve.Process{{PID: 41, StartedAt: time.Now()}, {PID: 42, StartedAt: time.Now()}}

func TestSetupStopsStaleServesWhenConfirmed(t *testing.T) {
	stopped := withStaleServes(t, twoStale, nil)
	p, out := promptAnswering("1\n", false)

	setupStaleServes(p)

	if !reflect.DeepEqual(*stopped, twoStale) {
		t.Fatalf("stopped %+v, want %+v", *stopped, twoStale)
	}
	if !strings.Contains(out.String(), "stopped the old `codastre serve` of 2 agent sessions") {
		t.Fatalf("output: %s", out.String())
	}
}

func TestSetupKeepsStaleServesWhenDeclined(t *testing.T) {
	stopped := withStaleServes(t, twoStale, nil)
	p, out := promptAnswering("2\n", false)

	setupStaleServes(p)

	if len(*stopped) != 0 || !strings.Contains(out.String(), "kept") {
		t.Fatalf("stopped %+v, output: %s", *stopped, out.String())
	}
}

func TestSetupYesNeverStopsSessions(t *testing.T) {
	stopped := withStaleServes(t, twoStale, nil)
	p, out := promptAnswering("", true)

	setupStaleServes(p)

	if len(*stopped) != 0 || !strings.Contains(out.String(), "kill 41 42") {
		t.Fatalf("stopped %+v, output: %s", *stopped, out.String())
	}
}

func TestDoctorStaleServeFinding(t *testing.T) {
	withStaleServes(t, twoStale, nil)
	f, found := checkStaleServes()
	if !found || f.ok || !f.warning || !strings.Contains(f.detail, "2 agent sessions still run") {
		t.Fatalf("finding = %+v, found = %v", f, found)
	}

	withStaleServes(t, nil, nil)
	if f, found := checkStaleServes(); !found || !f.ok {
		t.Fatalf("finding with none stale = %+v, found = %v", f, found)
	}

	withStaleServes(t, nil, errors.New("ps missing"))
	if _, found := checkStaleServes(); found {
		t.Fatal("an unavailable process list should produce no finding")
	}
}
