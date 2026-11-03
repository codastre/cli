package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/codastre/cli/internal/buildinfo"
)

const (
	mcpProbeTimeout      = 10 * time.Second
	mcpProbeLookupBudget = 5 * time.Second
	// launchd's default PATH: what an app-spawned process gets before any
	// shell profile runs.
	appLaunchPath = "/usr/bin:/bin:/usr/sbin:/sbin"
)

// mcpProbeCommand builds the `codastre serve` an agent app would spawn: the
// binary its login shell resolves (falling back to this one), the app's
// near-empty environment — so no $CODASTRE_SERVER inherited from this
// terminal — and a cwd outside any repo so the HEAD watcher never syncs.
var mcpProbeCommand = func(ctx context.Context) *exec.Cmd {
	exe := appCodastre(ctx)
	probe := exec.CommandContext(ctx, exe, "serve")
	probe.Env = append(appLaunchEnv(), "PATH="+appLaunchPath)
	probe.Dir = os.TempDir()
	return probe
}

func appCodastre(ctx context.Context) string {
	if shell := os.Getenv("SHELL"); shell != "" {
		lookupCtx, cancel := context.WithTimeout(ctx, mcpProbeLookupBudget)
		defer cancel()
		if found := loginShellCodastre(lookupCtx, shell); found != "" {
			return found
		}
	}
	if exe, err := currentExecutable(); err == nil {
		return exe
	}
	return binaryName
}

// checkMCPServe starts `codastre serve` the way the agent plugin does and
// runs the MCP handshake against it: initialize, then tools/list. Both are
// read-only. A failure carries serve's own last stderr line — the message an
// agent app swallows behind "connection closed".
func checkMCPServe() finding {
	ctx, cancel := context.WithTimeout(context.Background(), mcpProbeTimeout)
	defer cancel()
	probe := mcpProbeCommand(ctx)
	var stderr bytes.Buffer
	probe.Stderr = &stderr
	stdin, err := probe.StdinPipe()
	if err != nil {
		return mcpFinding(probe.Path, err, "")
	}
	stdout, err := probe.StdoutPipe()
	if err != nil {
		return mcpFinding(probe.Path, err, "")
	}
	if err := probe.Start(); err != nil {
		return mcpFinding(probe.Path, err, "")
	}
	tools, handshakeErr := mcpHandshake(stdin, stdout)
	_ = stdin.Close()
	waitErr := probe.Wait()
	if handshakeErr == nil {
		return finding{label: "mcp serve", ok: true,
			detail: fmt.Sprintf("%s serve answered (%s)", displayPath(probe.Path), countLabel(tools, "tool"))}
	}
	if ctx.Err() != nil {
		handshakeErr = fmt.Errorf("no answer within %s", mcpProbeTimeout)
	} else if waitErr != nil {
		// Writing to or reading from a process that already died reports a
		// pipe error; the exit status is the meaningful part.
		handshakeErr = fmt.Errorf("exited at startup (%v)", waitErr)
	}
	return mcpFinding(probe.Path, handshakeErr, serveErrorLine(stderr.String()))
}

func mcpFinding(exe string, err error, stderrLine string) finding {
	detail := fmt.Sprintf("%s serve: %v", displayPath(exe), err)
	if stderrLine != "" {
		detail += ": " + stderrLine
	}
	return finding{label: "mcp serve", ok: false, detail: detail}
}

type mcpResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// mcpHandshake speaks newline-delimited JSON-RPC over the given pipes and
// returns how many tools the server lists.
func mcpHandshake(in io.Writer, out io.Reader) (int, error) {
	r := bufio.NewReaderSize(out, 64*1024)
	if _, err := mcpCall(in, r, 1, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "codastre-doctor", "version": buildVersion()},
	}); err != nil {
		return 0, err
	}
	if _, err := fmt.Fprintln(in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); err != nil {
		return 0, err
	}
	result, err := mcpCall(in, r, 2, "tools/list", map[string]any{})
	if err != nil {
		return 0, err
	}
	var list struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(result, &list); err != nil {
		return 0, fmt.Errorf("tools/list: %w", err)
	}
	if len(list.Tools) == 0 {
		return 0, errors.New("tools/list returned no tools")
	}
	return len(list.Tools), nil
}

func mcpCall(in io.Writer, r *bufio.Reader, id int, method string, params any) (json.RawMessage, error) {
	req, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(in, "%s\n", req); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	line, err := r.ReadBytes('\n')
	if err != nil && len(bytes.TrimSpace(line)) == 0 {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	var resp mcpResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("%s: unreadable reply %q", method, strings.TrimSpace(string(line)))
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("%s: %s", method, resp.Error.Message)
	}
	return resp.Result, nil
}

func buildVersion() string {
	version, _, _ := buildinfo.Resolve()
	return version
}

// serveErrorLine picks the line worth showing from serve's stderr: cobra's
// "Error: …" when there is one (a usage dump may follow it), else the last line.
func serveErrorLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, "Error:") {
			return line
		}
	}
	return strings.TrimSpace(lines[len(lines)-1])
}
