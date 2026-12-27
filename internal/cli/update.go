package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// execProgram replaces this process, so a service keeps its place in the
// service manager.
var execProgram = syscall.Exec

// restart starts the version that the machine uses now with the same command.
func (c *call) restart() error {
	program := c.opt.Program
	if update.Running(c.paths, program) != "" {
		program = update.Starter(c.paths)
	}
	return execProgram(program, append([]string{program}, os.Args[1:]...), os.Environ())
}

// reads are the commands that change nothing, and the ones that lead an update.
var reads = []string{"help", "status", "why", "tune check", "daemon run", "update", "autoupdate"}

// whileSwitching refuses a change while the machine switches its version. The
// change could be lost when the earlier version comes back.
func (c *call) whileSwitching() outcome {
	if slices.Contains(reads, c.cmd.Name) {
		return outcome{}
	}
	state, err := update.Load(c.paths)
	if err != nil {
		return failed(err)
	}
	if state.Txn != nil {
		return outcome{Err: &problem{Code: ExitFail, Message: "this machine switches from " + state.Txn.Old + " to " + state.Txn.New + " now; try again in a minute"}, Next: "fedor status"}
	}
	return outcome{}
}

func (c *call) updater() update.Updater {
	return update.Updater{
		Home: c.paths, Runner: c.opt.Runner, Services: *c.opt.Services, Now: time.Now,
		Limits: c.opt.Limits, OS: runtime.GOOS, Arch: runtime.GOARCH,
	}
}

// updateState is how the machine follows the releases, as fedor status shows
// it.
type updateState struct {
	Version  string           `json:"version"`
	Previous string           `json:"previous,omitempty"`
	Auto     bool             `json:"auto"`
	Delay    int              `json:"delayHours"`
	Pin      string           `json:"pin,omitempty"`
	Checked  *time.Time       `json:"checked"`
	Waiting  *update.Waiting  `json:"waiting,omitempty"`
	Failure  *update.Failure  `json:"failure,omitempty"`
	Question *update.Question `json:"question,omitempty"`
	Switch   *update.Txn      `json:"switch,omitempty"`
	Problem  string           `json:"problem,omitempty"`
	// Skills are the skills that somebody changed, so an update leaves them.
	Skills []string `json:"changedSkills"`
}

func (c *call) updateState() (updateState, error) {
	settings, _ := machine.LoadSettings(c.paths)
	out := updateState{Version: update.Current(c.paths), Previous: update.Previous(c.paths), Auto: settings.Update.Auto, Delay: settings.Update.DelayHours, Pin: settings.Update.Pin, Skills: []string{}}
	state, err := update.Load(c.paths)
	if err != nil {
		return out, err
	}
	if !state.Checked.IsZero() {
		out.Checked = &state.Checked
	}
	out.Waiting, out.Failure, out.Question, out.Switch, out.Problem = state.Waiting, state.Failure, state.Question, state.Txn, state.Problem
	skills, err := update.LoadSkills(c.paths)
	out.Skills = append(out.Skills, skills.Kept...)
	return out, err
}

func (u updateState) follows() string {
	switch {
	case u.Pin != "":
		return "stays on " + u.Pin
	case u.Auto && !update.IsRelease(u.Version):
		return "follows no release, because it is not one"
	case u.Auto:
		return fmt.Sprintf("follows the releases after %d hours", u.Delay)
	default:
		return "is updated by hand"
	}
}

func (u updateState) text() string {
	if u.Version == "" {
		return ""
	}
	out := "  version " + u.Version + ", " + u.follows()
	if u.Checked != nil {
		out += ", checked " + u.Checked.Local().Format(time.DateTime)
	}
	out += "\n"
	if u.Switch != nil {
		out += "  switches from " + u.Switch.Old + " to " + u.Switch.New + " now\n"
	}
	if u.Waiting != nil {
		out += "  version " + u.Waiting.Version + " is installed after " + u.Waiting.From.Local().Format(time.DateTime) + "\n"
	}
	if u.Failure != nil {
		out += "  version " + u.Failure.Version + " was not kept: " + u.Failure.Reason + "\n"
	}
	if u.Question != nil {
		out += "  version " + u.Question.Version + " waits for a decision: " + u.Question.Text + "\n"
	}
	if u.Problem != "" {
		out += "  the last look for a release failed: " + u.Problem + "\n"
	}
	for _, path := range u.Skills {
		out += "  skill " + path + " was changed here, so updates leave it alone\n"
	}
	return out
}

func runAutoupdate(c *call) outcome {
	if len(c.args) == 0 && !c.has(flagDelay) {
		state, err := c.updateState()
		if err != nil {
			return failed(err)
		}
		return outcome{Result: state, Text: orElse(state.text(), "No version is installed on this machine.\n")}
	}
	if len(c.args) != 1 || c.args[0] != "on" && c.args[0] != "off" {
		return usage("", "fedor autoupdate takes on or off")
	}
	on := c.args[0] == "on"
	if c.has(flagDelay) && !on {
		return usage(flagDelay, flagDelay+" goes only with on")
	}
	if c.dry() {
		return outcome{Text: "Would turn automatic updates " + c.args[0] + ".\n"}
	}
	if err := update.SetAuto(c.paths, on, c.values[flagDelay]); err != nil {
		return usage(flagDelay, err.Error())
	}
	state, err := c.updateState()
	if err != nil {
		return failed(err)
	}
	return outcome{Changed: []string{"autoupdate"}, Result: state, Text: "Automatic updates are " + c.args[0] + ".\n"}
}

func orElse(text, other string) string {
	if text == "" {
		return other
	}
	return text
}

func runUpdate(c *call) outcome {
	given := slices.DeleteFunc([]string{flagCheck, flagBack, flagTo, flagUnpin}, func(name string) bool { return !c.has(name) })
	if len(given) > 1 {
		return usage(given[1], given[0]+" and "+given[1]+" do not go together")
	}
	if c.has(flagTo) && !update.IsRelease(c.values[flagTo]) {
		return usage(flagTo, "a version has three numbers, such as 1.4.0")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	run := c.updater()
	switch {
	case c.has(flagUnpin):
		if c.dry() {
			return outcome{Text: "Would follow the releases again.\n"}
		}
		if err := run.Unpin(); err != nil {
			return failed(err)
		}
		return outcome{Changed: []string{"pin"}, Text: "The machine follows the releases again.\n", Next: "fedor autoupdate"}
	case c.has(flagCheck) || c.dry():
		return lookText(run.Look(ctx))
	case c.has(flagBack):
		return updated(run.Back(ctx))
	case c.has(flagTo):
		return updated(run.To(ctx, c.values[flagTo]))
	default:
		return updated(run.Update(ctx))
	}
}

func lookText(result update.Result, err error) outcome {
	if err != nil {
		return failed(err)
	}
	text := "The machine has " + orElse(result.From, "no version") + ". There is no newer release.\n"
	if result.To != "" {
		text = "fedor update would install " + result.To + " over " + orElse(result.From, "nothing") + ".\n"
	}
	if result.Waiting != nil {
		text += "By itself, the machine installs " + result.Waiting.Version + " after " + result.Waiting.From.Local().Format(time.DateTime) + ".\n"
	}
	return outcome{Result: result, Text: text}
}

func updated(result update.Result, err error) outcome {
	if err != nil {
		out := failed(err)
		out.Result = result
		out.Next = "fedor status"
		return out
	}
	if !result.Changed {
		return outcome{Result: result, Text: "The machine has " + result.To + " already.\n"}
	}
	return outcome{Changed: []string{"version"}, Result: result, Text: "The machine uses " + result.To + " now, after " + result.From + ".\n", Next: "fedor status"}
}

// runUpdateEntry serves the services and the other versions.
func runUpdateEntry(args []string, stdout, stderr io.Writer, opt Options) int {
	c := &call{opt: opt, stderr: stderr}
	if out := c.prepare(); out.Err != nil {
		return internalEnd(fmt.Errorf("%s", out.Err.Message), stderr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	var err error
	switch mode := strings.Join(args, " "); mode {
	case update.ModeAbout:
		err = json.NewEncoder(stdout).Encode(update.About{Version: Version, State: update.StateFormat})
	case update.ModeCheck, update.ModeConvert:
		err = json.NewEncoder(stdout).Encode(update.Readable(c.paths, mode == update.ModeConvert))
	case update.ModeSkills:
		_, err = update.PutSkills(c.paths, Version, false)
	case update.ModeAuto:
		err = c.updater().Auto(ctx)
	case update.ModeResume:
		err = c.updater().Resume(ctx)
	default:
		err = fmt.Errorf("%s is an internal entry", update.Entry)
	}
	if err != nil {
		writef(stderr, "%s ", time.Now().UTC().Format(time.RFC3339))
	}
	return internalEnd(err, stderr)
}

// onPath reports whether a shell finds the starter by its name.
func onPath(starter string) bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Join(dir, "fedor") == starter {
			return true
		}
	}
	return false
}
