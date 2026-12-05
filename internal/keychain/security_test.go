package keychain

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

type fakeSecurity struct {
	t                *testing.T
	secretsByItemKey map[string]string
	calls            [][]string
}

func newFakeSecurity(t *testing.T) *fakeSecurity {
	return &fakeSecurity{t: t, secretsByItemKey: map[string]string{}}
}

func itemKey(service, account string) string { return service + "\x00" + account }

func (f *fakeSecurity) put(service, account, secret string) {
	f.secretsByItemKey[itemKey(service, account)] = secret
}

func (f *fakeSecurity) run(stdin string, args ...string) ([]byte, int, error) {
	if len(args) == 1 && args[0] == "-i" {
		args = splitLikeSecurityInteractive(f.t, strings.TrimSuffix(stdin, "\n"))
	}
	f.calls = append(f.calls, args)
	opt := func(name string) string {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == name {
				return args[i+1]
			}
		}
		return ""
	}
	id := itemKey(opt("-s"), opt("-a"))
	switch args[0] {
	case "find-generic-password":
		secret, ok := f.secretsByItemKey[id]
		if !ok {
			return nil, securityExitItemNotFound, nil
		}
		if args[len(args)-1] == "-w" {
			return []byte(secret + "\n"), 0, nil
		}
		return nil, 0, nil
	case "delete-generic-password":
		if _, ok := f.secretsByItemKey[id]; !ok {
			return nil, securityExitItemNotFound, nil
		}
		delete(f.secretsByItemKey, id)
		return nil, 0, nil
	case "add-generic-password":
		f.secretsByItemKey[id] = opt("-w")
		return nil, 0, nil
	case "dump-keychain":
		var b strings.Builder
		for key := range f.secretsByItemKey {
			svc, acct, _ := strings.Cut(key, "\x00")
			fmt.Fprintf(&b, "keychain: \"/login.keychain-db\"\nversion: 512\nclass: \"genp\"\nattributes:\n"+
				"    \"acct\"<blob>=\"%s\"\n    \"svce\"<blob>=\"%s\"\n", acct, svc)
		}
		return []byte(b.String()), 0, nil
	}
	f.t.Fatalf("unexpected security call %q", args)
	return nil, 1, nil
}

func (f *fakeSecurity) readSecretFrom(service string) bool {
	for _, c := range f.calls {
		if c[0] == "find-generic-password" && c[len(c)-1] == "-w" && reflect.DeepEqual(c[1:3], []string{"-s", service}) {
			return true
		}
	}
	return false
}

func splitLikeSecurityInteractive(t *testing.T, line string) []string {
	var args []string
	var cur strings.Builder
	inQuote, escaped, started := false, false, false
	for _, c := range line {
		switch {
		case escaped:
			cur.WriteRune(c)
			escaped = false
		case inQuote && c == '\\':
			escaped = true
		case c == '"':
			inQuote, started = !inQuote, true
		case c == ' ' && !inQuote:
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(c)
			started = true
		}
	}
	if inQuote || escaped {
		t.Fatalf("unterminated quoting in %q", line)
	}
	if started {
		args = append(args, cur.String())
	}
	return args
}

func TestSecurityRingRoundTripsAwkwardValues(t *testing.T) {
	fake := newFakeSecurity(t)
	ring := newSecurityRing(fake.run)
	for _, secret := range []string{"sk-plain", `quote'single`, `dq"x`, `back\slash`, `dollar$HOME`, "with space"} {
		if err := ring.Set(keyring.Item{Key: "codastre-api.example.com", Data: []byte(secret), Label: "l"}); err != nil {
			t.Fatalf("Set(%q): %v", secret, err)
		}
		got, err := ring.Get("codastre-api.example.com")
		if err != nil || string(got.Data) != secret {
			t.Fatalf("Get after Set(%q) = %q, %v", secret, got.Data, err)
		}
	}
}

func TestSecurityRingKeepsSecretOffTheCommandLine(t *testing.T) {
	var argv [][]string
	ring := newSecurityRing(func(stdin string, args ...string) ([]byte, int, error) {
		argv = append(argv, args)
		return nil, securityExitItemNotFound, nil
	})
	_ = ring.Set(keyring.Item{Key: "h", Data: []byte("sk-topsecret")})
	for _, a := range argv {
		if strings.Contains(strings.Join(a, " "), "sk-topsecret") {
			t.Fatalf("secret passed as an argument: %q", a)
		}
	}
}

func TestSecurityRingRejectsControlCharacters(t *testing.T) {
	ring := newSecurityRing(newFakeSecurity(t).run)
	if err := ring.Set(keyring.Item{Key: "h", Data: []byte("a\nadd-generic-password")}); err == nil {
		t.Fatal("expected a newline in the secret to be rejected")
	}
}

func TestSecurityRingNeverReadsLegacyItems(t *testing.T) {
	fake := newFakeSecurity(t)
	fake.put(legacyServiceName, "codastre-api.example.com", "sk-old")
	ring := newSecurityRing(fake.run)

	_, err := ring.Get("codastre-api.example.com")
	if !errors.Is(err, errLegacyKeychainItem) || !errors.Is(err, keyring.ErrKeyNotFound) {
		t.Fatalf("Get = %v; want errLegacyKeychainItem matching ErrKeyNotFound", err)
	}
	if fake.readSecretFrom(legacyServiceName) {
		t.Fatal("read the legacy secret, which shows the macOS password prompt")
	}
}

func TestSecurityRingSetReplacesLegacyItem(t *testing.T) {
	fake := newFakeSecurity(t)
	fake.put(legacyServiceName, "codastre-api.example.com", "sk-old")
	ring := newSecurityRing(fake.run)

	if err := ring.Set(keyring.Item{Key: "codastre-api.example.com", Data: []byte("sk-new")}); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.secretsByItemKey[itemKey(legacyServiceName, "codastre-api.example.com")]; ok {
		t.Fatal("legacy item left behind after Set")
	}
	got, err := ring.Get("codastre-api.example.com")
	if err != nil || string(got.Data) != "sk-new" {
		t.Fatalf("Get = %q, %v; want sk-new", got.Data, err)
	}
}

func TestSecurityRingRemoveCoversBothServices(t *testing.T) {
	fake := newFakeSecurity(t)
	fake.put(securityServiceName, "a", "1")
	fake.put(legacyServiceName, "b", "2")
	ring := newSecurityRing(fake.run)

	for _, key := range []string{"a", "b"} {
		if err := ring.Remove(key); err != nil {
			t.Fatalf("Remove(%s): %v", key, err)
		}
	}
	if err := ring.Remove("a"); err != keyring.ErrKeyNotFound {
		t.Fatalf("second Remove = %v; want ErrKeyNotFound", err)
	}
	if len(fake.secretsByItemKey) != 0 {
		t.Fatalf("items left: %v", fake.secretsByItemKey)
	}
}

func TestSecurityRingKeysListsBothServicesOnly(t *testing.T) {
	fake := newFakeSecurity(t)
	fake.put(securityServiceName, "new.example.com", "1")
	fake.put(legacyServiceName, "old.example.com", "2")
	fake.put(legacyServiceName, "new.example.com", "3")
	fake.put("someone-else", "other.example.com", "4")

	keys, err := newSecurityRing(fake.run).Keys()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"new.example.com", "old.example.com"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("Keys = %v, want %v", keys, want)
	}
}

func TestParseDumpAccountsSkipsOtherClassesAndHexBlobs(t *testing.T) {
	dump := `keychain: "/login.keychain-db"
class: "genp"
attributes:
    "acct"<blob>="codastre-api.example.com"
    "svce"<blob>="codastre-cli"
keychain: "/login.keychain-db"
class: "inet"
attributes:
    "acct"<blob>="inet.example.com"
    "svce"<blob>="codastre-cli"
keychain: "/login.keychain-db"
class: "genp"
attributes:
    "acct"<blob>=0x00FF  "\000\377"
    "svce"<blob>="codastre-cli"
`
	got := parseDumpAccounts([]byte(dump), "codastre-cli")
	if want := []string{"codastre-api.example.com"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("parseDumpAccounts = %v, want %v", got, want)
	}
}

func TestStoreKeepsLegacyErrorWhenLeftoverStoreMisses(t *testing.T) {
	fake := newFakeSecurity(t)
	fake.put(legacyServiceName, "codastre-api.example.com", "sk-old")
	leftover, err := openFileRing(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{ring: newSecurityRing(fake.run), leftoverFileStore: leftover}

	if _, err := s.GetAPIKey("codastre-api.example.com"); !errors.Is(err, errLegacyKeychainItem) {
		t.Fatalf("GetAPIKey = %v; want errLegacyKeychainItem", err)
	}
}
