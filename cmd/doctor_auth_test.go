package cmd

import (
	"errors"
	"strings"
	"testing"
)

type fakeKeyStore struct{ keys map[string]string }

func (f fakeKeyStore) GetAPIKey(host string) (string, error) {
	if k, ok := f.keys[host]; ok {
		return k, nil
	}
	return "", errors.New("The specified item could not be found in the keyring")
}

func (f fakeKeyStore) APIKeyHosts() ([]string, error) {
	var hosts []string
	for h := range f.keys {
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func TestAuthFindingNamesTheCheckedHostAndTheOnesWithKeys(t *testing.T) {
	store := fakeKeyStore{keys: map[string]string{"codastre-api.example.com": "sk"}}
	f, key := authFinding("https://api.codastre.com", "the default — no server configured", true, store)
	if f.ok || key != "" {
		t.Fatalf("want a failed finding without a key, got %+v %q", f, key)
	}
	for _, want := range []string{"no API key for api.codastre.com (the default — no server configured)",
		"keys are stored for codastre-api.example.com",
		"codastre login --server https://codastre-api.example.com"} {
		if !strings.Contains(f.detail, want) {
			t.Errorf("detail is missing %q:\n%s", want, f.detail)
		}
	}
}

func TestAuthFindingWithNoKeysAnywhere(t *testing.T) {
	f, _ := authFinding("https://api.codastre.com", "from --server", true, fakeKeyStore{})
	if want := "no API key for api.codastre.com (from --server) — run `codastre login`"; f.detail != want {
		t.Fatalf("detail = %q, want %q", f.detail, want)
	}
}
