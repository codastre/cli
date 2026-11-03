package keychain

import (
	"reflect"
	"testing"
)

func TestAPIKeyHostsListsHostsButNotMaskKeys(t *testing.T) {
	ring, err := openFileRing(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{ring: ring, isFallback: true}
	for _, host := range []string{"codastre-api.example.com", "api.codastre.com"} {
		if err := s.SetAPIKey(host, "sk"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetMaskKey("codastre-api.example.com", "repo-1", 1, []byte{1, 2}); err != nil {
		t.Fatal(err)
	}

	hosts, err := s.APIKeyHosts()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"api.codastre.com", "codastre-api.example.com"}; !reflect.DeepEqual(hosts, want) {
		t.Fatalf("APIKeyHosts = %v, want %v", hosts, want)
	}
}
