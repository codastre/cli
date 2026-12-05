//go:build !darwin

package keychain

import "github.com/99designs/keyring"

func openNativeRing() keyring.Keyring { return nil }
