package mcpconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

const backupTimeLayout = "20060102-150405"

var backupClock = time.Now

func RemoveEntry(entry Entry) (backup string, err error) {
	info, err := os.Stat(entry.File.Path)
	if err != nil {
		return "", err
	}
	content, err := os.ReadFile(entry.File.Path)
	if err != nil {
		return "", err
	}
	updated, err := withoutEntry(entry, content)
	if err != nil {
		return "", err
	}
	if backup, err = BackupFile(entry.File.Path); err != nil {
		return "", err
	}
	return backup, os.WriteFile(entry.File.Path, updated, info.Mode().Perm())
}

func BackupFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("back up %s: %w", path, err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("back up %s: %w", path, err)
	}
	backup := path + ".codastre-backup-" + backupClock().Format(backupTimeLayout)
	err = writeNewFile(backup, content, info.Mode().Perm())
	// An existing backup from this same second holds the older content, so it is the one to keep.
	if errors.Is(err, fs.ErrExist) {
		return backup, nil
	}
	if err != nil {
		return "", fmt.Errorf("back up %s: %w", path, err)
	}
	return backup, nil
}

func writeNewFile(path string, content []byte, perm fs.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := file.Write(content); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
