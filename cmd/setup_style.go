package cmd

import (
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

type setupStyle struct {
	color bool
}

func newSetupStyle(out io.Writer) setupStyle {
	file, isFile := out.(*os.File)
	if !isFile || os.Getenv("NO_COLOR") != "" {
		return setupStyle{}
	}
	info, err := file.Stat()
	return setupStyle{color: err == nil && info.Mode()&os.ModeCharDevice != 0}
}

func (s setupStyle) paint(ansiCode, text string) string {
	if !s.color {
		return text
	}
	return "\033[" + ansiCode + "m" + text + "\033[0m"
}

func (s setupStyle) bold(text string) string   { return s.paint("1", text) }
func (s setupStyle) dim(text string) string    { return s.paint("2", text) }
func (s setupStyle) accent(text string) string { return s.paint("36", text) }

func (s setupStyle) ok(text string) string   { return s.paint("32", "✓") + " " + text }
func (s setupStyle) warn(text string) string { return s.paint("33", "!") + " " + text }
func (s setupStyle) fail(text string) string { return s.paint("31", "✗") + " " + text }

func (s setupStyle) caution(text string) string  { return "⚠️  " + s.bold(text) }
func (s setupStyle) emphasis(text string) string { return s.paint("1;33", text) }

func (s setupStyle) stepHeader(number, total int, title string) string {
	counter := s.dim(strconv.Itoa(number) + "/" + strconv.Itoa(total))
	return s.accent("●") + " " + counter + "  " + s.bold(title)
}

func (s setupStyle) card(lines []string) string {
	inner := 0
	for _, line := range lines {
		inner = max(inner, displayWidth(line))
	}
	border := strings.Repeat("─", inner+4)
	var b strings.Builder
	b.WriteString(s.dim("╭"+border+"╮") + "\n")
	for _, line := range lines {
		padding := strings.Repeat(" ", inner-displayWidth(line))
		b.WriteString(s.dim("│") + "  " + line + padding + "  " + s.dim("│") + "\n")
	}
	b.WriteString(s.dim("╰"+border+"╯") + "\n")
	return b.String()
}

func displayWidth(text string) int {
	width := 0
	for _, r := range stripANSI(text) {
		width++
		if isWideEmoji(r) {
			width++
		}
	}
	return width
}

func isWideEmoji(r rune) bool { return r >= 0x1F300 && r <= 0x1FAFF }

func stripANSI(text string) string {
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

type indentingWriter struct {
	w                io.Writer
	prefix           string
	atLineStart      bool
	trailingNewlines int
}

func newIndentingWriter(w io.Writer, prefix string) *indentingWriter {
	return &indentingWriter{w: w, prefix: prefix, atLineStart: true}
}

func (iw *indentingWriter) Write(p []byte) (int, error) {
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
