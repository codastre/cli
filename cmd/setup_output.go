package cmd

import (
	"io"
	"strings"
)

type droppedHint struct {
	firstLine string
	lines     int
}

var hintsSetupAlreadyCovers = []droppedHint{
	{"No local checkouts registered yet", 3},
	{"This repo (", 3},
	{"Local proxy: launch your agent from inside the repository", 2},
	{"Installing the Codastre plugin for Claude Code", 1},
	{"Installed plugin codastre@", 2},
	{"The plugin registers its own `codastre serve`", 1},
	{"Installed ", 1},
	{"Added Codastre instructions", 1},
	{"Updated Codastre instructions", 1},
	{"Codastre instructions v", 1},
	{"Wrote MCP server", 1},
	{"Updated MCP server", 1},
	{"Reloaded opencode's background service", 1},
	{"Start a new opencode session", 1},
	{"Run `opencode reload`", 1},
	{"Restart pi (or run /reload", 1},
	{"Update: re-run this command", 1},
	{"Undo: ", 1},
}

type hintFilter struct {
	w            io.Writer
	partial      string
	pendingBlank bool
	skipLines    int
}

func (f *hintFilter) Write(p []byte) (int, error) {
	f.partial += string(p)
	for {
		line, rest, complete := strings.Cut(f.partial, "\n")
		if !complete {
			break
		}
		f.partial = rest
		if err := f.handle(line); err != nil {
			return 0, err
		}
	}
	if f.partial != "" && f.skipLines == 0 && !f.startsDroppedHint(f.partial) {
		if err := f.flushBlank(); err != nil {
			return 0, err
		}
		if _, err := io.WriteString(f.w, f.partial); err != nil {
			return 0, err
		}
		f.partial = ""
	}
	return len(p), nil
}

func (f *hintFilter) handle(line string) error {
	switch {
	case f.skipLines > 0:
		f.skipLines--
		return nil
	case strings.TrimSpace(line) == "":
		if err := f.flushBlank(); err != nil {
			return err
		}
		f.pendingBlank = true
		return nil
	}
	for _, hint := range hintsSetupAlreadyCovers {
		if strings.HasPrefix(line, hint.firstLine) {
			f.pendingBlank = false
			f.skipLines = hint.lines - 1
			return nil
		}
	}
	if err := f.flushBlank(); err != nil {
		return err
	}
	_, err := io.WriteString(f.w, line+"\n")
	return err
}

func (f *hintFilter) startsDroppedHint(text string) bool {
	for _, hint := range hintsSetupAlreadyCovers {
		if strings.HasPrefix(hint.firstLine, text) || strings.HasPrefix(text, hint.firstLine) {
			return true
		}
	}
	return false
}

func (f *hintFilter) flushBlank() error {
	if !f.pendingBlank {
		return nil
	}
	f.pendingBlank = false
	_, err := io.WriteString(f.w, "\n")
	return err
}
