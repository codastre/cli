package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/codastre/cli/internal/checkouts"
	"github.com/spf13/cobra"
)

var commonRepoFolders = []string{"code", "src", "dev", "Dev", "Developer", "projects", "workspace", "repos", "git"}

type repoFolder struct {
	dir   string
	repos int
}

func setupCheckouts(cmd *cobra.Command, p *prompter) error {
	if n := len(checkouts.All()); n > 0 {
		fmt.Fprintln(p.out, p.style.ok(countLabel(n, "registered checkout")+p.style.dim(" — add more with `codastre checkout scan <folder>`")))
		return nil
	}

	fmt.Fprintln(p.out, p.style.dim("Codastre's server sends file and line locations, never code. If you have the repo"))
	fmt.Fprintln(p.out, p.style.dim("cloned here, the CLI adds the code to each result, so your agent saves a step."))
	fmt.Fprintln(p.out)

	folders := foldersWithRepos(candidateRepoFolders())
	options := make([]option, 0, len(folders)+2)
	for _, folder := range folders {
		options = append(options, option{label: displayPath(folder.dir), hint: countLabel(folder.repos, "repo")})
	}
	anotherFolder := len(options)
	options = append(options, option{label: "Another folder…"})
	skip := len(options)
	options = append(options, option{label: "Skip", hint: "results will have no code"})

	preselected := anotherFolder
	if len(folders) > 0 {
		preselected = 0
	}

	switch chosen := p.choose("Where do you keep your repos?", options, preselected); chosen {
	case noChoice, skip:
		fmt.Fprintln(p.out, p.style.warn("skipped — run `codastre checkout scan <folder>` later to get code in results"))
		return nil
	case anotherFolder:
		root := p.ask("Folder where you keep your repos", "~")
		if root == "" {
			fmt.Fprintln(p.out, p.style.warn("skipped — run `codastre checkout scan <folder>` later to get code in results"))
			return nil
		}
		return runCheckoutScan(cmd, []string{root})
	default:
		if err := runCheckoutScan(cmd, []string{folders[chosen].dir}); err != nil {
			return err
		}
		fmt.Fprintln(p.out, p.style.dim("Keep these clones up to date (git pull) so the code matches the index."))
		return nil
	}
}

func candidateRepoFolders() []string {
	var candidates []string
	if root, err := scanRoot(nil); err == nil {
		candidates = append(candidates, root)
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, name := range commonRepoFolders {
			candidates = append(candidates, filepath.Join(home, name))
		}
	}
	return candidates
}

func foldersWithRepos(candidates []string) []repoFolder {
	seen := map[string]bool{}
	var folders []repoFolder
	for _, dir := range candidates {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil || seen[resolved] {
			continue
		}
		seen[resolved] = true
		if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
			continue
		}
		if repos := len(findRepos(resolved, checkoutScanDepth)); repos > 0 {
			folders = append(folders, repoFolder{dir: dir, repos: repos})
		}
	}
	sort.SliceStable(folders, func(i, j int) bool { return folders[i].repos > folders[j].repos })
	return folders
}
