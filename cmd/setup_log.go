package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/codastre/cli/internal/buildinfo"
)

const (
	setupLogsKept           = 10
	setupLogOutputTailBytes = 2000
	setupLogPrefix          = "setup-"
)

type setupLog struct {
	file *os.File
	path string
	// unwritableDir is the preferred logs dir when it could not be used and
	// the log went to the temp-dir fallback instead; "" otherwise.
	unwritableDir string
}

var setupLogsDir = func() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "codastre", "logs")
}

// The logs dir under ~/.config is the one people are told to send; when it
// can't be written (a root-owned ~/.config) the log still has to exist, since
// that is exactly the setup that fails and needs one.
var setupLogsFallbackDir = func() string {
	return filepath.Join(os.TempDir(), "codastre-logs")
}

func openSetupLog(now time.Time) *setupLog {
	preferred := setupLogsDir()
	unwritable := ""
	for _, dir := range []string{preferred, setupLogsFallbackDir()} {
		if dir == "" {
			continue
		}
		if file, path, ok := createSetupLog(dir, now); ok {
			pruneSetupLogs(dir)
			log := &setupLog{file: file, path: path, unwritableDir: unwritable}
			log.writeMachine()
			if unwritable != "" {
				log.printf("logs dir %s is not writable; logging here instead", unwritable)
			}
			return log
		}
		unwritable = dir
	}
	return nil
}

func createSetupLog(dir string, now time.Time) (*os.File, string, bool) {
	if os.MkdirAll(dir, 0o700) != nil {
		return nil, "", false
	}
	path := filepath.Join(dir, setupLogPrefix+now.Format("20060102-150405")+".log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, "", false
	}
	return file, path, true
}

// fallbackNotice is the line setup prints up front when the log is not where
// people expect it; "" when it is.
func (l *setupLog) fallbackNotice() string {
	if l == nil || l.unwritableDir == "" {
		return ""
	}
	return fmt.Sprintf("Setup log: %s (%s is not writable)", l.path, displayPath(l.unwritableDir))
}

func pruneSetupLogs(dir string) {
	logs, _ := filepath.Glob(filepath.Join(dir, setupLogPrefix+"*.log"))
	sort.Strings(logs)
	for len(logs) > setupLogsKept {
		_ = os.Remove(logs[0])
		logs = logs[1:]
	}
}

func (l *setupLog) printf(format string, args ...any) {
	if l == nil {
		return
	}
	fmt.Fprintf(l.file, "%s  %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
}

func (l *setupLog) close() {
	if l != nil {
		_ = l.file.Close()
	}
}

func (l *setupLog) writeMachine() {
	version, commit, _ := buildinfo.Resolve()
	l.printf("codastre %s (commit %s) on %s/%s", version, commit, runtime.GOOS, runtime.GOARCH)
	l.printf("shell %s", os.Getenv("SHELL"))
	if claude, err := claudeLookPath(); err == nil {
		l.printf("claude %s%s", claude, throughWrapperSuffix(claude))
	} else {
		l.printf("claude not found on PATH")
	}
	l.printf("PATH %s", os.Getenv("PATH"))
}

func (l *setupLog) stepStarted(number, total int, title string) time.Time {
	l.printf("step %d/%d %s", number, total, title)
	return time.Now()
}

func (l *setupLog) stepFinished(title string, started time.Time, err error) {
	if err != nil {
		l.printf("step %s failed after %s: %v", title, time.Since(started).Round(time.Millisecond), err)
		return
	}
	l.printf("step %s done in %s", title, time.Since(started).Round(time.Millisecond))
}

func (l *setupLog) command(name string, args []string, started time.Time, err error, output []byte) {
	result := "ok"
	if err != nil {
		result = err.Error()
	}
	l.printf("run %s %s → %s in %s", filepath.Base(name), strings.Join(args, " "), result,
		time.Since(started).Round(time.Millisecond))
	if tail := outputTail(output); tail != "" {
		l.printf("  output: %s", strings.ReplaceAll(tail, "\n", "\n  "))
	}
}

func outputTail(output []byte) string {
	text := strings.TrimSpace(string(output))
	if len(text) > setupLogOutputTailBytes {
		text = "…" + text[len(text)-setupLogOutputTailBytes:]
	}
	return text
}

func (l *setupLog) recordCommands() (restore func()) {
	if l == nil {
		return func() {}
	}
	originalRun, originalInteractive, originalClone := commandRunner, interactiveRunner, gitCloneShallow
	commandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		started := time.Now()
		output, err := originalRun(ctx, name, args...)
		l.command(name, args, started, err, output)
		return output, err
	}
	interactiveRunner = func(ctx context.Context, name string, args ...string) error {
		started := time.Now()
		err := originalInteractive(ctx, name, args...)
		l.command(name, append([]string{"(in the terminal)"}, args...), started, err, nil)
		return err
	}
	gitCloneShallow = func(ctx context.Context, repoURL, dir string) error {
		started := time.Now()
		err := originalClone(ctx, repoURL, dir)
		l.command("git", []string{"clone", repoURL}, started, err, nil)
		return err
	}
	return func() {
		commandRunner, interactiveRunner, gitCloneShallow = originalRun, originalInteractive, originalClone
	}
}

func (l *setupLog) displayPath() string {
	if l == nil {
		return ""
	}
	return displayPath(l.path)
}

var terminalEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

type setupLogScreen struct {
	log     *setupLog
	pending []byte
}

func (l *setupLog) screenCopy() io.Writer {
	if l == nil {
		return io.Discard
	}
	return &setupLogScreen{log: l}
}

func (s *setupLogScreen) Write(chunk []byte) (int, error) {
	s.pending = append(s.pending, chunk...)
	for {
		end := bytes.IndexByte(s.pending, '\n')
		if end < 0 {
			break
		}
		s.log.screenLine(string(s.pending[:end]))
		s.pending = s.pending[end+1:]
	}
	if isWaitingForAnAnswer(s.pending) {
		s.log.screenLine(string(s.pending))
		s.pending = nil
	}
	return len(chunk), nil
}

// Setup's questions end with a space and no line break while they wait for the user.
func isWaitingForAnAnswer(pending []byte) bool {
	return len(pending) > 0 && pending[len(pending)-1] == ' '
}

func (l *setupLog) screenLine(line string) {
	line = strings.TrimSpace(terminalEscape.ReplaceAllString(line, ""))
	if line == "" {
		return
	}
	if strings.HasPrefix(line, "Code:") {
		line = "Code: <hidden>"
	}
	l.printf("  | %s", line)
}
