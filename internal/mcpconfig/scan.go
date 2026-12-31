package mcpconfig

import (
	"os"
	"path/filepath"
)

type Scanner struct {
	BinaryName        string
	LookPath          func(file string) (string, error)
	CurrentExecutable func() (string, error)
}

func (s Scanner) StaleEntries(files []File) []Entry {
	var stale []Entry
	seen := map[string]bool{}
	for _, file := range files {
		if seen[file.Path] {
			continue
		}
		seen[file.Path] = true
		for _, entry := range s.Entries(file) {
			if entry.Stale() {
				stale = append(stale, entry)
			}
		}
	}
	return stale
}

func (s Scanner) TopLevelEntries(file File) []Entry {
	var entries []Entry
	for _, entry := range s.Entries(file) {
		if !entry.InClaudeProject() {
			entries = append(entries, entry)
		}
	}
	return entries
}

func (s Scanner) Entries(file File) []Entry {
	content, err := os.ReadFile(file.Path)
	if err != nil {
		return nil
	}
	entries := codastreServers(file, content, s.BinaryName)
	for i := range entries {
		command := entries[i].Command
		entries[i].CommandMissing = command != "" && s.commandIsMissing(command)
		entries[i].RunsThisBinary = s.commandRunsThisBinary(command)
	}
	return entries
}

func (s Scanner) commandIsMissing(command string) bool {
	if filepath.IsAbs(command) {
		_, err := os.Stat(command)
		return err != nil
	}
	_, err := s.LookPath(command)
	return err != nil
}

func (s Scanner) commandRunsThisBinary(command string) bool {
	if command == "" {
		return false
	}
	current, err := s.CurrentExecutable()
	if err != nil {
		return false
	}
	if !filepath.IsAbs(command) {
		if command, err = s.LookPath(command); err != nil {
			return false
		}
	}
	resolved, err := filepath.EvalSymlinks(command)
	return err == nil && resolved == current
}
