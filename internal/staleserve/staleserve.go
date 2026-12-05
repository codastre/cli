package staleserve

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errUnsupported = errors.New("not supported on this platform")

// ps reports elapsed time in whole seconds, so a serve started just after an install can look older.
const psResolutionMargin = 2 * time.Second

type Process struct {
	PID       int
	StartedAt time.Time
}

type Finder struct {
	binary         string
	resolveCommand func(command string) string
	listProcesses  func() ([]byte, error)
	now            func() time.Time
	uid            int
	selfPID        int
}

func NewFinder(binary string) Finder {
	return Finder{
		binary:         resolvedPath(binary),
		resolveCommand: resolveCommand,
		listProcesses:  runPS,
		now:            time.Now,
		uid:            os.Getuid(),
		selfPID:        os.Getpid(),
	}
}

// Agents often start a bare `codastre`, so a PATH lookup tells which install it came from.
func resolveCommand(command string) string {
	if !strings.Contains(command, "/") {
		found, err := exec.LookPath(command)
		if err != nil {
			return ""
		}
		command = found
	}
	return resolvedPath(command)
}

func resolvedPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// Agents run `codastre serve` for a whole session, so one started before an install keeps the old code.
func (f Finder) StartedBefore(installedAt time.Time) ([]Process, error) {
	listing, err := f.listProcesses()
	if err != nil {
		return nil, err
	}
	now := f.now()
	var stale []Process
	scanner := bufio.NewScanner(bytes.NewReader(listing))
	for scanner.Scan() {
		proc, isOwnServe := f.parseLine(scanner.Text(), now)
		if isOwnServe && proc.StartedAt.Before(installedAt.Add(-psResolutionMargin)) {
			stale = append(stale, proc)
		}
	}
	return stale, scanner.Err()
}

func (f Finder) parseLine(line string, now time.Time) (Process, bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return Process{}, false
	}
	pid, pidErr := strconv.Atoi(fields[0])
	uid, uidErr := strconv.Atoi(fields[1])
	elapsed, elapsedErr := parseElapsed(fields[2])
	if pidErr != nil || uidErr != nil || elapsedErr != nil {
		return Process{}, false
	}
	isCodastreServe := filepath.Base(fields[3]) == "codastre" && fields[4] == "serve"
	if !isCodastreServe || uid != f.uid || pid == f.selfPID {
		return Process{}, false
	}
	if f.resolveCommand(fields[3]) != f.binary {
		return Process{}, false
	}
	return Process{PID: pid, StartedAt: now.Add(-elapsed)}, true
}

// ps etime is [[dd-]hh:]mm:ss on both macOS and Linux.
func parseElapsed(etime string) (time.Duration, error) {
	days := 0
	if dayPart, rest, hasDays := strings.Cut(etime, "-"); hasDays {
		d, err := strconv.Atoi(dayPart)
		if err != nil {
			return 0, err
		}
		days, etime = d, rest
	}
	parts := strings.Split(etime, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("unexpected elapsed time %q", etime)
	}
	seconds := 0
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return 0, err
		}
		seconds = seconds*60 + n
	}
	return time.Duration(days)*24*time.Hour + time.Duration(seconds)*time.Second, nil
}
