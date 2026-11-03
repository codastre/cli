package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestCardLinesShareOneWidth(t *testing.T) {
	for _, st := range []setupStyle{{color: false}, {color: true}} {
		card := st.card([]string{st.bold("Welcome, Bruno 👋"), "", "short", "a somewhat longer line"})
		lines := strings.Split(strings.TrimRight(card, "\n"), "\n")
		for _, line := range lines[1:] {
			if displayWidth(line) != displayWidth(lines[0]) {
				t.Fatalf("color=%v: misaligned card:\n%s", st.color, card)
			}
		}
	}
}

func TestPlainStyleEmitsNoEscapes(t *testing.T) {
	st := setupStyle{}
	if out := st.ok(st.bold("x")) + st.stepHeader(1, 5, "y"); strings.Contains(out, "\033") {
		t.Fatalf("escape codes without color: %q", out)
	}
}

func TestIndentingWriterPrefixesEveryLine(t *testing.T) {
	out := &bytes.Buffer{}
	w := newIndentingWriter(out, "   ")
	w.Write([]byte("one\ntw"))
	w.Write([]byte("o\n\nthree"))
	if want := "   one\n   two\n\n   three"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
