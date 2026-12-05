package staleserve

import (
	"reflect"
	"testing"
	"time"
)

var testNow = time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

const thisBinary = "/Users/me/.local/bin/codastre"

func finderOver(listing string) Finder {
	resolved := map[string]string{
		"codastre":          thisBinary,
		thisBinary:          thisBinary,
		"/opt/old/codastre": "/opt/old/codastre",
	}
	return Finder{
		binary:         thisBinary,
		resolveCommand: func(command string) string { return resolved[command] },
		listProcesses:  func() ([]byte, error) { return []byte(listing), nil },
		now:            func() time.Time { return testNow },
		uid:            501,
		selfPID:        999,
	}
}

func TestStartedBeforeKeepsOnlyOwnOlderServes(t *testing.T) {
	listing := `  100   501  2-03:00:00 codastre serve
  101   501       30:00 /Users/me/.local/bin/codastre serve --server https://x
  102   501    05:00:00 codastre sync
  103     0    05:00:00 codastre serve
  104   501    05:00:00 /bin/zsh -c codastre serve
  999   501    05:00:00 codastre serve
  105   501    05:00:00 not-codastre serve
`
	installedAt := testNow.Add(-time.Hour)

	stale, err := finderOver(listing).StartedBefore(installedAt)
	if err != nil {
		t.Fatal(err)
	}
	want := []Process{{PID: 100, StartedAt: testNow.Add(-51 * time.Hour)}}
	if !reflect.DeepEqual(stale, want) {
		t.Fatalf("StartedBefore = %+v, want %+v", stale, want)
	}
}

func TestStartedBeforeIgnoresServesOfAnotherInstall(t *testing.T) {
	listing := `  200   501    05:00:00 /opt/old/codastre serve
  201   501    05:00:00 /Users/me/.local/bin/codastre serve
  202   501    05:00:00 codastre serve
`
	stale, err := finderOver(listing).StartedBefore(testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 2 || stale[0].PID != 201 || stale[1].PID != 202 {
		t.Fatalf("only serves of this binary count; got %+v", stale)
	}
}

func TestServeStartedInTheSameSecondAsTheInstallIsNotStale(t *testing.T) {
	listing := "  300   501       00:10 codastre serve\n"
	installedAt := testNow.Add(-10*time.Second - 300*time.Millisecond)
	stale, err := finderOver(listing).StartedBefore(installedAt)
	if err != nil || len(stale) != 0 {
		t.Fatalf("a serve whose whole-second age only rounds it before the install is not stale; got %+v, %v", stale, err)
	}
}

func TestStartedBeforeSkipsUnparsableLines(t *testing.T) {
	listing := "garbage\n  abc  501  01:00 codastre serve\n  7  501  1:2:3:4 codastre serve\n"
	stale, err := finderOver(listing).StartedBefore(testNow)
	if err != nil || len(stale) != 0 {
		t.Fatalf("StartedBefore = %+v, %v; want none", stale, err)
	}
}

func TestParseElapsed(t *testing.T) {
	cases := map[string]time.Duration{
		"00:05":       5 * time.Second,
		"12:34":       12*time.Minute + 34*time.Second,
		"01:02:03":    time.Hour + 2*time.Minute + 3*time.Second,
		"3-00:00:01":  72*time.Hour + time.Second,
		"10-23:59:59": 10*24*time.Hour + 23*time.Hour + 59*time.Minute + 59*time.Second,
	}
	for etime, want := range cases {
		got, err := parseElapsed(etime)
		if err != nil || got != want {
			t.Errorf("parseElapsed(%q) = %v, %v; want %v", etime, got, err, want)
		}
	}
	for _, bad := range []string{"", "5", "x:10", "1:2:3:4", "a-01:00"} {
		if _, err := parseElapsed(bad); err == nil {
			t.Errorf("parseElapsed(%q) should fail", bad)
		}
	}
}
