package cmd

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/codastre/cli/internal/buildinfo"
	"github.com/codastre/cli/internal/clientheader"
)

const (
	setupReportTimeout          = 2 * time.Second
	maxQueuedFailedAttempts     = 10
	queuedFailedAttemptsFile    = "setup-pending.json"
	setupRunsPath               = "/v1/me/setup-runs"
	setupReportErrorMaxLength   = 300
	setupReportVersionMaxLength = 40
)

type setupRun struct {
	id               string
	serverURL        string
	startedAt        time.Time
	steps            []setupStepReport
	startPingStarted bool
	startPingDone    chan struct{}
}

type setupStepReport struct {
	Title   string  `json:"title"`
	Seconds float64 `json:"seconds"`
	OK      bool    `json:"ok"`
}

type failedAttemptBeforeSignIn struct {
	RunID      string    `json:"run_id"`
	StartedAt  time.Time `json:"started_at"`
	FailedStep string    `json:"failed_step,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type setupRunReport struct {
	RunID           string                      `json:"run_id"`
	Event           string                      `json:"event"`
	StartedAt       time.Time                   `json:"started_at"`
	FinishedAt      *time.Time                  `json:"finished_at,omitempty"`
	Outcome         string                      `json:"outcome,omitempty"`
	FailedStep      string                      `json:"failed_step,omitempty"`
	Error           string                      `json:"error,omitempty"`
	Steps           []setupStepReport           `json:"steps,omitempty"`
	EarlierAttempts []failedAttemptBeforeSignIn `json:"earlier_attempts,omitempty"`
	CLIVersion      string                      `json:"cli_version,omitempty"`
	OS              string                      `json:"os"`
	Arch            string                      `json:"arch"`
}

var storedAPIKeyOrEmpty = func(serverURL string) string {
	key, _, err := resolveAPIKey(serverURL, "")
	if err != nil {
		return ""
	}
	return key
}

func newSetupRun(serverURL string, now time.Time) *setupRun {
	return &setupRun{id: newRandomUUID(), serverURL: serverURL, startedAt: now.UTC()}
}

func (r *setupRun) reportStartInBackground() {
	key := storedAPIKeyOrEmpty(r.serverURL)
	if key == "" {
		return
	}
	r.startPingStarted = true
	r.startPingDone = make(chan struct{})
	go func() {
		defer close(r.startPingDone)
		_ = postSetupRunReport(r.serverURL, key, r.newReport("started"))
	}()
}

func (r *setupRun) recordStep(title string, took time.Duration, err error) {
	r.steps = append(r.steps, setupStepReport{
		Title:   title,
		Seconds: took.Round(time.Millisecond).Seconds(),
		OK:      err == nil,
	})
}

func (r *setupRun) reportSuccess() {
	r.reportFinish(r.newFinishedReport("ok", "", ""))
}

func (r *setupRun) reportFailure(failedStep string, err error) {
	errorText := truncateText(err.Error(), setupReportErrorMaxLength)
	report := r.newFinishedReport("failed", failedStep, errorText)
	if !r.reportFinish(report) {
		queueFailedAttempt(failedAttemptBeforeSignIn{
			RunID:      r.id,
			StartedAt:  r.startedAt,
			FailedStep: failedStep,
			Error:      errorText,
		})
	}
}

func (r *setupRun) reportFinish(report setupRunReport) (delivered bool) {
	r.waitForStartPing()
	key := storedAPIKeyOrEmpty(r.serverURL)
	if key == "" {
		return false
	}
	report.EarlierAttempts = loadQueuedFailedAttempts()
	if postSetupRunReport(r.serverURL, key, report) != nil {
		return false
	}
	clearQueuedFailedAttempts()
	return true
}

func (r *setupRun) waitForStartPing() {
	if !r.startPingStarted {
		return
	}
	select {
	case <-r.startPingDone:
	case <-time.After(setupReportTimeout):
	}
}

func (r *setupRun) newFinishedReport(outcome, failedStep, errorText string) setupRunReport {
	report := r.newReport("finished")
	finishedAt := time.Now().UTC()
	report.FinishedAt = &finishedAt
	report.Outcome = outcome
	report.FailedStep = failedStep
	report.Error = errorText
	return report
}

func (r *setupRun) newReport(event string) setupRunReport {
	version, _, _ := buildinfo.Resolve()
	return setupRunReport{
		RunID:      r.id,
		Event:      event,
		StartedAt:  r.startedAt,
		Steps:      r.steps,
		CLIVersion: truncateText(version, setupReportVersionMaxLength),
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
	}
}

func postSetupRunReport(serverURL, key string, report setupRunReport) error {
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupReportTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+setupRunsPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	clientheader.Stamp(req, clientheader.Value())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("setup report: HTTP %d", resp.StatusCode)
	}
	return nil
}

func queuedFailedAttemptsPaths() []string {
	var paths []string
	for _, dir := range []string{setupLogsDir(), setupLogsFallbackDir()} {
		if dir != "" {
			paths = append(paths, filepath.Join(dir, queuedFailedAttemptsFile))
		}
	}
	return paths
}

func loadQueuedFailedAttempts() []failedAttemptBeforeSignIn {
	var all []failedAttemptBeforeSignIn
	for _, path := range queuedFailedAttemptsPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var attempts []failedAttemptBeforeSignIn
		if json.Unmarshal(data, &attempts) == nil {
			all = append(all, attempts...)
		}
	}
	return all
}

func queueFailedAttempt(attempt failedAttemptBeforeSignIn) {
	attempts := append(loadQueuedFailedAttempts(), attempt)
	if len(attempts) > maxQueuedFailedAttempts {
		attempts = attempts[len(attempts)-maxQueuedFailedAttempts:]
	}
	data, err := json.Marshal(attempts)
	if err != nil {
		return
	}
	clearQueuedFailedAttempts()
	for _, path := range queuedFailedAttemptsPaths() {
		if writeFileCreatingDir(path, data) == nil {
			return
		}
	}
}

func clearQueuedFailedAttempts() {
	for _, path := range queuedFailedAttemptsPaths() {
		_ = os.Remove(path)
	}
}

func writeFileCreatingDir(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func newRandomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func truncateText(s string, maxLength int) string {
	if len(s) <= maxLength {
		return s
	}
	return s[:maxLength]
}
