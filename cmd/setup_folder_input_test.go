package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func folderTree(t *testing.T, dirs ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(root, "Acme-notes.txt"), "not a folder")
	return root
}

func TestCompleteFolderFinishesASingleMatch(t *testing.T) {
	root := folderTree(t, "Acme/svc-web", "personal")

	got, matches := completeFolder(filepath.Join(root, "Ac"))

	if got != filepath.Join(root, "Acme")+"/" || matches != nil {
		t.Fatalf("got %q %v", got, matches)
	}
}

func TestCompleteFolderExtendsToTheCommonPrefixAndListsMatches(t *testing.T) {
	root := folderTree(t, "Acme/svc-web", "Acme/svc-api", "Acme/billing")

	got, matches := completeFolder(filepath.Join(root, "Acme", "svc"))

	if got != filepath.Join(root, "Acme", "svc-") || !reflect.DeepEqual(matches, []string{"svc-api", "svc-web"}) {
		t.Fatalf("got %q %v", got, matches)
	}
}

func TestCompleteFolderListsSubfoldersAfterASlashAndHidesDotFolders(t *testing.T) {
	root := folderTree(t, "Acme/b", "Acme/a", "Acme/.git")

	got, matches := completeFolder(filepath.Join(root, "Acme") + "/")

	if got != filepath.Join(root, "Acme")+"/" || !reflect.DeepEqual(matches, []string{"a", "b"}) {
		t.Fatalf("got %q %v", got, matches)
	}
}

func TestCompleteFolderKeepsTheTildeTheUserTyped(t *testing.T) {
	home := folderTree(t, "Acme")
	t.Setenv("HOME", home)

	if got, _ := completeFolder("~"); got != "~/" {
		t.Fatalf("~ should become ~/, got %q", got)
	}
	if got, _ := completeFolder("~/Ac"); got != "~/Acme/" {
		t.Fatalf("got %q", got)
	}
}

func TestCompleteFolderLeavesUnknownPathsAlone(t *testing.T) {
	if got, matches := completeFolder("/does/not/exist/x"); got != "/does/not/exist/x" || matches != nil {
		t.Fatalf("got %q %v", got, matches)
	}
}

func TestEditingHelpers(t *testing.T) {
	if dropLastRune("~/Qontó") != "~/Qont" || dropLastRune("") != "" {
		t.Fatal("backspace should drop one character")
	}
	if printable("ab\x01c") != "abc" {
		t.Fatal("control characters should not be typed")
	}
}

func TestFolderEditHandlesEveryKeyInOneRead(t *testing.T) {
	root := folderTree(t, "Acme/svc-web", "Acme/svc-api")
	edit := folderEdit{input: root + "/Ac"}

	if outcome := edit.press("\tsvc-w\t\x7f/x\x7f\r"); outcome != folderConfirmed {
		t.Fatalf("Enter should confirm, got %v", outcome)
	}
	if edit.input != root+"/Acme/svc-web/" {
		t.Fatalf("got %q", edit.input)
	}
}

func TestFolderEditEscapeSkipsAndArrowsAreIgnored(t *testing.T) {
	edit := folderEdit{input: "~/x"}
	if edit.press("\x1b[A") != folderEditing || edit.input != "~/x" {
		t.Fatal("arrow keys should be ignored")
	}
	if edit.press("\x1b") != folderSkipped {
		t.Fatal("Esc should skip")
	}
	if edit.press("\x15") != folderEditing || edit.input != "" {
		t.Fatal("Ctrl-U should clear the line")
	}
}
