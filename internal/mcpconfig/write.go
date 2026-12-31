package mcpconfig

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const newFileMode fs.FileMode = 0o644

func WriteTarget(path string) (string, fs.FileMode) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path, newFileMode
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return resolved, newFileMode
	}
	return resolved, info.Mode().Perm()
}

func WriteFileAtomically(path string, content []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return os.Rename(tmp.Name(), path)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
