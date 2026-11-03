package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithInstructions(t *testing.T) {
	block := instructionsBlock()
	cases := []struct{ name, current, want string }{
		{"empty file", "", block},
		{"appends after content", "# Mine\n", "# Mine\n\n" + block},
		{"appends without trailing newline", "# Mine", "# Mine\n\n" + block},
		{"replaces an unversioned block",
			"# Mine\n\n<!-- codastre:begin (managed by `codastre connect pi`; edits inside are overwritten) -->\nold\n" +
				instructionsEnd + "\n# After\n",
			"# Mine\n\n" + block + "# After\n"},
	}
	for _, c := range cases {
		if got := withInstructions(c.current); got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestInstalledInstructionsVersion(t *testing.T) {
	cases := map[string]int{
		"# nothing here\n": 0,
		"<!-- codastre:begin (managed by `codastre connect pi`; edits inside are overwritten) -->\nx\n" + instructionsEnd: 1,
		"intro\n<!-- codastre:begin v7 (managed) -->\nx\n" + instructionsEnd:                                              7,
	}
	for content, want := range cases {
		if got := installedInstructionsVersion(content); got != want {
			t.Errorf("installedInstructionsVersion(%q) = %d, want %d", content, got, want)
		}
	}
}

func TestWriteInstructionsReportsAddUpdateAndCurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".claude", "CLAUDE.md")
	out := &bytes.Buffer{}

	for _, step := range []string{"Added", "Codastre instructions v3 already current"} {
		result, err := writeInstructions(path)
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		printInstructionsResult(out, result)
		if !strings.Contains(out.String(), step) {
			t.Fatalf("want %q, got %q", step, out)
		}
	}

	writeTestFile(t, path, "# Mine\n\n<!-- codastre:begin (old) -->\nold\n"+instructionsEnd+"\n")
	result, err := writeInstructions(path)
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

func TestWriteInstructionsKeepsSymlinksAndFileMode(t *testing.T) {
	dir := t.TempDir()
	dotfile := filepath.Join(dir, "dotfiles", "CLAUDE.md")
	writeTestFile(t, dotfile, "# Mine\n")
	if err := os.Chmod(dotfile, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfile, link); err != nil {
		t.Fatal(err)
	}

	if _, err := writeInstructions(link); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink must survive, got %v %v", info.Mode(), err)
	}
	content, _ := os.ReadFile(dotfile)
	if !strings.Contains(string(content), instructionsBeginLine()) {
		t.Fatalf("the linked file should get the block:\n%s", content)
	}
	if info, _ := os.Stat(dotfile); info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode changed to %v", info.Mode().Perm())
	}
}
