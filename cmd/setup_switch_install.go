package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

type installSwitch struct {
	removeEveryFolder bool
	removeFolders     []string
}

func chooseInstallSwitch(p *prompter, agent setupAgent, folder string) installSwitch {
	existing := detectInstalls(agent.target)
	if folder != "" && existing.everyFolder {
		return installSwitch{removeEveryFolder: confirmRemoveEveryFolder(p, agent, folder)}
	}
	if folder == "" && len(existing.folders) > 0 {
		if confirmRemoveFolders(p, agent, existing.folders) {
			return installSwitch{removeFolders: existing.folders}
		}
	}
	return installSwitch{}
}

func confirmRemoveEveryFolder(p *prompter, agent setupAgent, folder string) bool {
	fmt.Fprintln(p.out, p.style.caution(fmt.Sprintf("Codastre is already installed for every folder for %s.", agent.label)))
	fmt.Fprintln(p.out, "    "+p.style.emphasis("Keeping it means sessions started anywhere still get Codastre."))
	if p.yes {
		fmt.Fprintln(p.out, "    "+p.style.dim("--yes keeps it; re-run `codastre setup` without --yes to remove it."))
		return false
	}
	return p.chooseYes(fmt.Sprintf("Remove it, so only %s gets Codastre?", displayPath(folder)),
		option{label: "Yes, remove the every-folder install", hint: "a backup of each file is kept"},
		option{label: "No, keep both"})
}

func confirmRemoveFolders(p *prompter, agent setupAgent, folders []string) bool {
	fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("Codastre is also installed for %s in %s:", agent.label, countLabel(len(folders), "folder"))))
	for _, folder := range folders {
		fmt.Fprintln(p.out, "    • "+displayPath(folder))
	}
	if p.yes {
		fmt.Fprintln(p.out, p.style.dim("  --yes keeps them; they are harmless but repeat the instructions there."))
		return false
	}
	question := "Remove them, now that every folder gets Codastre?"
	if len(folders) == 1 {
		question = "Remove it, now that every folder gets Codastre?"
	}
	return p.chooseYes(question,
		option{label: "Yes, remove", hint: "otherwise the instructions load twice there"},
		option{label: "No, keep"})
}

func (s installSwitch) apply(cmd *cobra.Command, p *prompter, agent setupAgent) {
	if s.removeEveryFolder {
		reportRemoval(p, "the every-folder install", removeEveryFolderInstall(cmd, agent.target))
	}
	for _, folder := range s.removeFolders {
		reportRemoval(p, "the install in "+displayPath(folder), removeFolderInstall(cmd, agent.target, folder))
	}
}

func reportRemoval(p *prompter, what string, err error) {
	if err != nil {
		fmt.Fprintln(p.out, p.style.warn(fmt.Sprintf("could not fully remove %s: %v", what, err)))
		return
	}
	fmt.Fprintln(p.out, p.style.ok("removed "+what))
}
