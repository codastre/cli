package cmd

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

const wrapperScriptPeekBytes = 4096

func claudeWrapperName(bin string) string {
	resolved, err := filepath.EvalSymlinks(bin)
	if err != nil {
		resolved = bin
	}
	file, err := os.Open(resolved)
	if err != nil {
		return ""
	}
	defer file.Close()
	head, _ := io.ReadAll(io.LimitReader(file, wrapperScriptPeekBytes))
	if strings.Contains(string(head), "edgee launch") {
		return "Edgee"
	}
	return ""
}

func throughWrapperSuffix(bin string) string {
	if wrapper := claudeWrapperName(bin); wrapper != "" {
		return " (through " + wrapper + ")"
	}
	return ""
}
