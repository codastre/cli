package instructions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/codastre/cli/internal/mcpconfig"
)

type Result struct {
	Path            string
	PreviousVersion int
	AlreadyCurrent  bool
}

func Write(path string) (Result, error) {
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Result{}, fmt.Errorf("read %s: %w", path, err)
	}
	result := Result{Path: path, PreviousVersion: InstalledVersion(string(current))}
	updated := With(string(current))
	if updated == string(current) {
		result.AlreadyCurrent = true
		return result, nil
	}
	target, mode := mcpconfig.WriteTarget(path)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return result, fmt.Errorf("create %s: %w", filepath.Dir(target), err)
	}
	return result, mcpconfig.WriteFileAtomically(target, []byte(updated), mode)
}

func Remove(path string) error {
	current, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	updated := Without(string(current))
	if updated == string(current) {
		return nil
	}
	if strings.TrimSpace(updated) == "" {
		return removeFileAndEmptyParent(path)
	}
	if _, err := mcpconfig.BackupFile(path); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(updated), 0o644)
}

func removeFileAndEmptyParent(path string) error {
	if err := os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(path))
	return nil
}
