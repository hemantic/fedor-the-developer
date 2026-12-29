// Package cli is the fedor command line.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/dashboard"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/names"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/service"
	"github.com/hemantic/fedor-the-developer/internal/setup"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

const (
	// ExitOK is a finished action.
	ExitOK = 0
	// ExitFail is a command that ran and could not finish.
	ExitFail = 1
	// ExitUsage is an unknown command or flag, or a missing or wrong value.
	ExitUsage = 2
	// ExitPerson is a stop that only a person can resolve.
	ExitPerson = 3
)

// Version names the build. A release sets it.
var Version = "dev"

// Options are values tests pass directly. Empty fields use the process
// defaults. Settings are never read from the environment.
type Options struct {
	Home     string
	Cwd      string
	Runner   proc.Runner
	Services *service.Manager
	Stdin    io.Reader
	// Terminal says that a person can answer on Stdin.
	Terminal bool
	Program  string
	Wait     time.Duration
	// Limits are the times of a version switch.
	Limits update.Limits
	// Trial replaces the trial run of a harness.
	Trial func(ctx context.Context, settings config.Harness, dir string) error
	// Look replaces the first reading of an outside system.
	Look func(ctx context.Context, folder string, settings config.Harness, source string, scope config.RepoIngress) error
	// Board replaces the server of the dashboard.
	Board func(server *dashboard.Server) func(ctx context.Context, port int, ready func(url string)) error
}

var (
	defaultRoot = home.DefaultRoot
	userHome    = os.UserHomeDir
	getwd       = os.Getwd
	executable  = os.Executable
)

// problem is why a command did not finish.
type problem struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Flag    string `json:"flag,omitempty"`
	Closest string `json:"closest,omitempty"`
	next    string
}

// outcome is what a command returns. The same fields make the text and the
// JSON result.
type outcome struct {
	Changed  []string
	Result   any
	Warnings []string
	Next     string
	Text     string
	// told means that Text already explains Next to a person.
	told bool
	Err  *problem
}

type jsonResult struct {
	OK       bool     `json:"ok"`
	Command  string   `json:"command"`
	Changed  []string `json:"changed"`
	Result   any      `json:"result"`
	Warnings []string `json:"warnings"`
	Next     *string  `json:"next"`
	Error    *problem `json:"error"`
}

// call is one running command.
type call struct {
	parsed
	cmd    command
	opt    Options
	paths  home.Paths
	in     *bufio.Reader
	stdout io.Writer
	stderr io.Writer
	// tint is for stderr and shade for stdout.
	tint, shade paint
	steps       *progress
}

func (c *call) dry() bool { return c.has(flagDryRun) }

// asks reports whether a person can answer a question.
func (c *call) asks() bool { return c.opt.Terminal && !c.has(flagJSON) }

// Run runs one command of the program.
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWith(args, stdout, stderr, Options{Stdin: os.Stdin, Terminal: isTerminal(os.Stdin)})
}

// isTerminal reports a character device that is not /dev/null.
func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// RunWith runs a command with explicit options.
func RunWith(args []string, stdout, stderr io.Writer, opt Options) int {
	if len(args) == 0 || args[0] == flagHelp || args[0] == "-h" {
		args = append([]string{"help"}, args[min(1, len(args)):]...)
	}
	if run, ok := internal(args[0]); ok {
		return run(args[1:], stdout, stderr, opt)
	}
	cmd, rest, ok := find(args)
	if !ok {
		out := unknownCommand(args)
		return write(command{Name: "help"}, slices.Contains(args, flagJSON), out, stdout, stderr)
	}
	flags, bad := parse(cmd, rest)
	asJSON := flags.has(flagJSON) || bad != nil && slices.Contains(rest, flagJSON)
	if bad != nil {
		bad.next = "fedor help " + cmd.Name
		return write(cmd, asJSON, outcome{Err: bad}, stdout, stderr)
	}
	if flags.has(flagHelp) {
		return write(cmd, asJSON, outcome{Result: cmd, Text: cmd.help()}, stdout, stderr)
	}
	c := &call{parsed: flags, cmd: cmd, opt: opt, stdout: stdout, stderr: stderr, tint: painted(stderr), shade: painted(stdout)}
	if !asJSON {
		c.steps = &progress{w: stderr, paint: c.tint}
	}
	out := c.prepare()
	if out.Err == nil {
		out = c.whileSwitching()
	}
	if out.Err == nil {
		out = cmd.run(c)
	}
	c.steps.end(out.Err == nil)
	return write(cmd, asJSON, out, stdout, stderr)
}

// unknownCommand names the closest command. The first word of a longer command
// shows the help of that command.
func unknownCommand(args []string) outcome {
	var known []string
	for _, item := range commands() {
		known = append(known, item.Name)
		if strings.HasPrefix(item.Name, args[0]+" ") && (len(args) == 1 || strings.HasPrefix(args[1], "-")) {
			return outcome{Result: item, Text: item.help()}
		}
	}
	return outcome{Err: &problem{Code: ExitUsage, Message: "unknown command " + strings.Join(args, " "), Closest: names.Closest(strings.Join(args, " "), known)}, Next: "fedor help"}
}

// prepare fills in the defaults of the process.
func (c *call) prepare() outcome {
	var err error
	if c.opt.Home == "" {
		if c.opt.Home, err = defaultRoot(); err != nil {
			return failed(err)
		}
	}
	if c.opt.Cwd == "" {
		if c.opt.Cwd, err = getwd(); err != nil {
			return failed(err)
		}
	}
	if c.opt.Runner == nil {
		c.opt.Runner = proc.OS{}
	}
	if c.opt.Services == nil {
		root, err := userHome()
		if err != nil {
			return failed(err)
		}
		c.opt.Services = &service.Manager{Runner: c.opt.Runner, OS: runtime.GOOS, UserHome: root, UID: os.Getuid()}
	}
	if c.opt.Program == "" {
		if c.opt.Program, err = executable(); err != nil {
			return failed(err)
		}
	}
	if c.opt.Wait == 0 {
		c.opt.Wait = time.Minute
	}
	if c.opt.Limits == (update.Limits{}) {
		c.opt.Limits = update.DefaultLimits
	}
	if c.opt.Stdin == nil {
		c.opt.Stdin = strings.NewReader("")
	}
	c.in = bufio.NewReader(c.opt.Stdin)
	c.paths = home.New(c.opt.Home)
	return outcome{}
}

func (c *call) machine() setup.Machine {
	return setup.Machine{
		Home: c.paths, Runner: c.opt.Runner, Services: *c.opt.Services,
		Program: c.opt.Program, Version: Version, Path: os.Getenv("PATH"), Wait: c.opt.Wait, DryRun: c.dry(), Trial: c.opt.Trial, Look: c.opt.Look, Step: c.steps.start,
	}
}

// failed turns an error into an outcome with the right exit code.
func failed(err error) outcome {
	var stop *setup.Stop
	if !errors.As(err, &stop) {
		return outcome{Err: &problem{Code: ExitFail, Message: err.Error()}}
	}
	code := ExitFail
	switch stop.Reason {
	case setup.ReasonUsage:
		code = ExitUsage
	case setup.ReasonPerson:
		code = ExitPerson
	case setup.ReasonFailed:
	}
	return outcome{Err: &problem{Code: code, Message: stop.Message, Flag: stop.Flag}, Next: stop.Next}
}

func usage(flag, message string) outcome {
	return outcome{Err: &problem{Code: ExitUsage, Message: message, Flag: flag}}
}

func write(cmd command, asJSON bool, out outcome, stdout, stderr io.Writer) int {
	code := ExitOK
	if out.Err != nil {
		code = out.Err.Code
		if out.Next == "" {
			out.Next = out.Err.next
		}
	}
	if asJSON {
		writeJSON(cmd, out, stdout)
		return code
	}
	warn(stderr, painted(stderr), out.Warnings)
	writef(stdout, "%s", out.Text)
	if out.Err != nil {
		writeProblem(*out.Err, stderr)
	}
	if out.Next != "" && !out.told {
		target := stdout
		if out.Err != nil {
			target = stderr
		}
		writef(target, "%s %s\n", painted(target).cyan("Next:"), out.Next)
	}
	return code
}

func writeProblem(bad problem, stderr io.Writer) {
	text := bad.Message
	if bad.Flag != "" && !strings.Contains(text, bad.Flag) {
		text += "; pass " + bad.Flag
	}
	if bad.Closest != "" {
		text += "; the closest known name is " + bad.Closest
	}
	writef(stderr, "%s\n", painted(stderr).red(text))
}

func writeJSON(cmd command, out outcome, stdout io.Writer) {
	result := jsonResult{OK: out.Err == nil, Command: cmd.Name, Changed: out.Changed, Result: out.Result, Warnings: out.Warnings, Error: out.Err}
	if result.Changed == nil {
		result.Changed = []string{}
	}
	if result.Warnings == nil {
		result.Warnings = []string{}
	}
	if result.Result == nil {
		result.Result = struct{}{}
	}
	if out.Next != "" {
		result.Next = &out.Next
	}
	data, _ := json.MarshalIndent(result, "", "  ")
	writef(stdout, "%s\n", data)
}

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func runHelp(c *call) outcome {
	if len(c.args) == 0 {
		return outcome{Result: map[string]any{"commands": commands()}, Text: programHelp()}
	}
	cmd, rest, ok := find(c.args)
	if !ok {
		return unknownCommand(c.args)
	}
	if len(rest) > 0 {
		return usage("", "unexpected argument "+rest[0])
	}
	return outcome{Result: cmd, Text: cmd.help()}
}

// ask puts one question with its allowed answers. Enter takes the default. A
// second return value of false means the person cancelled.
func (c *call) ask(question string, allowed []string, fallback string) (string, bool) {
	return c.choose(question, options(allowed), fallback)
}

// choose is ask with a short explanation of each answer. The last line of the
// question is the question itself, and the lines before it lead to it.
func (c *call) choose(question string, answers []option, fallback string) (string, bool) {
	c.steps.end(true)
	var allowed []string
	for _, answer := range answers {
		allowed = append(allowed, answer.value)
	}
	for {
		c.show(question, answers, fallback)
		line, err := c.in.ReadString('\n')
		answer := strings.TrimSpace(line)
		if err != nil && answer == "" || answer == "q" || answer == "" && fallback == "" {
			return "", false
		}
		if answer == "" {
			return fallback, true
		}
		if i, err := strconv.Atoi(answer); err == nil && i >= 1 && i <= len(allowed) {
			return allowed[i-1], true
		}
		if len(allowed) == 0 || slices.Contains(allowed, answer) {
			return answer, true
		}
		writef(c.stderr, "%s\n", c.tint.yellow("Choose one of the answers."))
	}
}

func (c *call) show(question string, answers []option, fallback string) {
	lead, title := "", question
	if i := strings.LastIndex(question, "\n"); i >= 0 {
		lead, title = question[:i+1], question[i+1:]
	}
	width := 0
	for _, answer := range answers {
		width = max(width, len(answer.value))
	}
	writef(c.stderr, "\n%s%s %s\n", lead, c.tint.cyan("?"), c.tint.bold(title))
	for i, answer := range answers {
		value := answer.value
		if answer.about != "" {
			value = fmt.Sprintf("%-*s", width, value)
		}
		writef(c.stderr, "  %s %s%s\n", c.tint.cyan(strconv.Itoa(i+1)+"."), value, c.tint.dim(onlyIf("  ", answer.about)))
	}
	keys := "q cancels"
	if fallback != "" {
		keys = "Enter takes " + fallback + ", q cancels"
	}
	writef(c.stderr, "%s ", c.tint.dim("["+keys+"]"))
}

// confirm asks before a write. Without a terminal it needs --yes.
func (c *call) confirm(summary string) (outcome, bool) {
	if c.has(flagYes) {
		return outcome{}, true
	}
	if !c.asks() {
		return outcome{Err: &problem{Code: ExitPerson, Message: summary + " needs a confirmation", Flag: flagYes}}, false
	}
	return c.agree(summary)
}

func (c *call) agree(summary string) (outcome, bool) {
	answer, ok := c.choose(summary+"\nContinue?", []option{{"yes", "do this"}, {"no", "change nothing"}}, "no")
	if ok && answer == "yes" {
		return outcome{}, true
	}
	return cancelled(), false
}

func cancelled() outcome { return outcome{Text: "Cancelled. Nothing changed.\n"} }
