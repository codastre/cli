package cmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type fakeSetupRunsServer struct {
	url     string
	mu      sync.Mutex
	reports []setupRunReport
	auth    []string
}

func (s *fakeSetupRunsServer) received() []setupRunReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]setupRunReport(nil), s.reports...)
}

func startFakeSetupRunsServer(t *testing.T, storedKey *string) *fakeSetupRunsServer {
	t.Helper()
	fake := &fakeSetupRunsServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var report setupRunReport
		_ = json.NewDecoder(req.Body).Decode(&report)
		fake.mu.Lock()
		fake.reports = append(fake.reports, report)
		fake.auth = append(fake.auth, req.Header.Get("Authorization"))
		fake.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	fake.url = srv.URL

	logsDir, fallbackDir := t.TempDir(), t.TempDir()
	origLogsDir, origFallbackDir, origKey := setupLogsDir, setupLogsFallbackDir, storedAPIKeyOrEmpty
	setupLogsDir = func() string { return logsDir }
	setupLogsFallbackDir = func() string { return fallbackDir }
	storedAPIKeyOrEmpty = func(string) string { return *storedKey }
	t.Cleanup(func() {
		setupLogsDir, setupLogsFallbackDir, storedAPIKeyOrEmpty = origLogsDir, origFallbackDir, origKey
	})
	return fake
}

func TestSetupRunReportsStartAndSuccess(t *testing.T) {
	key := "k1"
	server := startFakeSetupRunsServer(t, &key)

	run := newSetupRun(server.url, time.Now())
	run.reportStartInBackground()
	run.recordStep("Sign in", 1500*time.Millisecond, nil)
	run.reportSuccess()

	reports := server.received()
	if len(reports) != 2 || reports[0].Event != "started" || reports[1].Event != "finished" {
		t.Fatalf("want started then finished, got %+v", reports)
	}
	finished := reports[1]
	if finished.Outcome != "ok" || finished.FinishedAt == nil || finished.RunID != reports[0].RunID {
		t.Fatalf("bad finished report: %+v", finished)
	}
	if len(finished.Steps) != 1 || finished.Steps[0].Seconds != 1.5 || !finished.Steps[0].OK {
		t.Fatalf("bad steps: %+v", finished.Steps)
	}
	if server.auth[1] != "Bearer k1" {
		t.Fatalf("want the stored key, got %q", server.auth[1])
	}
}

func TestSetupRunFailedBeforeSignInIsSentByTheNextRun(t *testing.T) {
	key := ""
	server := startFakeSetupRunsServer(t, &key)
	configNotWritable := errors.New("~/.config is not writable")

	failedRun := newSetupRun(server.url, time.Now())
	failedRun.reportStartInBackground()
	failedRun.recordStep("Check prerequisites", time.Second, configNotWritable)
	failedRun.reportFailure("Check prerequisites", configNotWritable)

	if n := len(server.received()); n != 0 {
		t.Fatalf("want no report without a key, got %d", n)
	}
	if queued := loadQueuedFailedAttempts(); len(queued) != 1 || queued[0].FailedStep != "Check prerequisites" {
		t.Fatalf("want the failed run queued, got %+v", queued)
	}

	key = "k2"
	newSetupRun(server.url, time.Now()).reportSuccess()

	reports := server.received()
	if len(reports) != 1 {
		t.Fatalf("want one finished report, got %+v", reports)
	}
	if attempts := reports[0].EarlierAttempts; len(attempts) != 1 || attempts[0].RunID != failedRun.id {
		t.Fatalf("want the queued attempt sent, got %+v", attempts)
	}
	if queued := loadQueuedFailedAttempts(); len(queued) != 0 {
		t.Fatalf("want the queue cleared, got %+v", queued)
	}
}
