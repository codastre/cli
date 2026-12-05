package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/codastre/cli/internal/config"
)

const folderInstallsFileName = "folder-installs.json"

func folderInstallsFile() string {
	return filepath.Join(config.Dir(), folderInstallsFileName)
}

func loadFolderInstalls() map[string][]string {
	recorded := map[string][]string{}
	content, err := os.ReadFile(folderInstallsFile())
	if err != nil {
		return recorded
	}
	_ = json.Unmarshal(content, &recorded)
	return recorded
}

func saveFolderInstalls(recorded map[string][]string) error {
	content, err := json.MarshalIndent(recorded, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(folderInstallsFile(), append(content, '\n'), 0o600)
}

func rememberFolderInstall(target, folder string) error {
	recorded := loadFolderInstalls()
	if slices.Contains(recorded[target], folder) {
		return nil
	}
	recorded[target] = append(recorded[target], folder)
	sort.Strings(recorded[target])
	return saveFolderInstalls(recorded)
}

func forgetFolderInstall(target, folder string) error {
	recorded := loadFolderInstalls()
	kept := slices.DeleteFunc(slices.Clone(recorded[target]), func(f string) bool { return f == folder })
	if len(kept) == len(recorded[target]) {
		return nil
	}
	recorded[target] = kept
	if len(kept) == 0 {
		delete(recorded, target)
	}
	return saveFolderInstalls(recorded)
}
