package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/codastre/cli/internal/checkouts"
	"github.com/tailscale/hujson"
)

var setupReposToScan = reposToScanForMCPConfigs

func setupStaleMCPConfigs(p *prompter) {
	files := globalMCPConfigFiles()
	for _, repo := range setupReposToScan() {
		files = append(files, repoMCPConfigFiles(repo)...)
	}
	stale := staleCodastreMCPEntries(files)
	if len(stale) == 0 {
		fmt.Fprintln(p.out, p.style.ok("no leftover Codastre MCP configs"))
		return
	}

	fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("found %s that agents would pick up instead of this setup:",
		countLabel(len(stale), "leftover Codastre MCP config"))))
	for _, entry := range stale {
		fmt.Fprintf(p.out, "    • %s  %s\n", entry.location(), p.style.dim(fmt.Sprintf("%q %s", entry.name, entry.problem())))
	}

	if p.yes {
		fmt.Fprintln(p.out, p.style.dim("--yes doesn't edit these files. Remove those entries yourself."))
		return
	}

	for _, entry := range stale {
		remove := p.chooseYes(fmt.Sprintf("Remove %q from %s?", entry.name, entry.location()),
			option{label: "Yes, remove it", hint: "a backup of the file is kept next to it"},
			option{label: "No, keep it"})
		if !remove {
			continue
		}
		backup, err := removeCodastreMCPEntry(entry)
		if err != nil {
			fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("could not edit %s: %v", displayPath(entry.file.path), err)))
			continue
		}
		fmt.Fprintln(p.out, p.style.ok(fmt.Sprintf("removed %q", entry.name)+p.style.dim(" — backup: "+displayPath(backup))))
	}
}

func reposToScanForMCPConfigs() []string {
	var repos []string
	for _, dir := range checkouts.All() {
		repos = append(repos, dir)
	}
	for _, folder := range candidateRepoFolders() {
		repos = append(repos, dirsWithGitMetadata(folder, checkoutScanDepth)...)
	}
	return repos
}

func dirsWithGitMetadata(dir string, depth int) []string {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return []string{dir}
	}
	if depth < 1 {
		return nil
	}
	children, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var repos []string
	for _, child := range children {
		if child.IsDir() && !skipDirs[child.Name()] && !strings.HasPrefix(child.Name(), ".") {
			repos = append(repos, dirsWithGitMetadata(filepath.Join(dir, child.Name()), depth-1)...)
		}
	}
	return repos
}

func removeCodastreMCPEntry(entry codastreMCPEntry) (backup string, err error) {
	info, err := os.Stat(entry.file.path)
	if err != nil {
		return "", err
	}
	content, err := os.ReadFile(entry.file.path)
	if err != nil {
		return "", err
	}
	updated, err := contentWithoutEntry(entry, content)
	if err != nil {
		return "", err
	}
	if backup, err = backupConfigFile(entry.file.path); err != nil {
		return "", err
	}
	return backup, os.WriteFile(entry.file.path, updated, info.Mode().Perm())
}

func contentWithoutEntry(entry codastreMCPEntry, content []byte) ([]byte, error) {
	if entry.file.format == tomlMCPConfig {
		return []byte(withoutCodexServer(string(content), entry.name)), nil
	}
	value, err := hujson.Parse(content)
	if err != nil {
		return nil, err
	}
	removal, err := json.Marshal([]map[string]string{{
		"op":   "remove",
		"path": jsonPointer(append(append([]string{}, entry.tablePointer...), entry.name)),
	}})
	if err != nil {
		return nil, err
	}
	if err := value.Patch(removal); err != nil {
		return nil, err
	}
	return value.Pack(), nil
}

func jsonPointer(segments []string) string {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	var pointer strings.Builder
	for _, segment := range segments {
		pointer.WriteString("/" + escape.Replace(segment))
	}
	return pointer.String()
}
