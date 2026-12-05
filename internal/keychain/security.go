package keychain

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/99designs/keyring"
)

// Items written through Apple's security tool trust it, not this ad-hoc build's cdhash, so updates don't prompt.
const (
	securityServiceName = "codastre-cli"
	legacyServiceName   = serviceName
	securityPath        = "/usr/bin/security"

	securityExitItemNotFound = 44
)

var errLegacyKeychainItem = errors.New(
	"stored by an older codastre version, whose keychain entries macOS only releases after a password prompt; " +
		"run `codastre login` once to store it again")

type legacyItemError struct{}

func (legacyItemError) Error() string { return errLegacyKeychainItem.Error() }

func (legacyItemError) Is(target error) bool {
	return target == errLegacyKeychainItem || target == keyring.ErrKeyNotFound
}

type securityRunner func(stdin string, args ...string) (stdout []byte, exitCode int, err error)

type securityRing struct {
	run           securityRunner
	service       string
	legacyService string
}

var _ keyring.Keyring = (*securityRing)(nil)

func newSecurityRing(run securityRunner) *securityRing {
	return &securityRing{run: run, service: securityServiceName, legacyService: legacyServiceName}
}

func (r *securityRing) Get(key string) (keyring.Item, error) {
	out, code, err := r.run("", "find-generic-password", "-s", r.service, "-a", key, "-w")
	if err != nil {
		return keyring.Item{}, err
	}
	if code == 0 {
		return keyring.Item{Key: key, Data: bytes.TrimSuffix(out, []byte("\n"))}, nil
	}
	if code != securityExitItemNotFound {
		return keyring.Item{}, fmt.Errorf("keychain read failed (security exit %d)", code)
	}
	return keyring.Item{}, r.missingItemError(key)
}

// Reading a legacy item would prompt for the login password, so it is only probed by metadata.
func (r *securityRing) missingItemError(key string) error {
	legacyExists, err := r.exists(r.legacyService, key)
	if err != nil {
		return err
	}
	if legacyExists {
		return legacyItemError{}
	}
	return keyring.ErrKeyNotFound
}

func (r *securityRing) GetMetadata(key string) (keyring.Metadata, error) {
	found, err := r.exists(r.service, key)
	if err != nil {
		return keyring.Metadata{}, err
	}
	if !found {
		return keyring.Metadata{}, keyring.ErrKeyNotFound
	}
	return keyring.Metadata{Item: &keyring.Item{Key: key}}, nil
}

func (r *securityRing) Set(item keyring.Item) error {
	for _, value := range []string{item.Key, item.Label, item.Description, string(item.Data)} {
		if err := rejectControlCharacters(value); err != nil {
			return err
		}
	}
	if _, err := r.delete(r.service, item.Key); err != nil {
		return err
	}
	if err := r.addThroughStdin(item); err != nil {
		return err
	}
	_, _ = r.delete(r.legacyService, item.Key)
	return nil
}

func (r *securityRing) addThroughStdin(item keyring.Item) error {
	commandWithSecret := fmt.Sprintf("add-generic-password -U -s %s -a %s -l %s -D %s -w %s\n",
		quoteSecurityArg(r.service), quoteSecurityArg(item.Key), quoteSecurityArg(item.Label),
		quoteSecurityArg(item.Description), quoteSecurityArg(string(item.Data)))
	_, code, err := r.run(commandWithSecret, "-i")
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("keychain write failed (security exit %d)", code)
	}
	return nil
}

func (r *securityRing) Remove(key string) error {
	removed, err := r.delete(r.service, key)
	if err != nil {
		return err
	}
	removedLegacy, err := r.delete(r.legacyService, key)
	if err != nil {
		return err
	}
	if !removed && !removedLegacy {
		return keyring.ErrKeyNotFound
	}
	return nil
}

func (r *securityRing) Keys() ([]string, error) {
	attributesOnlyDump, code, err := r.run("", "dump-keychain")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("keychain listing failed (security exit %d)", code)
	}
	return parseDumpAccounts(attributesOnlyDump, r.service, r.legacyService), nil
}

func (r *securityRing) exists(service, key string) (bool, error) {
	_, code, err := r.run("", "find-generic-password", "-s", service, "-a", key)
	return interpretPresence(code, err, "lookup")
}

func (r *securityRing) delete(service, key string) (bool, error) {
	_, code, err := r.run("", "delete-generic-password", "-s", service, "-a", key)
	return interpretPresence(code, err, "delete")
}

func interpretPresence(code int, err error, operation string) (bool, error) {
	switch {
	case err != nil:
		return false, err
	case code == 0:
		return true, nil
	case code == securityExitItemNotFound:
		return false, nil
	}
	return false, fmt.Errorf("keychain %s failed (security exit %d)", operation, code)
}

// security -i reads one command per line, and -w prints non-printable secrets as hex.
func rejectControlCharacters(value string) error {
	for _, c := range value {
		if c < 0x20 || c == 0x7f {
			return errors.New("keychain value contains a control character")
		}
	}
	return nil
}

// security -i unescapes backslashes inside double quotes and has no shell-style quote concatenation.
func quoteSecurityArg(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}

func parseDumpAccounts(dump []byte, services ...string) []string {
	wantedService := map[string]bool{}
	for _, s := range services {
		wantedService[s] = true
	}
	accounts := map[string]bool{}
	var class, service, account string
	keepCurrentItem := func() {
		if class == "genp" && wantedService[service] && account != "" {
			accounts[account] = true
		}
		class, service, account = "", "", ""
	}
	scanner := bufio.NewScanner(bytes.NewReader(dump))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "keychain: "):
			keepCurrentItem()
		case strings.HasPrefix(line, "class: "):
			class = strings.Trim(strings.TrimPrefix(line, "class: "), `"`)
		case strings.HasPrefix(line, `"svce"<blob>=`):
			service = quotedBlobValue(line)
		case strings.HasPrefix(line, `"acct"<blob>=`):
			account = quotedBlobValue(line)
		}
	}
	keepCurrentItem()
	return sortedKeys(accounts)
}

func quotedBlobValue(line string) string {
	_, value, found := strings.Cut(line, `<blob>=`)
	isQuoted := found && len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"'
	if !isQuoted {
		return ""
	}
	return value[1 : len(value)-1]
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
