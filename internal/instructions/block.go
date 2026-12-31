package instructions

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed agent_instructions.md
var agentInstructions string

const (
	Version     = 3
	BeginPrefix = "<!-- codastre:begin"
	End         = "<!-- codastre:end -->"
	unversioned = 1
)

var versionPattern = regexp.MustCompile(`^<!-- codastre:begin v(\d+)`)

func BeginLine() string {
	return fmt.Sprintf("%s v%d (managed by `codastre connect`; edits inside are overwritten) -->",
		BeginPrefix, Version)
}

func Block() string {
	return BeginLine() + "\n" + strings.TrimSpace(agentInstructions) + "\n" + End + "\n"
}

func InstalledVersion(content string) int {
	begin := strings.Index(content, BeginPrefix)
	if begin < 0 {
		return 0
	}
	line, _, _ := strings.Cut(content[begin:], "\n")
	if match := versionPattern.FindStringSubmatch(line); match != nil {
		version, _ := strconv.Atoi(match[1])
		return version
	}
	return unversioned
}

func With(current string) string {
	block := Block()
	begin := strings.Index(current, BeginPrefix)
	end := strings.Index(current, End)
	if begin >= 0 && end > begin {
		afterBlock := strings.TrimPrefix(current[end+len(End):], "\n")
		return current[:begin] + block + afterBlock
	}
	switch {
	case current == "":
		return block
	case strings.HasSuffix(current, "\n"):
		return current + "\n" + block
	default:
		return current + "\n\n" + block
	}
}

func Without(current string) string {
	begin := strings.Index(current, BeginPrefix)
	end := strings.Index(current, End)
	if begin < 0 || end < begin {
		return current
	}
	after := strings.TrimLeft(current[end+len(End):], "\n")
	before := strings.TrimRight(current[:begin], "\n")
	switch {
	case before == "":
		return after
	case after == "":
		return before + "\n"
	}
	return before + "\n\n" + after
}
