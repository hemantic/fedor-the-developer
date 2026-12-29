package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/names"
	"github.com/hemantic/fedor-the-developer/internal/setup"
)

// flagSpec is one long flag. A flag without a value placeholder is a switch.
type flagSpec struct {
	Name    string   `json:"name"`
	Value   string   `json:"value,omitempty"`
	About   string   `json:"about"`
	Allowed []string `json:"allowed,omitempty"`
	Default string   `json:"default,omitempty"`
}

// command is one released command. Help, flag parsing, and JSON help all come
// from it.
type command struct {
	Name    string     `json:"name"`
	Args    string     `json:"args,omitempty"`
	About   string     `json:"about"`
	Example string     `json:"example"`
	Flags   []flagSpec `json:"flags"`

	run func(*call) outcome
}

const (
	flagInstance = "--instance"
	flagAll      = "--all"
	flagYes      = "--yes"
	flagDryRun   = "--dry-run"
	flagJSON     = "--json"
	flagHelp     = "--help"
	flagReason   = "--reason"
	flagHarness  = "--harness"
	flagConfig   = "--config"
	flagCI       = "--ci"
	flagNoCI     = "--no-ci"
	flagModel    = "--model"
	flagSlots    = "--max-slots"
	flagAccess   = "--permissions"
	flagUndo     = "--undo"
	flagCancel   = "--cancel"
	flagLabels   = "--take-labels"
	flagRoles    = "--roles"
	flagRolesTo  = "--roles-to"
	flagSessions = "--machine-sessions"
	flagReserve  = "--github-reserve"
	flagImprove  = "--self-improvement"
	flagSources  = "--sources"
	flagCollect  = "--collectors"
	flagDelay    = "--delay"
	flagCheck    = "--check"
	flagBack     = "--back"
	flagTo       = "--to"
	flagUnpin    = "--unpin"
	flagUpdates  = "--autoupdate"
	flagPort     = "--port"
	flagText     = "--text"
)

var (
	specInstance = flagSpec{Name: flagInstance, Value: "name", About: "Instance to use", Default: "the instance of this directory"}
	specAll      = flagSpec{Name: flagAll, About: "Every instance on this machine"}
	specYes      = flagSpec{Name: flagYes, About: "Confirm without a question"}
	specDryRun   = flagSpec{Name: flagDryRun, About: "Show what would change and write nothing"}
	specJSON     = flagSpec{Name: flagJSON, About: "Print one JSON object"}
	specHelp     = flagSpec{Name: flagHelp, About: "Show help; -h is the same"}
	specLabels   = flagSpec{Name: flagLabels, Value: "a,b", About: "Ticket labels that this instance takes, or none"}
	specRoles    = flagSpec{Name: flagRoles, Value: "a,b", About: "Roles that move to this instance: general, landing, ingress"}
	specHarness  = flagSpec{Name: flagHarness, Value: "name", About: "Harness that runs the agent", Allowed: harness.Kinds(), Default: "the only ready one"}

	specSources = flagSpec{Name: flagSources, Value: "a,b", About: "Outside systems whose problems become issues, or none: " + strings.Join(ingress.Sources, ", ")}

	specSessions = flagSpec{Name: flagSessions, Value: "number", About: "How many agent sessions run at once on this machine, for all instances"}

	fleetFlags = []flagSpec{specInstance, specAll, specYes, specDryRun}
	slotFlags  = []flagSpec{specInstance, specDryRun}
)

// commands is the released inventory.
func commands() []command {
	list := []command{
		{Name: "autoupdate", Args: "[on|off]", About: "Show or change whether this machine follows the releases by itself", Example: "fedor autoupdate on --delay 24", Flags: []flagSpec{
			{Name: flagDelay, Value: "hours", About: "How old a release must be; only with on", Default: "24"}, specDryRun,
		}, run: runAutoupdate},
		{Name: "daemon run", About: "Run the dispatcher loop in the foreground", Example: "fedor daemon run --instance example-app-7f3a2c", Flags: []flagSpec{specInstance, {Name: flagCollect, About: "Run the collectors of the instance instead of its dispatcher"}}, run: runDaemon},
		{Name: "dashboard", About: "Show the instances of this machine on a local page, or in the terminal; both only read", Example: "fedor dashboard --text", Flags: []flagSpec{
			{Name: flagPort, Value: "number", About: "Port on this machine; 0 takes a free one", Default: strconv.Itoa(dashboardPort)},
			{Name: flagText, About: "Show the dashboard in this terminal; without a terminal, print it once"},
			{Name: flagInstance, Value: "name", About: "Instance to show; only with --text", Default: "every instance"},
		}, run: runDashboard},
		{Name: "disable", About: "Stop the service and keep it from starting at login", Example: "fedor disable --instance example-app-7f3a2c", Flags: fleetFlags, run: fleet(disable)},
		{Name: "enable", About: "Let the service start at login", Example: "fedor enable --instance example-app-7f3a2c", Flags: fleetFlags, run: fleet(enable)},
		{Name: "handoff", About: "Take the task of this worktree into a chat", Example: "fedor handoff", Flags: slotFlags, run: runHandoff},
		{Name: "help", Args: "[command]", About: "Show the commands or one command", Example: "fedor help init", run: runHelp},
		{Name: "init", About: "Connect the repository of this checkout", Example: "fedor init --harness cursor-cli --config base --no-ci", Flags: []flagSpec{
			specHarness,
			{Name: flagConfig, Value: "choice", About: "Configuration of the process", Allowed: setup.Configs, Default: "ready, when the repository has it"},
			{Name: flagCI, About: "Take the CI that the repository has"},
			{Name: flagNoCI, About: "Leave the CI block off"},
			specLabels, specRoles, specSources, specSessions,
			{Name: flagUpdates, Value: "switch", About: "Let this machine install new releases by itself", Allowed: []string{"on", "off"}, Default: "on"},
			specDryRun,
		}, run: runInit},
		{Name: "land", Args: "<number>", About: "Merge a finished task; the number names the ticket or its pull request", Example: "fedor land 12", Flags: []flagSpec{
			specInstance, {Name: flagCancel, About: "Take the request back"}, specDryRun,
		}, run: runLand},
		{Name: "pause", About: "Stop taking new tickets; the service keeps observing", Example: "fedor pause", Flags: fleetFlags, run: fleet(pause)},
		{Name: "release", About: "Return the task of this worktree to the agent", Example: "fedor release", Flags: slotFlags, run: runRelease},
		{Name: "remove", About: "Remove an instance that has no tasks", Example: "fedor remove --instance example-app-7f3a2c --yes", Flags: []flagSpec{
			specInstance, {Name: flagRolesTo, Value: "name", About: "Instance that gets the roles of this one", Default: "the only other one that is active"}, specYes, specDryRun,
		}, run: runRemove},
		{Name: "resume", About: "Take new tickets again", Example: "fedor resume", Flags: fleetFlags, run: fleet(resume)},
		{Name: "retry", Args: "<issue>", About: "Reset the retries of one task", Example: "fedor retry 12 --reason \"The runner is back\"", Flags: []flagSpec{
			specInstance, {Name: flagReason, Value: "text", About: "Why the retries are reset"}, specDryRun,
		}, run: runRetry},
		{Name: "start", About: "Start the service; claiming stays as it was", Example: "fedor start", Flags: fleetFlags, run: fleet(start)},
		{Name: "status", About: "Show the instances, their services, and their tasks", Example: "fedor status", Flags: []flagSpec{{Name: flagInstance, Value: "name", About: "Show one instance", Default: "every instance"}}, run: runStatus},
		{Name: "stop", About: "Stop the service; agent sessions keep running", Example: "fedor stop", Flags: fleetFlags, run: fleet(stop)},
		{Name: "tune", About: "Continue a setup or change an instance", Example: "fedor tune --max-slots 3", Flags: []flagSpec{
			specInstance, specHarness,
			{Name: flagModel, Value: "name", About: "Model that the harness uses"},
			{Name: flagSlots, Value: "number", About: "How many tasks run at once"},
			specLabels, specRoles, specSources,
			{Name: flagAccess, Value: "mode", About: "What a session may do on this machine", Allowed: []string{"narrow", "full"}},
			specSessions,
			{Name: flagReserve, Value: "percent", About: "Part of the GitHub budget that new tickets leave untouched, for all instances"},
			{Name: flagImprove, Value: "switch", About: "Let the dispatcher work on its own repository once a day", Allowed: []string{"on", "off"}},
			{Name: flagUndo, About: "Take back the last change of the settings, also one that self-heal made"},
			specDryRun,
		}, run: runTune},
		{Name: "tune check", About: "Print the readiness report without starting an agent", Example: "fedor tune check", Flags: []flagSpec{specInstance}, run: runTuneCheck},
		{Name: "update", About: "Install the newest release now", Example: "fedor update --check", Flags: []flagSpec{
			{Name: flagCheck, About: "Show what would be installed"},
			{Name: flagBack, About: "Return to the earlier version and skip the one that is left"},
			{Name: flagTo, Value: "version", About: "Install this version and stay on it"},
			{Name: flagUnpin, About: "Follow the releases again"},
			specDryRun,
		}, run: runUpdate},
		{Name: "why", Args: "<issue>", About: "Explain why a task stands", Example: "fedor why 12", Flags: []flagSpec{specInstance}, run: runWhy},
	}
	for i := range list {
		list[i].Flags = append(slices.Clone(list[i].Flags), specJSON, specHelp)
	}
	return list
}

// find matches the longest command name at the start of args.
func find(args []string) (command, []string, bool) {
	list := commands()
	slices.SortFunc(list, func(a, b command) int { return cmp.Compare(len(b.Name), len(a.Name)) })
	for _, item := range list {
		words := strings.Fields(item.Name)
		if len(args) >= len(words) && slices.Equal(args[:len(words)], words) {
			return item, args[len(words):], true
		}
	}
	return command{}, args, false
}

// parsed is one command line after its flags are known to be legal.
type parsed struct {
	args   []string
	values map[string]string
}

func (p parsed) has(name string) bool { _, ok := p.values[name]; return ok }

func parse(cmd command, args []string) (parsed, *problem) {
	out := parsed{values: map[string]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out.args = append(out.args, args[i+1:]...)
			break
		}
		if arg == "-h" {
			arg = flagHelp
		}
		if !strings.HasPrefix(arg, "-") {
			out.args = append(out.args, arg)
			continue
		}
		name, value, inline := strings.Cut(arg, "=")
		spec, ok := cmd.flag(name)
		if !ok {
			return out, &problem{Code: ExitUsage, Message: fmt.Sprintf("unknown flag %s for fedor %s", name, cmd.Name), Closest: names.Closest(name, cmd.flagNames())}
		}
		if spec.Value != "" && !inline {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return out, &problem{Code: ExitUsage, Message: name + " needs a value", Flag: name}
			}
			i++
			value = args[i]
		}
		if bad := spec.reject(value, inline); bad != "" {
			return out, &problem{Code: ExitUsage, Message: bad, Flag: name}
		}
		out.values[name] = value
	}
	return out, nil
}

func (f flagSpec) reject(value string, inline bool) string {
	switch {
	case f.Value == "" && inline:
		return f.Name + " takes no value"
	case f.Value != "" && value == "":
		return f.Name + " needs a value"
	case len(f.Allowed) > 0 && !slices.Contains(f.Allowed, value):
		return f.Name + " is one of " + strings.Join(f.Allowed, ", ")
	default:
		return ""
	}
}

func (c command) flag(name string) (flagSpec, bool) {
	i := slices.IndexFunc(c.Flags, func(spec flagSpec) bool { return spec.Name == name })
	if i < 0 {
		return flagSpec{}, false
	}
	return c.Flags[i], true
}

func (c command) flagNames() []string {
	var names []string
	for _, spec := range c.Flags {
		names = append(names, spec.Name)
	}
	return names
}

func programHelp() string {
	var out strings.Builder
	out.WriteString("fedor - a dispatcher that takes GitHub issues to pull requests\n\nUsage:\n  fedor <command> [flags]\n\nCommands:\n")
	for _, item := range commands() {
		fmt.Fprintf(&out, "  %-11s %s\n", item.Name, item.About)
	}
	out.WriteString("\nRun 'fedor help <command>' for its flags.\n")
	return out.String()
}

func (c command) help() string {
	var out strings.Builder
	usage := strings.TrimSpace("fedor " + c.Name + " " + c.Args)
	fmt.Fprintf(&out, "%s - %s\n\nUsage:\n  %s [flags]\n\nFlags:\n", c.Name, c.About, usage)
	for _, spec := range c.Flags {
		fmt.Fprintf(&out, "  %-23s %s\n", strings.TrimSpace(spec.Name+" "+placeholder(spec)), spec.About)
		if len(spec.Allowed) > 0 {
			fmt.Fprintf(&out, "  %-23s Allowed: %s\n", "", strings.Join(spec.Allowed, ", "))
		}
		if spec.Default != "" {
			fmt.Fprintf(&out, "  %-23s Default: %s\n", "", spec.Default)
		}
	}
	fmt.Fprintf(&out, "\nExample:\n  %s\n", c.Example)
	return out.String()
}

func placeholder(spec flagSpec) string {
	if spec.Value == "" {
		return ""
	}
	return "<" + spec.Value + ">"
}
