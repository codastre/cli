package cmd

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	piServerDescription = "Codastre: hybrid code search (QUERY), relationship graph (GRAPH), " +
		"repo routing (CORPUS_SEARCH) and cross-repo contracts (CONTRACTS) over every indexed repo"
	piSkillPrefix = "codastre-"
)

var piContextFileCandidates = []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"}

var piLookPath = func() (string, error) { return exec.LookPath("pi") }

var gitCloneShallow = func(ctx context.Context, repoURL, dir string) error {
	return exec.CommandContext(ctx, "git", "clone", "--depth", "1", "--quiet", repoURL, dir).Run()
}

func connectPi(cmd *cobra.Command, name, serverURL string) error {
	out := cmd.OutOrStdout()
	agentDir, instructionsFile, err := piInstallLocation()
	if err != nil {
		return err
	}

	mcpPath := filepath.Join(agentDir, "mcp.json")
	existed, err := writePiMCPEntry(mcpPath, name, piEntry(cmd, serverURL))
	if err != nil {
		return err
	}
	verb := "Wrote"
	if existed {
		verb = "Updated"
	}
	fmt.Fprintf(out, "%s MCP server %q → %s\n", verb, name, mcpPath)

	if !connectNoInstructions {
		result, err := writeInstructions(instructionsFile)
		if err != nil {
			return err
		}
		printInstructionsResult(out, result)
	}

	if connectNoPlugin {
		fmt.Fprintln(out, "Skipped the Codastre skills (--no-plugin).")
		printPiNextSteps(out)
		return nil
	}
	installCodastreSkills(cmd, filepath.Join(agentDir, "skills"), serverURL)
	printPiNextSteps(out)
	return nil
}

func piInstallLocation() (agentDir, instructionsFile string, err error) {
	folder, err := installFolder()
	if err != nil {
		return "", "", err
	}
	if folder != "" {
		return filepath.Join(folder, piFolderAgentDir), filepath.Join(folder, piFolderInstructions), nil
	}
	if agentDir, err = piAgentDir(); err != nil {
		return "", "", err
	}
	return agentDir, piContextFilePath(agentDir), nil
}

func piAgentDir() (string, error) {
	if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
		return expandHome(dir), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".pi", "agent"), nil
}

func piEntry(cmd *cobra.Command, serverURL string) map[string]any {
	return map[string]any{
		"command":     codastreBinary(),
		"args":        serveArgs(serverURL),
		"env":         map[string]string{"CODASTRE_CLIENT": "pi/" + piVersion(cmd)},
		"exposure":    "direct",
		"description": piServerDescription,
	}
}

func piVersion(cmd *cobra.Command) string {
	bin, err := piLookPath()
	if err != nil {
		return "unknown"
	}
	ctx, cancel := context.WithTimeout(cmdContext(cmd), 5*time.Second)
	defer cancel()
	output, err := commandRunner(ctx, bin, "--version")
	version := strings.TrimSpace(string(output))
	if err != nil || version == "" || strings.ContainsAny(version, " \n") {
		return "unknown"
	}
	return version
}

func writePiMCPEntry(path, name string, entry map[string]any) (existed bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	data, err := readJSONFile(path)
	if err != nil {
		return false, err
	}
	servers, _ := data["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	_, existed = servers[name]
	servers[name] = entry
	data["mcpServers"] = servers
	return existed, writeJSONFile(path, data)
}

func piContextFilePath(agentDir string) string {
	for _, candidate := range piContextFileCandidates {
		path := filepath.Join(agentDir, candidate)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return filepath.Join(agentDir, "AGENTS.md")
}

func writeFileAtomically(path string, content []byte, perm os.FileMode) error {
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

func installCodastreSkills(cmd *cobra.Command, skillsDir, serverURL string) {
	out := cmd.OutOrStdout()
	src := resolveIntegrationsSource(discoverWithTimeout(cmd, serverURL))
	checkout, err := os.MkdirTemp("", "codastre-integrations-*")
	if err != nil {
		fmt.Fprintf(out, "warning: skipped the Codastre skills: %v\n", err)
		return
	}
	defer os.RemoveAll(checkout)

	ctx, cancel := context.WithTimeout(cmdContext(cmd), pluginInstallTimeout)
	defer cancel()
	if err := gitCloneShallow(ctx, gitCloneURL(src.Source), checkout); err != nil {
		fmt.Fprintf(out, "warning: could not clone %s (%v) — skipped the Codastre skills.\n"+
			"  Copy the codastre-* skill folders from %s into %s yourself.\n", src.Label, err, src.URL, skillsDir)
		return
	}

	installed := 0
	for _, skill := range findCodastreSkills(checkout) {
		if err := replaceSkill(skill, filepath.Join(skillsDir, filepath.Base(skill))); err != nil {
			fmt.Fprintf(out, "warning: could not install skill %s: %v\n", filepath.Base(skill), err)
			continue
		}
		installed++
	}
	fmt.Fprintf(out, "Installed %s from %s → %s\n", countLabel(installed, "Codastre skill"), src.Label, skillsDir)
}

func replaceSkill(source, destination string) error {
	if err := os.RemoveAll(destination); err != nil {
		return err
	}
	return copyDir(source, destination)
}

func gitCloneURL(source string) string {
	if strings.Contains(source, "://") || strings.HasPrefix(source, "git@") {
		return source
	}
	return "https://github.com/" + source + ".git"
}

func findCodastreSkills(root string) []string {
	var skills []string
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return nil
		}
		if entry.Name() == ".git" {
			return filepath.SkipDir
		}
		isSkill := strings.HasPrefix(entry.Name(), piSkillPrefix) && fileExists(filepath.Join(path, "SKILL.md"))
		if isSkill {
			skills = append(skills, path)
			return filepath.SkipDir
		}
		return nil
	})
	return skills
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func copyDir(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(source, destination string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func printPiNextSteps(out io.Writer) {
	fmt.Fprintln(out, "\nRestart pi (or run /reload in a session), then check with `pi mcp list`.")
	fmt.Fprintln(out, "Undo: `pi mcp remove codastre`, delete the codastre:begin/end block and the codastre-* skills.")
}
