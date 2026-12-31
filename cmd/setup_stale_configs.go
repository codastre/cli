package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/codastre/cli/internal/checkouts"
	"github.com/codastre/cli/internal/mcpconfig"
)

var setupReposToScan = reposToScanForMCPConfigs

func setupStaleMCPConfigs(p *prompter) {
	files := globalMCPConfigFiles()
	for _, repo := range setupReposToScan() {
		files = append(files, mcpconfig.RepoFiles(repo)...)
	}
	stale := mcpConfigScanner().StaleEntries(files)
	if len(stale) == 0 {
		fmt.Fprintln(p.out, p.style.OK("no leftover Codastre MCP configs"))
		return
	}

	fmt.Fprintln(p.out, p.style.Warn(fmt.Sprintf("found %s that agents would pick up instead of this setup:",
		countLabel(len(stale), "leftover Codastre MCP config"))))
	for _, entry := range stale {
		fmt.Fprintf(p.out, "    • %s  %s\n", mcpEntryLocation(entry), p.style.Dim(fmt.Sprintf("%q %s", entry.Name, mcpEntryProblem(entry))))
	}

	if p.yes {
		fmt.Fprintln(p.out, p.style.Dim("--yes doesn't edit these files. Remove those entries yourself."))
		return
	}

	for _, entry := range stale {
		remove := p.chooseYes(fmt.Sprintf("Remove %q from %s?", entry.Name, mcpEntryLocation(entry)),
			option{label: "Yes, remove it", hint: "a backup of the file is kept next to it"},
			option{label: "No, keep it"})
		if !remove {
			continue
		}
		backup, err := mcpconfig.RemoveEntry(entry)
		if err != nil {
			fmt.Fprintln(p.out, p.style.Warn(fmt.Sprintf("could not edit %s: %v", displayPath(entry.File.Path), err)))
			continue
		}
		fmt.Fprintln(p.out, p.style.OK(fmt.Sprintf("removed %q", entry.Name)+p.style.Dim(" — backup: "+displayPath(backup))))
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
