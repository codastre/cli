package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codastre/cli/internal/instructions"
)

func TestWriteInstructionsReportsAddUpdateAndCurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".claude", "CLAUDE.md")
	out := &bytes.Buffer{}

	for _, step := range []string{"Added", "Codastre instructions v3 already current"} {
		result, err := instructions.Write(path)
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		printInstructionsResult(out, result)
		if !strings.Contains(out.String(), step) {
			t.Fatalf("want %q, got %q", step, out)
		}
	}

	writeTestFile(t, path, "# Mine\n\n<!-- codastre:begin (old) -->\nold\n"+instructions.End+"\n")
	result, err := instructions.Write(path)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	printInstructionsResult(out, result)
	content, _ := os.ReadFile(path)
	if !strings.Contains(out.String(), "Updated Codastre instructions v1 → v3") || !strings.HasPrefix(string(content), "# Mine\n") {
		t.Fatalf("want an in-place v1 → v3 update, got %q\n%s", out, content)
	}
}
