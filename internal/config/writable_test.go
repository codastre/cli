package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckWritableCreatesTheDirAndLeavesNoProbe(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := CheckWritable(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(home, ".config", "codastre"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the write probe was left behind: %v", entries)
	}
}
