package cmd

// checkClaudeCode names which Claude Code this machine runs: the CLI on PATH,
// or the one Claude Code Desktop bundles — a Desktop-only machine has no
// `claude` on PATH and that is fine. ok=false when nothing is found, so the
// caller skips the finding: users of another agent need no Claude at all.
func checkClaudeCode() (finding, bool) {
	if bin, err := claudeLookPath(); err == nil {
		return finding{label: "claude code", ok: true, detail: bin}, true
	}
	if bin, err := desktopClaudeBinary(); err == nil {
		return finding{label: "claude code", ok: true,
			detail: "Claude Code Desktop (" + displayPath(bin) + "); no `claude` on PATH, which Desktop doesn't need"}, true
	}
	if claudeDesktopInstalled() {
		return finding{label: "claude code", ok: false, warning: true,
			detail: "Claude app installed but its Claude Code isn't downloaded yet — open the Code tab once"}, true
	}
	return finding{}, false
}
