package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"time"

	"github.com/codastre/cli/internal/config"
	"github.com/codastre/cli/internal/keychain"
	"github.com/spf13/cobra"
)

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "[experimental] Guided setup in one run: login, Claude Code plugin, checkouts, doctor",
	Long: `Walks through every setup step in one terminal session and skips the ones
already done: prerequisites, login, the Claude Code plugin, registering local
clones, and a final doctor run. Each step runs the same code as its standalone
command (login, connect claude, checkout scan, doctor), so re-running is safe.

Experimental: the step-by-step commands remain the supported flow.`,
	Args:          cobra.NoArgs,
	RunE:          runSetup,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var (
	setupServerURL string
	setupYes       bool
)

func init() {
	setupCmd.Flags().StringVar(&setupServerURL, "server", defaultServerURL(), "Server URL [$CODASTRE_SERVER]")
	setupCmd.Flags().BoolVarP(&setupYes, "yes", "y", false, "Accept every default without prompting")
	rootCmd.AddCommand(setupCmd)
}

var setupLookPath = exec.LookPath

var currentUserFullName = func() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Name
}

func firstName(fullName, loginName string) string {
	first := firstWord(fullName)
	if first == "" {
		first = firstWord(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(loginName))
	}
	if first == "" {
		return ""
	}
	return strings.ToUpper(first[:1]) + first[1:]
}

func firstWord(s string) string {
	if fields := strings.Fields(s); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

const (
	skipAnswer = "-"
)

type setupStep struct {
	title string
	run   func(cmd *cobra.Command, p *prompter) error
}

func runSetup(cmd *cobra.Command, _ []string) error {
	out := cmd.OutOrStdout()
	serverURL := strings.TrimRight(setupServerURL, "/")
	in, closeIn := terminalEvenWhenPiped()
	defer closeIn()
	st := newSetupStyle(out)
	log := openSetupLog(time.Now())
	defer log.close()
	defer log.recordCommands()()
	stepOut := newIndentingWriter(io.MultiWriter(out, log.screenCopy()), stepIndent)
	cmd.SetOut(stepOut)
	defer cmd.SetOut(out)
	p := &prompter{in: bufio.NewReader(in), out: stepOut, yes: setupYes, style: st, terminal: in, screen: out}

	steps := []setupStep{
		{"Check prerequisites", func(_ *cobra.Command, p *prompter) error {
			if err := setupPrereqs(p.out, p.style); err != nil {
				return err
			}
			if err := setupConfigDir(p.out, p.style); err != nil {
				return err
			}
			if err := setupOtherInstalls(p); err != nil {
				return err
			}
			setupPathForApps(p)
			return nil
		}},
		{"Sign in", func(c *cobra.Command, p *prompter) error { return setupLogin(c, p, serverURL) }},
		{"Connect your coding agent", func(c *cobra.Command, p *prompter) error { return setupConnect(c, p, serverURL) }},
		{"Register your local repositories (optional)", setupCheckouts},
		{"Verify", func(_ *cobra.Command, p *prompter) error { return setupVerify(p) }},
	}

	name := firstName(currentUserFullName(), os.Getenv("USER"))
	fmt.Fprint(out, welcomeCard(st, name))
	fmt.Fprintln(out, st.dim(fmt.Sprintf("Setup (experimental) · %d steps · finished ones are skipped", len(steps))))
	if notice := log.fallbackNotice(); notice != "" {
		fmt.Fprintln(out, st.dim(notice))
	}
	for i, s := range steps {
		fmt.Fprintf(out, "\n%s\n", st.stepHeader(i+1, len(steps), s.title))
		started := log.stepStarted(i+1, len(steps), s.title)
		err := s.run(cmd, p)
		log.stepFinished(s.title, started, err)
		if err != nil {
			fmt.Fprintln(stepOut, st.fail(err.Error()))
			fmt.Fprintln(stepOut, st.dim("Fix that and re-run `codastre setup`."))
			if log != nil {
				fmt.Fprintln(stepOut, st.dim("Setup log: "+log.displayPath()))
			}
			return err
		}
	}
	printNextSteps(out, st, name, p.reloadHint)
	if log != nil {
		fmt.Fprintln(out, st.dim("Setup log: "+log.displayPath()))
	}
	return nil
}

const stepIndent = "   "

func welcomeCard(st setupStyle, name string) string {
	welcome := "Welcome to Codastre! 👋"
	if name != "" {
		welcome = "Welcome to Codastre, " + name + "! 👋"
	}
	return st.card([]string{
		st.bold(welcome),
		"",
		st.accent("Ready to give your agents a powerful search tool?"),
		"",
		"Codastre gives you hybrid (semantic + keyword) search",
		"over every repo your organization indexed, so your",
		"agent searches across repos, not one checkout at a time.",
	}) + "\n"
}

type prerequisite struct {
	binary      string
	required    bool
	missingHint string
}

var setupPrerequisites = []prerequisite{
	{"git", true, "install git first"},
	{"node", false, "the plugin's hooks need Node.js (https://nodejs.org); search still works"},
}

func setupPrereqs(out io.Writer, st setupStyle) error {
	var marks, hints []string
	for _, pre := range setupPrerequisites {
		if _, err := setupLookPath(pre.binary); err == nil {
			marks = append(marks, st.ok(pre.binary))
			continue
		}
		if pre.required {
			return fmt.Errorf("%s not found on PATH — %s", pre.binary, pre.missingHint)
		}
		marks = append(marks, st.warn(pre.binary))
		hints = append(hints, st.dim(pre.binary+" not found — "+pre.missingHint))
	}
	fmt.Fprintln(out, strings.Join(marks, "   "))
	for _, hint := range hints {
		fmt.Fprintln(out, hint)
	}
	return nil
}

// setupConfigDir stops setup before sign-in when ~/.config/codastre cannot be
// written: login would store the key but not the server, and checkout scan
// would fail two steps later with a bare "permission denied".
func setupConfigDir(out io.Writer, st setupStyle) error {
	if err := checkConfigDirWritable(); err != nil {
		return err
	}
	fmt.Fprintln(out, st.ok(displayPath(config.Dir())+" is writable"))
	return nil
}

func setupLogin(cmd *cobra.Command, p *prompter, serverURL string) error {
	if store, _, err := keychain.Open(); err == nil {
		if key, err := store.GetAPIKey(extractHost(serverURL)); err == nil {
			if ok, _ := checkAuth(serverURL, key); ok {
				// A key stored by an earlier run whose config write failed
				// still needs its server remembered.
				if err := config.SetServerURL(serverURL); err != nil {
					return configDirError(err)
				}
				fmt.Fprintln(p.out, p.style.ok("already signed in"))
				return nil
			}
		}
	}
	if !p.confirm("Sign in now? Your browser opens Codastre; enter the code shown here.") {
		return errors.New("not signed in — every later step needs it")
	}
	loginServerURL = serverURL
	orig := cmd.OutOrStdout()
	cmd.SetOut(&hintFilter{w: &loginLinkOpener{w: orig}})
	defer cmd.SetOut(orig)
	return runLogin(cmd, nil)
}

var setupOpenBrowser = openBrowser

type loginLinkOpener struct {
	w      io.Writer
	buf    string
	opened bool
}

func (b *loginLinkOpener) Write(p []byte) (int, error) {
	if !b.opened {
		b.buf += string(p)
		link, linkFound := loginOutputField(b.buf, "Open:  ")
		code, codeFound := loginOutputField(b.buf, "Code:  ")
		if linkFound && codeFound {
			b.opened = true
			_ = setupOpenBrowser(link + "?code=" + url.QueryEscape(code))
		}
	}
	return b.w.Write(p)
}

func loginOutputField(output, label string) (string, bool) {
	_, rest, found := strings.Cut(output, label)
	if !found {
		return "", false
	}
	value, _, lineEnded := strings.Cut(rest, "\n")
	return strings.TrimSpace(value), lineEnded
}

func terminalEvenWhenPiped() (*os.File, func()) {
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return os.Stdin, func() {}
	}
	if tty, err := os.Open("/dev/tty"); err == nil {
		return tty, func() { tty.Close() }
	}
	return os.Stdin, func() {}
}

type prompter struct {
	reloadHint string
	in         *bufio.Reader
	out        io.Writer
	yes        bool
	style      setupStyle
	terminal   *os.File
	screen     io.Writer
}

func (p *prompter) confirm(question string) bool {
	if p.yes {
		return true
	}
	fmt.Fprintf(p.out, "%s %s ", question, p.style.dim("[Y/n]"))
	line, err := p.in.ReadString('\n')
	p.answered()
	noAnswerAvailable := err != nil && line == ""
	if noAnswerAvailable {
		fmt.Fprintln(p.out)
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "y", "yes":
		return true
	}
	return false
}

func (p *prompter) ask(question, def string) string {
	if p.yes {
		return def
	}
	fmt.Fprintf(p.out, "%s %s ", question, p.style.dim("["+def+"] ("+skipAnswer+" to skip)"))
	line, _ := p.in.ReadString('\n')
	p.answered()
	switch a := strings.TrimSpace(line); a {
	case "":
		return def
	case skipAnswer:
		return ""
	default:
		return a
	}
}

func (p *prompter) answered() {
	if indented, ok := p.out.(*indentingWriter); ok {
		indented.atLineStart = true
	}
}
