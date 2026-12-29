package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/setup"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// installEntry is what install.sh runs after it has verified the archive. It
// is not an operator command.
const installEntry = "__install"

type installResult struct {
	Version string `json:"version"`
	// Program is the command by its full path.
	Program string `json:"program"`
	// Command says how a shell finds it by its name.
	Command update.Command `json:"command"`
	Skills  []string       `json:"skills"`
	// Harnesses are the ones that could run an agent here.
	Harnesses []string `json:"harnesses"`
	// Application is the checkout that fedor init connects next.
	Application string `json:"application,omitempty"`
}

// runInstall puts this program on the machine. In an application checkout, it
// goes on with fedor init and the same flags.
func runInstall(args []string, stdout, stderr io.Writer, opt Options) int {
	cmd, rest, _ := find(append([]string{"init"}, args...))
	asJSON := slices.Contains(rest, flagJSON)
	show := command{Name: "install"}
	if _, bad := parse(cmd, rest); bad != nil {
		bad.next = "fedor help init"
		return write(show, asJSON, outcome{Err: bad}, stdout, stderr)
	}
	c := &call{cmd: show, opt: opt, stderr: stderr}
	if !asJSON {
		c.steps = &progress{w: stderr, paint: painted(stderr)}
	}
	out := c.prepare()
	var result installResult
	if out.Err == nil {
		result, out = c.install()
	}
	c.steps.end(out.Err == nil)
	if out.Err != nil || result.Application == "" {
		return write(show, asJSON, out, stdout, stderr)
	}
	writef(stderr, "%s", out.Text)
	warn(stderr, painted(stderr), out.Warnings)
	opt.Cwd, opt.Program = result.Application, update.Program(c.paths, result.Version)
	code := RunWith(append([]string{"init"}, args...), stdout, stderr, opt)
	// The questions and answers of fedor init have moved the first hint away.
	if !result.Command.Ready {
		writef(stderr, "%s", c.byName(result.Command))
	}
	return code
}

func (c *call) install() (installResult, outcome) {
	ctx := context.Background()
	result := installResult{Program: update.Starter(c.paths), Skills: []string{}, Harnesses: []string{}}
	if !proc.Available(c.opt.Runner, "git") {
		return result, outcome{Err: &problem{Code: ExitFail, Message: "git is not installed"}, Next: "Install git and run the install command again"}
	}
	if err := c.paths.Writable(); err != nil {
		return result, failed(err)
	}
	before := update.Current(c.paths)
	version, err := update.Adopt(c.paths, c.opt.Program, Version)
	if err != nil {
		return result, failed(err)
	}
	result.Version = version
	if version == before {
		// The version that is installed writes its own skills.
		_, err = c.opt.Runner.Run(ctx, "", update.Program(c.paths, version), update.Entry, update.ModeSkills)
	} else {
		_, err = update.PutSkills(c.paths, version, true)
	}
	out := outcome{Result: &result, Text: "Fedor " + version + " is installed in " + c.paths.Root + ".\n"}
	if err != nil {
		out.Warnings = append(out.Warnings, "the skills were not written: "+err.Error())
	}
	if version == before {
		out.Text = "Fedor " + version + " was installed already.\n"
	} else {
		out.Changed = []string{"version", "skills"}
	}
	skills, _ := update.LoadSkills(c.paths)
	result.Skills = append(result.Skills, skills.Dirs...)
	c.putCommand(&result, &out)
	root, why := setup.Application(ctx, c.opt.Runner, c.opt.Cwd)
	result.Application = root
	if root == "" {
		// With an application, fedor init looks for them itself.
		c.steps.start(setup.StepHarnesses)
		result.Harnesses = append(result.Harnesses, setup.ReadyHarnesses(ctx, c.opt.Runner)...)
		found := "No supported harness is ready yet: Cursor CLI, Claude Code, Codex, or BB.\n"
		if len(result.Harnesses) > 0 {
			found = "Ready harnesses: " + strings.Join(result.Harnesses, ", ") + ".\n"
		}
		out.Text += found + "No repository was connected: " + why + ".\n"
		out.Next = "cd to the local copy of a GitHub repository and run " + result.Program + " init"
	}
	return result, out
}

func (c *call) putCommand(result *installResult, out *outcome) {
	command, err := update.PutCommand(c.paths, update.Shell{Program: os.Getenv("SHELL"), Path: os.Getenv("PATH"), OS: runtime.GOOS})
	result.Command = command
	if err != nil {
		out.Warnings = append(out.Warnings, "setting up the command fedor: "+err.Error())
	}
	if len(command.Changed) > 0 {
		out.Changed = append(out.Changed, "command")
		out.Text += "The command fedor was set up in " + strings.Join(command.Changed, ", ") + ".\n"
	}
	if !command.Ready {
		out.Text += c.byName(command)
	}
}

// byName tells how to run fedor by its name when this terminal does not find
// it yet.
func (c *call) byName(command update.Command) string {
	export := "  export PATH=\"" + filepath.Dir(update.Starter(c.paths)) + ":$PATH\"\n"
	if len(command.Profiles) == 0 {
		return "To run it as fedor, add this to the profile of your shell:\n" + export
	}
	return "New terminals find the command fedor. In this one, run first:\n" + export
}
