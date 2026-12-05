//go:build darwin

package keychain

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/99designs/keyring"
)

func openNativeRing() keyring.Keyring {
	if _, err := os.Stat(securityPath); err != nil {
		return nil
	}
	return newSecurityRing(runSecurity)
}

func runSecurity(stdin string, args ...string) ([]byte, int, error) {
	cmd := exec.Command(securityPath, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.Bytes(), exitErr.ExitCode(), nil
	}
	if err != nil {
		return nil, 0, err
	}
	return stdout.Bytes(), 0, nil
}
