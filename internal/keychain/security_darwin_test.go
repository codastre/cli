//go:build darwin

package keychain

import (
	"errors"
	"testing"

	"github.com/99designs/keyring"
)

func TestRealSecurityToolMigratesLegacyItem(t *testing.T) {
	if openNativeRing() == nil {
		t.Skip("no /usr/bin/security")
	}
	ring := &securityRing{run: runSecurity, service: "codastre-cli-selftest", legacyService: "codastre-legacy-selftest"}
	const host = "codastre-keychain-selftest.example.com"
	t.Cleanup(func() { _ = ring.Remove(host) })

	if _, code, err := runSecurity("", "add-generic-password", "-s", ring.legacyService, "-a", host, "-w", "sk-old"); err != nil || code != 0 {
		t.Fatalf("seed legacy item: exit %d, %v", code, err)
	}
	if _, err := ring.Get(host); !errors.Is(err, errLegacyKeychainItem) {
		t.Fatalf("Get before migration = %v; want errLegacyKeychainItem", err)
	}
	if err := ring.Set(keyring.Item{Key: host, Data: []byte(`sk-"new"\x`), Label: "codastre selftest"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := ring.Get(host)
	if err != nil || string(got.Data) != `sk-"new"\x` {
		t.Fatalf("Get after Set = %q, %v", got.Data, err)
	}
	if ok, err := ring.exists(ring.legacyService, host); err != nil || ok {
		t.Fatalf("legacy item still present after Set (exists=%v, err=%v)", ok, err)
	}
	keys, err := ring.Keys()
	if err != nil || len(keys) != 1 || keys[0] != host {
		t.Fatalf("Keys = %v, %v; want [%s]", keys, err, host)
	}
}

// Release builds are CGO_ENABLED=0 (.goreleaser.yaml), which compiles out
// keyring's cgo Keychain backend. Open must still reach the Keychain through
// /usr/bin/security instead of the unencrypted file fallback.
func TestOpenUsesKeychainWithoutCgo(t *testing.T) {
	if openNativeRing() == nil {
		t.Skip("no /usr/bin/security")
	}
	if _, isFallback, err := Open(); err != nil || isFallback {
		t.Fatalf("Open() isFallback=%v err=%v; want the Keychain", isFallback, err)
	}
}
