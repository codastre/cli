package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const contractsEnvelopeJSON = `{
  "status": "ok",
  "scope": {
    "visible_repos": 4,
    "repos_with_endpoints": 1,
    "endpoints_read": 812,
    "cross_repo_possible": false,
    "warnings": ["endpoints_in_one_repo"]
  },
  "counts": {"matched": 3, "internal": 2, "orphan_exposer": 5,
             "orphan_user": 1, "quarantined": 4},
  "total": 15,
  "contracts": [
    {"contract_id": "topic::kafka::orders", "kind": "kafka", "name": "orders",
     "method": null, "status": "orphan_user",
     "exposers": [],
     "users": [{"repo_id": "11111111-2222-3333-4444-555555555555",
                "chunk_id": "c2", "path_token": "svc/consumer.go", "line": 12,
                "role": "consumer", "confidence": 0.71,
                "path_class": null, "host": null, "quarantined": false}]},
    {"contract_id": "http::GET::/users/{}", "kind": "http", "name": "/users/{}",
     "method": "GET", "status": "orphan_exposer",
     "exposers": [{"repo_id": "11111111-2222-3333-4444-555555555555",
                   "chunk_id": "c1", "path_token": "api/handlers/users.go", "line": 42,
                   "role": "route", "confidence": 0.95,
                   "path_class": "test", "host": null, "quarantined": true}],
     "users": []}
  ],
  "repos": {"11111111-2222-3333-4444-555555555555":
            {"masking_scheme": "hmac", "mask_key_rev": 3}}
}`

func TestContractsToolArgs_OmitsUnsetFilters(t *testing.T) {
	defer resetContractsFlags()
	resetContractsFlags()
	// No filters set: the server's own default (the orphan report) must apply,
	// so nothing may be sent — an empty list would ask for nothing at all.
	if got := contractsToolArgs(); len(got) != 0 {
		t.Fatalf("unset filters must send no arguments, got %v", got)
	}
}

func TestContractsToolArgs_ForwardsEveryFilter(t *testing.T) {
	defer resetContractsFlags()
	contractsStatus = []string{"matched", "internal"}
	contractsKind = []string{"kafka"}
	contractsRepo = []string{"11111111-2222-3333-4444-555555555555"}

	got := contractsToolArgs()
	assertStringSlice(t, got, "status", []string{"matched", "internal"})
	assertStringSlice(t, got, "kind", []string{"kafka"})
	assertStringSlice(t, got, "repo", []string{"11111111-2222-3333-4444-555555555555"})
}

func assertStringSlice(t *testing.T, args map[string]any, key string, want []string) {
	t.Helper()
	got, ok := args[key].([]string)
	if !ok {
		t.Fatalf("%s: missing or not a []string in %v", key, args)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s = %v, want %v", key, got, want)
	}
}

func resetContractsFlags() {
	contractsStatus, contractsKind, contractsRepo = nil, nil, nil
	contractsJSON, contractsNoUnmask = false, false
	contractsFormat, contractsKey, contractsRepoPath = "human", "", ""
}

// ── end to end, against a fake MCP server ───────────────────────────────────

// runContractsAgainst executes the command end to end against a stub MCP
// endpoint, returning stdout and the arguments the tool was called with.
func runContractsAgainst(t *testing.T, args []string) (string, map[string]any) {
	t.Helper()
	var toolArgs map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if req.Params.Name != "CONTRACTS" {
			t.Errorf("tool = %q, want CONTRACTS", req.Params.Name)
		}
		toolArgs = req.Params.Arguments
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": 1,
			"result": map[string]any{
				"content": []any{map[string]any{"type": "text", "text": contractsEnvelopeJSON}},
			},
		})
	}))
	defer srv.Close()

	defer resetContractsFlags()
	resetContractsFlags()
	var out bytes.Buffer
	// Dispatch through the root command: cobra's Execute always runs from the
	// root, so driving the subcommand directly would just print root's help.
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&bytes.Buffer{})
	defer func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	}()
	// --key short-circuits the keychain; --no-unmask keeps the run offline.
	rootCmd.SetArgs(append([]string{"contracts", "--server", srv.URL, "--key", "k", "--no-unmask"}, args...))
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	return out.String(), toolArgs
}

func TestRunContracts_FiltersReachTheTool(t *testing.T) {
	_, args := runContractsAgainst(t, []string{
		"--status", "matched", "--kind", "http", "--kind", "kafka",
		"--repo", "11111111-2222-3333-4444-555555555555",
	})
	// Arguments arrive as JSON, so slices come back as []any.
	for key, want := range map[string][]string{
		"status": {"matched"},
		"kind":   {"http", "kafka"},
		"repo":   {"11111111-2222-3333-4444-555555555555"},
	} {
		raw, ok := args[key].([]any)
		if !ok || len(raw) != len(want) {
			t.Fatalf("%s = %#v, want %v", key, args[key], want)
		}
		for i, v := range raw {
			if v != want[i] {
				t.Fatalf("%s[%d] = %v, want %v", key, i, v, want[i])
			}
		}
	}
}

func TestRunContracts_DefaultSendsNoFilters(t *testing.T) {
	_, args := runContractsAgainst(t, nil)
	if len(args) != 0 {
		t.Fatalf("default run must send no filters, got %#v", args)
	}
}

func TestRunContracts_ThreeFormats(t *testing.T) {
	human, _ := runContractsAgainst(t, nil)
	if !strings.Contains(human, "exposers (1):") {
		t.Fatalf("human format missing party detail:\n%s", human)
	}

	agent, _ := runContractsAgainst(t, []string{"--format", "agent"})
	if !strings.Contains(agent, "orphan_exposer http::GET::/users/{} — exposers: 1") {
		t.Fatalf("agent format wrong:\n%s", agent)
	}

	raw, _ := runContractsAgainst(t, []string{"--json"})
	var env map[string]any
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("--json is not a raw envelope: %v\n%s", err, raw)
	}
	if env["total"].(float64) != 15 {
		t.Fatalf("--json envelope altered: %v", env["total"])
	}
}

func TestRunContracts_NoUnmaskLeavesTokensRaw(t *testing.T) {
	got, _ := runContractsAgainst(t, nil) // runs with --no-unmask
	if !strings.Contains(got, "api/handlers/users.go:42") {
		t.Fatalf("--no-unmask must print the raw path_token:\n%s", got)
	}
}
