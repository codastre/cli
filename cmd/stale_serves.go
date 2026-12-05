package cmd

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/codastre/cli/internal/staleserve"
)

const staleServeLabel = "stale serve"

var findStaleServes = func() ([]staleserve.Process, error) {
	exe, err := currentExecutable()
	if err != nil {
		return nil, err
	}
	installedAt, err := staleserve.InstalledAt(exe)
	if err != nil {
		return nil, err
	}
	return staleserve.NewFinder(exe).StartedBefore(installedAt)
}

var stopServes = staleserve.Stop

func checkStaleServes() (finding, bool) {
	stale, err := findStaleServes()
	if err != nil {
		return finding{}, false
	}
	if len(stale) == 0 {
		return finding{label: staleServeLabel, ok: true, detail: "none"}, true
	}
	return finding{
		label:   staleServeLabel,
		ok:      false,
		warning: true,
		detail: fmt.Sprintf("%s still run a `codastre serve` started before this install (old code) — "+
			"run `codastre setup` to stop them, or reconnect Codastre (/mcp) in those sessions",
			countLabel(len(stale), "agent session")),
	}, true
}

func setupStaleServes(p *prompter) {
	stale, err := findStaleServes()
	if err != nil {
		return
	}
	if len(stale) == 0 {
		fmt.Fprintln(p.out, p.style.ok("no agent session runs an older codastre"))
		return
	}

	fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("%s still run a `codastre serve` started before this install",
		countLabel(len(stale), "agent session"))))
	stopHint := "those sessions lose Codastre tools until you reconnect it (/mcp) or restart them"
	if p.yes {
		fmt.Fprintln(p.out, p.style.dim("--yes doesn't stop them; "+stopHint+". To stop them: kill "+pidList(stale)))
		return
	}
	stop := p.chooseYes("Stop them?",
		option{label: "Yes, stop them", hint: stopHint},
		option{label: "No, keep them running"})
	if !stop {
		fmt.Fprintln(p.out, p.style.dim("kept — they keep running the old version"))
		return
	}
	stopped, err := stopServes(stale)
	if err != nil {
		fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("could not stop some: %v", err)))
	}
	if stopped > 0 {
		fmt.Fprintln(p.out, p.style.ok("stopped the old `codastre serve` of "+countLabel(stopped, "agent session")))
	}
}

func pidList(processes []staleserve.Process) string {
	pids := make([]string, len(processes))
	for i, proc := range processes {
		pids[i] = strconv.Itoa(proc.PID)
	}
	return strings.Join(pids, " ")
}
