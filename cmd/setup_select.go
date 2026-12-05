package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

type option struct {
	label string
	hint  string
}

type selectionOutcome int

const (
	selectionIgnored selectionOutcome = iota
	selectionMoved
	selectionConfirmed
	selectionCancelled
	selectionInterrupted
)

const (
	keyUp     = "\x1b[A"
	keyDown   = "\x1b[B"
	keyEscape = "\x1b"
	keyCtrlC  = "\x03"
	noChoice  = -1
)

func (p *prompter) choose(question string, options []option, preselected int) int {
	if p.yes {
		return preselected
	}
	p.blankLine()
	defer p.blankLine()
	if p.terminal != nil && term.IsTerminal(int(p.terminal.Fd())) {
		if chosen, ok := p.chooseWithArrows(question, options, preselected); ok {
			p.answered()
			return chosen
		}
	}
	return p.chooseByNumber(question, options, preselected)
}

func (p *prompter) chooseWithArrows(question string, options []option, selected int) (int, bool) {
	fd := int(p.terminal.Fd())
	saved, err := term.MakeRaw(fd)
	if err != nil {
		return noChoice, false
	}
	defer term.Restore(fd, saved)

	fmt.Fprintf(p.screen, "%s%s %s\r\n", stepIndent, question, p.style.dim("(↑/↓ then Enter)"))
	p.drawOptions(options, selected, false)

	key := make([]byte, 8)
	for {
		n, err := p.terminal.Read(key)
		if err != nil {
			return noChoice, true
		}
		next, outcome := moveSelection(selected, len(options), string(key[:n]))
		switch outcome {
		case selectionMoved:
			selected = next
			p.drawOptions(options, selected, true)
		case selectionConfirmed:
			p.eraseLines(len(options) + 1)
			fmt.Fprintf(p.screen, "%s%s %s\r\n", stepIndent, question, p.style.bold(options[selected].label))
			return selected, true
		case selectionCancelled:
			p.eraseLines(len(options) + 1)
			return noChoice, true
		case selectionInterrupted:
			term.Restore(fd, saved)
			fmt.Fprintln(p.screen)
			os.Exit(130)
		}
	}
}

func (p *prompter) drawOptions(options []option, selected int, redraw bool) {
	if redraw {
		fmt.Fprintf(p.screen, "\x1b[%dA", len(options))
	}
	for i, opt := range options {
		marker, label := "  ", opt.label
		if i == selected {
			marker, label = p.style.accent("❯ "), p.style.bold(opt.label)
		}
		hint := ""
		if opt.hint != "" {
			hint = "  " + p.style.dim(opt.hint)
		}
		fmt.Fprintf(p.screen, "\r\x1b[2K%s%s%s%s\r\n", stepIndent, marker, label, hint)
	}
}

func (p *prompter) eraseLines(count int) {
	fmt.Fprintf(p.screen, "\x1b[%dA\r\x1b[J", count)
}

func moveSelection(selected, count int, key string) (int, selectionOutcome) {
	switch {
	case key == keyUp || key == "k":
		return (selected - 1 + count) % count, selectionMoved
	case key == keyDown || key == "j":
		return (selected + 1) % count, selectionMoved
	case key == "\r" || key == "\n":
		return selected, selectionConfirmed
	case key == keyEscape || key == "q":
		return selected, selectionCancelled
	case key == keyCtrlC:
		return selected, selectionInterrupted
	}
	if number, err := strconv.Atoi(key); err == nil && number >= 1 && number <= count {
		return number - 1, selectionMoved
	}
	return selected, selectionIgnored
}

func (p *prompter) chooseByNumber(question string, options []option, preselected int) int {
	fmt.Fprintln(p.out, question)
	for i, opt := range options {
		fmt.Fprintf(p.out, "  %d. %s  %s\n", i+1, opt.label, p.style.dim(opt.hint))
	}
	fmt.Fprintf(p.out, "Number %s ", p.style.dim(fmt.Sprintf("[%d] (%s to skip)", preselected+1, skipAnswer)))
	line, err := p.in.ReadString('\n')
	p.answered()
	answer := strings.TrimSpace(line)
	switch {
	case err != nil && line == "":
		fmt.Fprintln(p.out)
		return noChoice
	case answer == "":
		return preselected
	case answer == skipAnswer:
		return noChoice
	}
	if number, err := strconv.Atoi(answer); err == nil && number >= 1 && number <= len(options) {
		return number - 1
	}
	return preselected
}
