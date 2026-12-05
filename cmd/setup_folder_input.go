package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/term"
)

const (
	keyTab        = "\t"
	keyEnter      = "\r"
	keyNewline    = "\n"
	keyBackspace  = "\x7f"
	keyCtrlH      = "\x08"
	keyCtrlU      = "\x15"
	shownMatchCap = 8
)

func (p *prompter) askFolderPath(question, def string) string {
	if p.yes {
		return def
	}
	if p.terminal == nil || !term.IsTerminal(int(p.terminal.Fd())) {
		return p.ask(question, def)
	}
	fd := int(p.terminal.Fd())
	saved, err := term.MakeRaw(fd)
	if err != nil {
		return p.ask(question, def)
	}
	defer term.Restore(fd, saved)

	p.blankLine()
	defer p.blankLine()
	edit := folderEdit{input: def}
	drawn := 0
	key := make([]byte, 64)
	for {
		drawn = p.drawFolderInput(question, edit.input, edit.matches, drawn)
		n, err := p.terminal.Read(key)
		if err != nil {
			return ""
		}
		switch edit.press(string(key[:n])) {
		case folderConfirmed:
			p.eraseFolderInput(drawn)
			fmt.Fprintf(p.screen, "%s%s %s\r\n", stepIndent, question, p.style.bold(edit.input))
			p.answered()
			return strings.TrimSpace(edit.input)
		case folderSkipped:
			p.eraseFolderInput(drawn)
			fmt.Fprintf(p.screen, "%s%s %s\r\n", stepIndent, question, p.style.dim("skipped"))
			p.answered()
			return ""
		case folderInterrupted:
			term.Restore(fd, saved)
			fmt.Fprintln(p.screen)
			os.Exit(130)
		}
	}
}

type folderEditOutcome int

const (
	folderEditing folderEditOutcome = iota
	folderConfirmed
	folderSkipped
	folderInterrupted
)

type folderEdit struct {
	input   string
	matches []string
}

func (e *folderEdit) press(keys string) folderEditOutcome {
	if keys == keyEscape {
		return folderSkipped
	}
	if strings.HasPrefix(keys, "\x1b") {
		return folderEditing
	}
	for _, r := range keys {
		switch key := string(r); key {
		case keyEnter, keyNewline:
			return folderConfirmed
		case keyCtrlC:
			return folderInterrupted
		case keyTab:
			e.input, e.matches = completeFolder(e.input)
		case keyBackspace, keyCtrlH:
			e.input, e.matches = dropLastRune(e.input), nil
		case keyCtrlU:
			e.input, e.matches = "", nil
		default:
			e.input, e.matches = e.input+printable(key), nil
		}
	}
	return folderEditing
}

func (p *prompter) drawFolderInput(question, input string, matches []string, previouslyDrawn int) int {
	p.eraseFolderInput(previouslyDrawn)
	lines := 1
	if len(matches) > 1 {
		shown := matches
		if len(shown) > shownMatchCap {
			shown = append(append([]string{}, shown[:shownMatchCap]...), fmt.Sprintf("… +%d more", len(matches)-shownMatchCap))
		}
		fmt.Fprintf(p.screen, "%s  %s\r\n", stepIndent, p.style.dim(strings.Join(shown, "   ")))
		lines++
	}
	fmt.Fprintf(p.screen, "%s%s %s %s", stepIndent, question, p.style.dim("(Tab completes, Enter confirms, Esc skips)"), input)
	return lines
}

func (p *prompter) eraseFolderInput(drawn int) {
	if drawn == 0 {
		return
	}
	fmt.Fprint(p.screen, "\r\x1b[2K")
	for i := 1; i < drawn; i++ {
		fmt.Fprint(p.screen, "\x1b[1A\r\x1b[2K")
	}
}

func completeFolder(input string) (completed string, matches []string) {
	typedDir, prefix := input, ""
	if input != "" && !strings.HasSuffix(input, "/") {
		typedDir, prefix = filepath.Dir(input), filepath.Base(input)
		if typedDir == "." && !strings.HasPrefix(input, ".") {
			typedDir = ""
		}
		if input == "~" {
			return "~/", nil
		}
	}
	dir := expandHome(typedDir)
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return input, nil
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")) {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.IsDir() {
			matches = append(matches, name)
		}
	}
	sort.Strings(matches)
	if len(matches) == 0 {
		return input, nil
	}
	base := typedDir
	if base != "" && !strings.HasSuffix(base, "/") {
		base += "/"
	}
	if len(matches) == 1 {
		return base + matches[0] + "/", nil
	}
	return base + commonPrefix(matches), matches
}

func commonPrefix(names []string) string {
	prefix := names[0]
	for _, name := range names[1:] {
		for !strings.HasPrefix(name, prefix) {
			prefix = prefix[:len(prefix)-1]
		}
	}
	return prefix
}

func dropLastRune(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	return string(runes[:len(runes)-1])
}

func printable(pressed string) string {
	var b strings.Builder
	for _, r := range pressed {
		if r >= ' ' && r != 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}
