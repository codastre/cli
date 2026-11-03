package config

import (
	"os"
	"path/filepath"
)

// Dir returns the CLI config root (~/.config/codastre), or "" when the home dir
// can't be resolved. The keychain fallback, the checkouts registry and the
// setup logs all live under it, so a Dir that cannot be written breaks more
// than the server URL.
func Dir() string {
	p := file()
	if p == "" {
		return ""
	}
	return filepath.Dir(p)
}

// CheckWritable creates Dir if needed and writes then removes a probe file in
// it. It returns the first error, which names the path that failed. A missing
// home dir is not an error here: every writer already treats it as "nothing to
// persist".
func CheckWritable() error {
	dir := Dir()
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".write-check-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	return os.Remove(name)
}
