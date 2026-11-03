package cmd

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const spinnerInterval = 100 * time.Millisecond

type stepTracker func(label string) (finish func(err error, output string))

type progress struct {
	prompter  *prompter
	title     string
	mu        sync.Mutex
	label     string
	startedAt time.Time
}

func (p *prompter) withProgress(title string, work func(out io.Writer, track stepTracker) error) error {
	if !p.style.color || p.screen == nil {
		return work(p.out, p.plainSteps)
	}

	pr := &progress{prompter: p, title: title, label: title, startedAt: time.Now()}
	var captured bytes.Buffer
	stop := make(chan struct{})
	var spinning sync.WaitGroup
	spinning.Add(1)
	go func() {
		defer spinning.Done()
		ticker := time.NewTicker(spinnerInterval)
		defer ticker.Stop()
		for frame := 0; ; frame++ {
			pr.drawSpinner(frame)
			select {
			case <-stop:
				pr.clearLine()
				return
			case <-ticker.C:
			}
		}
	}()

	originalHandoff := terminalHandoff
	terminalHandoff = pr.pauseWhile
	err := work(&captured, pr.begin)
	terminalHandoff = originalHandoff
	close(stop)
	spinning.Wait()
	_, _ = p.out.Write(captured.Bytes())
	return err
}

func (p *prompter) plainSteps(label string) func(error, string) {
	fmt.Fprintf(p.out, "%s…\n", label)
	return func(err error, output string) {
		if err != nil {
			fmt.Fprintf(p.out, "  failed: %s\n", failureReason(err, output))
		}
	}
}

func (pr *progress) begin(label string) func(error, string) {
	pr.mu.Lock()
	pr.label, pr.startedAt = label, time.Now()
	pr.mu.Unlock()
	return func(err error, output string) { pr.finish(label, err, output) }
}

func (pr *progress) finish(label string, err error, output string) {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	style := pr.prompter.style
	line := style.ok(label)
	if err != nil {
		line = style.warn(label)
	}
	fmt.Fprintf(pr.prompter.screen, "\r\x1b[2K%s%s %s\n", stepIndent, line, style.dim(elapsedSince(pr.startedAt)))
	if err != nil {
		fmt.Fprintf(pr.prompter.screen, "%s  %s\n", stepIndent, style.dim("└ "+failureReason(err, output)))
	}
	pr.label, pr.startedAt = pr.title, time.Now()
}

func (pr *progress) drawSpinner(frame int) {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	style := pr.prompter.style
	fmt.Fprintf(pr.prompter.screen, "\r\x1b[2K%s%s %s %s", stepIndent,
		style.accent(spinnerFrames[frame%len(spinnerFrames)]), pr.label, style.dim(elapsedSince(pr.startedAt)))
}

func (pr *progress) pauseWhile(run func() error) error {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	fmt.Fprint(pr.prompter.screen, "\r\x1b[2K")
	return run()
}

func (pr *progress) clearLine() {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	fmt.Fprint(pr.prompter.screen, "\r\x1b[2K")
}

const maxFailureReasonChars = 200

func failureReason(err error, output string) string {
	reason := err.Error()
	for _, line := range strings.Split(output, "\n") {
		if _, afterMark, found := strings.Cut(line, "✘"); found {
			line = afterMark
		}
		line = strings.TrimSpace(line)
		if line != "" {
			reason = line
		}
	}
	if len([]rune(reason)) > maxFailureReasonChars {
		reason = string([]rune(reason)[:maxFailureReasonChars]) + "…"
	}
	return reason
}

func elapsedSince(start time.Time) string {
	return fmt.Sprintf("%.1fs", time.Since(start).Seconds())
}
