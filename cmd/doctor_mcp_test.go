package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMCPFakeServe is not a test: it is the fake `codastre serve` the probe
// tests spawn, selected by CODASTRE_FAKE_SERVE.
func TestMCPFakeServe(t *testing.T) {
	mode := os.Getenv("CODASTRE_FAKE_SERVE")
	if mode == "" {
		t.Skip("helper process")
	}
	switch mode {
	case "no-key":
		fmt.Fprintln(os.Stderr, "Error: no API key for api.codastre.com (server https://api.codastre.com, the default) — run `codastre login` first")
		fmt.Fprintln(os.Stderr, "Usage:\n  codastre serve [flags]\n      --client string   Attribute this invocation")
		os.Exit(1)
	case "ok", "rpc-error":
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var req struct {
				ID     *int   `json:"id"`
				Method string `json:"method"`
			}
			_ = json.Unmarshal(sc.Bytes(), &req)
			switch {
			case req.ID == nil:
			case mode == "rpc-error":
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"error":{"code":-32000,"message":"HTTP 401: API key invalid"}}`+"\n", *req.ID)
			case req.Method == "tools/list":
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"QUERY"},{"name":"GRAPH"}]}}`+"\n", *req.ID)
			default:
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{}}`+"\n", *req.ID)
			}
		}
		os.Exit(0)
	}
}

func useFakeServe(t *testing.T, mode string) {
	t.Helper()
	original := mcpProbeCommand
	t.Cleanup(func() { mcpProbeCommand = original })
	mcpProbeCommand = func(ctx context.Context) *exec.Cmd {
		c := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPFakeServe$")
		c.Env = append(os.Environ(), "CODASTRE_FAKE_SERVE="+mode)
		return c
	}
}

func TestCheckMCPServeCountsTheTools(t *testing.T) {
	useFakeServe(t, "ok")
	f := checkMCPServe()
	if !f.ok || !strings.Contains(f.detail, "answered (2 tools)") {
		t.Fatalf("got %+v", f)
	}
}

func TestCheckMCPServeReportsTheStartupError(t *testing.T) {
	useFakeServe(t, "no-key")
	f := checkMCPServe()
	if f.ok {
		t.Fatal("a serve that exits at startup must fail the check")
	}
	for _, want := range []string{"exited at startup (exit status 1)", "Error: no API key for api.codastre.com"} {
		if !strings.Contains(f.detail, want) {
			t.Errorf("detail is missing %q:\n%s", want, f.detail)
		}
	}
	if strings.Contains(f.detail, "Usage:") || strings.Contains(f.detail, "--client") || strings.Contains(f.detail, "\n") {
		t.Errorf("detail must be the one error line, not the usage dump:\n%s", f.detail)
	}
}

func TestCheckMCPServeReportsAJSONRPCError(t *testing.T) {
	useFakeServe(t, "rpc-error")
	f := checkMCPServe()
	if f.ok || !strings.Contains(f.detail, "initialize: HTTP 401: API key invalid") {
		t.Fatalf("got %+v", f)
	}
}
