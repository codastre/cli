package termui

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Style struct {
	Color bool
}

func NewStyle(out io.Writer) Style {
	file, isFile := out.(*os.File)
	if !isFile || os.Getenv("NO_COLOR") != "" {
		return Style{}
	}
	info, err := file.Stat()
	return Style{Color: err == nil && info.Mode()&os.ModeCharDevice != 0}
}

func (s Style) paint(ansiCode, text string) string {
	if !s.Color {
		return text
	}
	return "\033[" + ansiCode + "m" + text + "\033[0m"
}

func (s Style) Bold(text string) string   { return s.paint("1", text) }
func (s Style) Dim(text string) string    { return s.paint("2", text) }
func (s Style) Accent(text string) string { return s.paint("36", text) }

func (s Style) OK(text string) string   { return s.paint("32", "✓") + " " + text }
func (s Style) Warn(text string) string { return s.paint("33", "!") + " " + text }
func (s Style) Fail(text string) string { return s.paint("31", "✗") + " " + text }

func (s Style) Caution(text string) string  { return "⚠️  " + s.Bold(text) }
func (s Style) Emphasis(text string) string { return s.paint("1;33", text) }

func (s Style) StepHeader(number, total int, title string) string {
	counter := s.Dim(strconv.Itoa(number) + "/" + strconv.Itoa(total))
	return s.Accent("●") + " " + counter + "  " + s.Bold(title)
}

func (s Style) Card(lines []string) string {
	inner := 0
	for _, line := range lines {
		inner = max(inner, displayWidth(line))
	}
	border := strings.Repeat("─", inner+4)
	var b strings.Builder
	b.WriteString(s.Dim("╭"+border+"╮") + "\n")
	for _, line := range lines {
		padding := strings.Repeat(" ", inner-displayWidth(line))
		b.WriteString(s.Dim("│") + "  " + line + padding + "  " + s.Dim("│") + "\n")
	}
	b.WriteString(s.Dim("╰"+border+"╯") + "\n")
	return b.String()
}

func displayWidth(text string) int {
	width := 0
	for _, r := range StripANSI(text) {
		width++
		if isWideEmoji(r) {
			width++
		}
	}
	return width
}

func isWideEmoji(r rune) bool { return r >= 0x1F300 && r <= 0x1FAFF }

func StripANSI(text string) string {
	var b strings.Builder
	inEscape := false
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		switch {
		case r == '\033':
			inEscape = true
		case inEscape && r == 'm':
			inEscape = false
		case !inEscape:
			b.WriteRune(r)
		}
	}
	return b.String()
}

type IndentingWriter struct {
	w                io.Writer
	prefix           string
	atLineStart      bool
	trailingNewlines int
}

func NewIndentingWriter(w io.Writer, prefix string) *IndentingWriter {
	return &IndentingWriter{w: w, prefix: prefix, atLineStart: true}
}

func (iw *IndentingWriter) Write(p []byte) (int, error) {
	var b strings.Builder
	for _, r := range string(p) {
		if iw.atLineStart && r != '\n' {
			b.WriteString(iw.prefix)
		}
		b.WriteRune(r)
		iw.atLineStart = r == '\n'
		if iw.atLineStart {
			iw.trailingNewlines++
		} else {
			iw.trailingNewlines = 0
		}
	}
	if _, err := io.WriteString(iw.w, b.String()); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (iw *IndentingWriter) MarkAnswered() {
	iw.atLineStart = true
	iw.trailingNewlines = 1
}

func (iw *IndentingWriter) EndWithBlankLine() {
	if !iw.atLineStart {
		fmt.Fprintln(iw)
	}
	if iw.trailingNewlines < 2 {
		fmt.Fprintln(iw)
	}
}
