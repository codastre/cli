package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/codastre/cli/internal/clientheader"
	"github.com/codastre/cli/internal/config"
	"github.com/codastre/cli/internal/keychain"
	"github.com/spf13/cobra"
)

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: "Authenticate via RFC 8628 device-code flow; stores key in OS keychain",
	RunE:  runLogin,
}

var (
	loginServerURL string
	loginLabel     string
)

func init() {
	loginCmd.Flags().StringVar(&loginServerURL, "server", defaultServerURL(), "Server URL [$CODASTRE_SERVER]")
	loginCmd.Flags().StringVar(&loginLabel, "label", "", "Human label for this key so the agent is distinguishable (default: hostname)")
	rootCmd.AddCommand(loginCmd)
}

// deviceLabel returns the explicit --label, falling back to the machine hostname
// so a member's keys are distinguishable in the dashboard without extra flags.
func deviceLabel() string {
	if strings.TrimSpace(loginLabel) != "" {
		return strings.TrimSpace(loginLabel)
	}
	if host, err := os.Hostname(); err == nil && host != "" {
		return host
	}
	return ""
}

type deviceCodeResp struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
}

type tokenResp struct {
	APIKey string `json:"api_key"`
	Error  string `json:"error"`
}

func runLogin(cmd *cobra.Command, args []string) error {
	serverURL := strings.TrimRight(loginServerURL, "/")

	reqBody, err := json.Marshal(map[string]string{"label": deviceLabel()})
	if err != nil {
		return fmt.Errorf("encode device request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, serverURL+"/v1/auth/device", bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("device code request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	clientheader.Stamp(req, clientheader.Value())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("device code request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("device code request failed (%d): %s", resp.StatusCode, body)
	}

	var dc deviceCodeResp
	if err := json.Unmarshal(body, &dc); err != nil {
		return fmt.Errorf("decode device code response: %w", err)
	}

	fmt.Fprintf(cmd.OutOrStdout(), "Open:  %s\nCode:  %s\n\nWaiting for authorization...\n",
		dc.VerificationURI, dc.UserCode)

	interval := time.Duration(dc.Interval) * time.Second
	if interval == 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)

	for time.Now().Before(deadline) {
		time.Sleep(interval)

		apiKey, done, delay, err := pollToken(serverURL, dc.DeviceCode)
		if err != nil {
			return err
		}
		if delay > 0 {
			interval += delay
			continue
		}
		if !done {
			continue
		}

		store, isFallback, err := keychain.Open()
		if err != nil {
			return fmt.Errorf("open keychain: %w", err)
		}
		if isFallback {
			fmt.Fprintln(cmd.ErrOrStderr(), "warning: OS keychain unavailable; using file storage")
		}
		host := extractHost(serverURL)
		if err := store.SetAPIKey(host, apiKey); err != nil {
			return fmt.Errorf("store API key: %w", err)
		}
		return rememberServer(cmd.OutOrStdout(), serverURL, host)
	}

	return fmt.Errorf("authorization timed out")
}

// rememberServer records serverURL as the default once its key is stored, so
// subsequent commands — and every app-launched `codastre serve`, which sees no
// shell env — talk to it. A failed write is an error, not a warning: without
// it those commands silently target the hosted server and report "no API key".
func rememberServer(out io.Writer, serverURL, host string) error {
	fmt.Fprintf(out, "Logged in. API key stored for %s\n", host)
	if err := config.SetServerURL(serverURL); err != nil {
		return fmt.Errorf("signed in, but %s was not saved as the default server, "+
			"so `codastre serve` and other commands will not find this key: %w", serverURL, configDirError(err))
	}
	fmt.Fprintf(out, "Server %s saved as default; other commands no longer need --server.\n", serverURL)
	// Auth alone gives searchable results without source; the checkout
	// registry is what makes them show code. Say so while the user is
	// still in setup mode.
	hintCheckouts(out)
	return nil
}

// pollToken polls the token endpoint once. Returns (apiKey, done, extraDelay, err).
func pollToken(serverURL, deviceCode string) (string, bool, time.Duration, error) {
	u := serverURL + "/v1/auth/device/token?device_code=" + url.QueryEscape(deviceCode)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return "", false, 0, fmt.Errorf("poll token: %w", err)
	}
	clientheader.Stamp(req, clientheader.Value())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", false, 0, fmt.Errorf("poll token: %w", err)
	}
	defer resp.Body.Close()

	var tr tokenResp
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return "", false, 0, fmt.Errorf("decode token response: %w", err)
	}

	// RFC 8628: error field is present on 4xx responses.
	// Guard on status code first so an empty "error" field never appears done.
	if resp.StatusCode >= 400 {
		switch tr.Error {
		case "authorization_pending", "":
			return "", false, 0, nil
		case "slow_down":
			return "", false, 5 * time.Second, nil
		default:
			return "", false, 0, fmt.Errorf("token error: %s", tr.Error)
		}
	}

	if tr.APIKey == "" {
		return "", false, 0, fmt.Errorf("token response missing api_key")
	}
	return tr.APIKey, true, 0, nil
}

// extractHost returns the host (and port if non-standard) from a URL string.
func extractHost(serverURL string) string {
	u, err := url.Parse(serverURL)
	if err != nil {
		return serverURL
	}
	return u.Host
}
