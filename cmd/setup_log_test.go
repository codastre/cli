package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func useTempSetupLogsDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	original := setupLogsDir
	t.Cleanup(func() { setupLogsDir = original })
	setupLogsDir = func() string { return dir }
	return dir
}

func TestSetupLogRecordsTheMachineStepsAndCommands(t *testing.T) {
	useTempSetupLogsDir(t)
	fakeClaude(t, true, "plugin install")

	log := openSetupLog(time.Now())
	restore := log.recordCommands()
	started := log.stepStarted(3, 5, "Connect your coding agent")
	_, _ = commandRunner(context.Background(), "/usr/local/bin/claude", "plugin", "install", "codastre@acme")
	log.stepFinished("Connect your coding agent", started, errors.New("plugin install failed"))
	restore()
	log.close()

	content, err := os.ReadFile(log.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"codastre ", "PATH ", "step 3/5 Connect your coding agent",
		"run claude plugin install codastre@acme → exit status 1", "output: boom", "failed after"} {
		if !strings.Contains(string(content), want) {
			t.Fatalf("log is missing %q:\n%s", want, content)
		}
	}
}

func TestSetupLogKeepsTheLastTen(t *testing.T) {
	dir := useTempSetupLogsDir(t)
	for i := 0; i < 12; i++ {
		writeTestFile(t, filepath.Join(dir, fmt.Sprintf("setup-20261001-0000%02d.log", i)), "old")
	}

	log := openSetupLog(time.Date(2026, 10, 27, 17, 0, 0, 0, time.UTC))
	log.close()

	logs, _ := filepath.Glob(filepath.Join(dir, "setup-*.log"))
	if len(logs) != setupLogsKept {
		t.Fatalf("kept %d logs, want %d", len(logs), setupLogsKept)
	}
	if _, err := os.Stat(log.path); err != nil {
		t.Fatalf("the new log was pruned: %v", err)
	}
}

func TestSetupLogCopiesScreenLinesWithoutColorsOrTheLoginCode(t *testing.T) {
	useTempSetupLogsDir(t)
	log := openSetupLog(time.Now())
	screen := log.screenCopy()
	fmt.Fprint(screen, "\x1b[32m✔ node\x1b[0m\nCode:  ABCD-1234\nWe're going to install, for Claude Code:\n")
	log.close()

	content, _ := os.ReadFile(log.path)
	got := string(content)
	if !strings.Contains(got, "| ✔ node") || !strings.Contains(got, "| We're going to install, for Claude Code:") {
		t.Fatalf("screen lines missing:\n%s", got)
	}
	if strings.Contains(got, "ABCD-1234") || strings.Contains(got, "\x1b[") {
		t.Fatalf("the login code or a color code leaked into the log:\n%s", got)
	}
}

func TestSetupLogWritesAQuestionWhenItIsAsked(t *testing.T) {
	useTempSetupLogsDir(t)
	log := openSetupLog(time.Now())
	screen := log.screenCopy()
	fmt.Fprint(screen, "Sign in now? [Y/n] ")
	afterQuestion, _ := os.ReadFile(log.path)
	fmt.Fprint(screen, "Open:  https://example.test/connect\n")
	log.close()

	if !strings.Contains(string(afterQuestion), "| Sign in now? [Y/n]") {
		t.Fatalf("the question must be logged when it's asked, not with the next line:\n%s", afterQuestion)
	}
	content, _ := os.ReadFile(log.path)
	if strings.Contains(string(content), "[Y/n]    Open:") {
		t.Fatalf("the question and the next line were merged:\n%s", content)
	}
}

func TestSetupLogFallsBackWhenTheConfigLogsDirIsNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	locked := t.TempDir()
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	fallback := t.TempDir()
	originalDir, originalFallback := setupLogsDir, setupLogsFallbackDir
	t.Cleanup(func() { setupLogsDir, setupLogsFallbackDir = originalDir, originalFallback })
	setupLogsDir = func() string { return filepath.Join(locked, "logs") }
	setupLogsFallbackDir = func() string { return fallback }

	log := openSetupLog(time.Now())
	if log == nil {
		t.Fatal("no log was opened")
	}
	log.close()
	if filepath.Dir(log.path) != fallback {
		t.Fatalf("log at %s, want it in %s", log.path, fallback)
	}
	notice := log.fallbackNotice()
	if !strings.Contains(notice, log.path) || !strings.Contains(notice, "logs is not writable") {
		t.Fatalf("notice = %q", notice)
	}
	content, _ := os.ReadFile(log.path)
	if !strings.Contains(string(content), "is not writable; logging here instead") {
		t.Fatalf("the log does not say why it is here:\n%s", content)
	}
}
