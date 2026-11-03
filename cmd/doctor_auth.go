package cmd

import (
	"fmt"
	"strings"
)

// apiKeyStore is the slice of the keychain the auth check reads.
type apiKeyStore interface {
	GetAPIKey(serverHost string) (string, error)
	APIKeyHosts() ([]string, error)
}

// authFinding checks the key stored for serverURL's host. source says why that
// server was picked (see serverSource): a missing key most often means the
// wrong server was resolved, not that the user never logged in, so the finding
// names the host it checked and any hosts that do have a key.
func authFinding(serverURL, source string, serverOK bool, store apiKeyStore) (finding, string) {
	host := extractHost(serverURL)
	apiKey, err := store.GetAPIKey(host)
	if err != nil {
		return finding{label: "auth", ok: false, detail: missingKeyDetail(host, source, store)}, ""
	}
	if !serverOK {
		return finding{label: "auth", ok: false, detail: "skipped (server unreachable)"}, apiKey
	}
	ok, detail := checkAuth(serverURL, apiKey)
	return finding{label: "auth", ok: ok, detail: detail}, apiKey
}

func missingKeyDetail(host, source string, store apiKeyStore) string {
	detail := fmt.Sprintf("no API key for %s (%s)", host, source)
	others, _ := store.APIKeyHosts()
	others = without(others, host)
	if len(others) == 0 {
		return detail + " — run `codastre login`"
	}
	return fmt.Sprintf("%s; keys are stored for %s — run `codastre login --server https://%s`, "+
		"or make ~/.config/codastre writable so the server you logged in to is remembered",
		detail, strings.Join(others, ", "), others[0])
}

func without(items []string, drop string) []string {
	var kept []string
	for _, item := range items {
		if item != drop {
			kept = append(kept, item)
		}
	}
	return kept
}
