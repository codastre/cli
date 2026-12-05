package cmd

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	installEverywhereChoice = iota
	installOneFolderChoice
	installLaterChoice
)

const (
	keepOneFolderChoice = iota
	switchToEverywhereChoice
)

func chooseInstallScope(p *prompter, agent setupAgent) (folder string, install bool) {
	options := []option{
		{label: "Yes, install for every folder (recommended)", hint: "Codastre works wherever you start " + agent.label},
		{label: "Install for one folder only", hint: "Codastre works only in sessions started in that folder"},
		{label: "Not now", hint: fmt.Sprintf("run `codastre connect %s` later", agent.target)},
	}
	switch p.choose("Are you ok with that?", options, installEverywhereChoice) {
	case installEverywhereChoice:
		return "", true
	case installOneFolderChoice:
		return confirmOneFolderInstall(p, agent)
	default:
		return "", false
	}
}

func confirmOneFolderInstall(p *prompter, agent setupAgent) (folder string, install bool) {
	folder = askInstallFolder(p)
	if folder == "" {
		return "", true
	}
	printPlan(p, agent.label+" in "+displayPath(folder)+" only", folderInstalls[agent.target].plan(folder))
	fmt.Fprintln(p.out)
	fmt.Fprintln(p.out, p.style.caution(fmt.Sprintf("%s will get Codastre only in sessions you start in %s.", agent.label, displayPath(folder))))
	fmt.Fprintln(p.out, "    "+p.style.emphasis("Sessions started anywhere else won't have it: not other folders,"))
	fmt.Fprintln(p.out, "    "+p.style.emphasis("not its subfolders, not worktrees created outside it."))
	if tip := folderInstalls[agent.target].trustTip; tip != "" {
		fmt.Fprintln(p.out, "    "+p.style.dim(tip))
	}
	keepLabel := "Yes, only " + displayPath(folder)
	if tracked := trackedFolderInstallFiles(folder, agent.target); len(tracked) > 0 {
		fmt.Fprintln(p.out, "    "+p.style.emphasis("Its git repository already tracks files Codastre would edit:"))
		for _, path := range tracked {
			fmt.Fprintln(p.out, "      • "+path)
		}
		fmt.Fprintln(p.out, "    "+p.style.dim("The change will show up in git for you to commit or revert."))
		keepLabel += ", and edit those tracked files"
	} else if gitTracksFolder(folder) {
		fmt.Fprintln(p.out, "    "+p.style.dim("The files are new and kept out of git (.git/info/exclude): nothing to commit."))
	}
	fmt.Fprintln(p.out, "    "+p.style.dim("Re-run `codastre setup` to change this."))
	options := []option{
		{label: keepLabel},
		{label: "No, install for every folder (recommended)"},
	}
	if p.choose("Install for this folder only?", options, keepOneFolderChoice) == switchToEverywhereChoice {
		return "", true
	}
	connectEditTrackedFiles = true
	return folder, true
}

func gitTracksFolder(folder string) bool {
	_, err := gitExcludeFile(folder)
	return err == nil
}

func askInstallFolder(p *prompter) string {
	defaultFolder, _ := os.Getwd()
	answer := p.askFolderPath("Which folder?", displayPath(defaultFolder))
	if answer == "" {
		fmt.Fprintln(p.out, p.style.dim("no folder given — installing for every folder"))
		return ""
	}
	folder, err := filepath.Abs(expandHome(answer))
	if info, statErr := os.Stat(folder); err != nil || statErr != nil || !info.IsDir() {
		fmt.Fprintln(p.out, p.style.warn(answer+" is not a folder — installing for every folder"))
		return ""
	}
	return folder
}
