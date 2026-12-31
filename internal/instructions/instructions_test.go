package instructions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithInstructions(t *testing.T) {
	block := Block()
	cases := []struct{ name, current, want string }{
		{"empty file", "", block},
		{"appends after content", "# Mine\n", "# Mine\n\n" + block},
		{"appends without trailing newline", "# Mine", "# Mine\n\n" + block},
		{"replaces an unversioned block",
			"# Mine\n\n<!-- codastre:begin (managed by `codastre connect pi`; edits inside are overwritten) -->\nold\n" +
				End + "\n# After\n",
			"# Mine\n\n" + block + "# After\n"},
	}
	for _, c := range cases {
		if got := With(c.current); got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestInstalledInstructionsVersion(t *testing.T) {
	cases := map[string]int{
		"# nothing here\n": 0,
		"<!-- codastre:begin (managed by `codastre connect pi`; edits inside are overwritten) -->\nx\n" + End: 1,
		"intro\n<!-- codastre:begin v7 (managed) -->\nx\n" + End:                                              7,
	}
	for content, want := range cases {
		if got := InstalledVersion(content); got != want {
			t.Errorf("InstalledVersion(%q) = %d, want %d", content, got, want)
		}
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

	if _, err := Write(link); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink must survive, got %v %v", info.Mode(), err)
	}
	content, _ := os.ReadFile(dotfile)
	if !strings.Contains(string(content), BeginLine()) {
		t.Fatalf("the linked file should get the block:\n%s", content)
	}
	if info, _ := os.Stat(dotfile); info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode changed to %v", info.Mode().Perm())
	}
}

func TestWithoutInstructionsKeepsTheUsersText(t *testing.T) {
	block := Block()
	cases := map[string]string{
		block:                         "",
		"# Mine\n\n" + block:          "# Mine\n",
		block + "\n# After\n":         "# After\n",
		"# A\n\n" + block + "\n# B\n": "# A\n\n# B\n",
		"no block here\n":             "no block here\n",
	}
	for input, want := range cases {
		if got := Without(input); got != want {
			t.Errorf("Without(%q) = %q, want %q", input, got, want)
		}
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
