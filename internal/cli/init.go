package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/settings"
	"github.com/hemantic/fedor-the-developer/internal/setup"
)

type initResult struct {
	Offer setup.Offer   `json:"offer"`
	Plan  *setup.Plan   `json:"plan,omitempty"`
	Setup *setup.Result `json:"setup,omitempty"`
}

func runInit(c *call) outcome {
	if c.has(flagCI) && c.has(flagNoCI) {
		return usage(flagNoCI, "--ci and --no-ci do not go together")
	}
	c.welcome()
	ctx := context.Background()
	machine := c.machine()
	machine.Another = c.has(flagLabels) || c.has(flagRoles)
	offer, err := machine.Probe(ctx, c.opt.Cwd)
	if err == nil && offer.Existing != "" && !machine.Another && c.asks() {
		answer, ok := c.ask(offer.Repository+" already has the instance "+offer.Existing+". Add another one?", []string{"yes", "no"}, "no")
		if !ok {
			return cancelled()
		}
		if answer == "yes" {
			machine.Another = true
			offer, err = machine.Probe(ctx, c.opt.Cwd)
		}
	}
	if err != nil {
		out := failed(err)
		out.Result = initResult{Offer: offer}
		return out
	}
	if offer.Existing != "" && !machine.Another {
		return outcome{
			Result:   initResult{Offer: offer},
			Warnings: []string{offer.Repository + " already has the instance " + offer.Existing + "; fedor init does not change it. To add another instance, name its tickets with " + flagLabels},
			Next:     "fedor tune --instance " + offer.Existing,
		}
	}
	var warnings []string
	if len(offer.Running) > 0 {
		warnings = append(warnings, "other dispatchers already run on this machine: "+strings.Join(offer.Running, ", "))
	}
	warnings = c.tell(warnings)
	out := c.connect(ctx, machine, offer)
	out.Warnings = append(warnings, out.Warnings...)
	return out
}

// welcome says what the command is about to do.
func (c *call) welcome() {
	if c.has(flagJSON) {
		return
	}
	writef(c.stderr, "\n%s %s\n", c.tint.cyan(c.tint.bold("Fedor")), c.tint.dim(Version))
	writef(c.stderr, "Fedor takes tickets from GitHub and gives them to a coding agent on this machine.\nThis command connects one repository.")
	if c.asks() && (!c.has(flagConfig) || !c.has(flagHarness)) {
		writef(c.stderr, " It creates nothing before you confirm.")
	}
	writef(c.stderr, "\n\n")
}

// tell shows warnings to a person before the questions they matter for. It
// returns the ones that are left for the end of the command.
func (c *call) tell(warnings []string) []string {
	if !c.asks() {
		return warnings
	}
	c.steps.end(true)
	warn(c.stderr, c.tint, warnings)
	return nil
}

func (c *call) choice() setup.Choice {
	choice := setup.Choice{Harness: c.values[flagHarness], Config: c.values[flagConfig], TakeLabels: c.values[flagLabels], Roles: c.values[flagRoles], Sources: c.values[flagSources]}
	if c.has(flagCI) || c.has(flagNoCI) {
		take := c.has(flagCI)
		choice.CI = &take
	}
	return choice
}

func (c *call) connect(ctx context.Context, machine setup.Machine, offer setup.Offer) outcome {
	choice, shared, ok := c.answers(offer)
	if !ok {
		return cancelled()
	}
	plan, err := machine.Decide(ctx, offer, choice)
	if err != nil {
		out := failed(err)
		out.Result = initResult{Offer: offer}
		return out
	}
	result := initResult{Offer: offer, Plan: &plan}
	if c.dry() {
		return outcome{Result: result, Warnings: plan.Warnings, Text: "Would do this:\n\n" + planText(c.shade, offer, plan)}
	}
	if plan.Config == setup.ConfigRefuse {
		if err := machine.Refuse(offer); err != nil {
			return failed(err)
		}
		return outcome{Changed: []string{"refusal"}, Result: result, Text: "The refusal is recorded. No instance was created.\n"}
	}
	asked := !c.has(flagConfig) || !c.has(flagHarness) || choice.TakeLabels != c.values[flagLabels]
	if c.asks() && asked {
		c.steps.end(true)
		writef(c.stderr, "\n")
		plan.Warnings = c.tell(plan.Warnings)
		if stopped, ok := c.agree(planText(c.tint, offer, plan)); !ok {
			return stopped
		}
	}
	if err := machine.TryHarness(ctx, config.Harness{Kind: plan.Harness}); err != nil {
		out := failed(err)
		out.Result = result
		return out
	}
	_, err = machine.TuneMachine(shared)
	var dir instance.Dir
	if err == nil {
		dir, err = machine.Create(offer, plan)
	}
	if err != nil {
		return failed(err)
	}
	out := c.finish(ctx, machine, dir)
	out.Changed = append([]string{"instance"}, out.Changed...)
	out.Warnings = append(plan.Warnings, out.Warnings...)
	if done, ok := out.Result.(setup.Result); ok {
		result.Setup = &done
	}
	out.Result = result
	return out
}

// answers takes the choices from the flags and asks for the open ones.
func (c *call) answers(offer setup.Offer) (setup.Choice, setup.Shared, bool) {
	choice, shared, ok := c.choice(), c.machineFlags(), true
	if c.asks() {
		if choice, ok = c.askChoice(offer, choice); ok {
			shared, ok = c.askShared(shared)
		}
	}
	return choice, shared, ok
}

// askChoice asks only what the flags and the repository leave open.
func (c *call) askChoice(offer setup.Offer, choice setup.Choice) (setup.Choice, bool) {
	if choice.Harness == "" && len(offer.Harnesses) > 1 {
		answer, ok := c.ask("Which harness runs the agent?", offer.Harnesses, "")
		if !ok {
			return choice, false
		}
		choice.Harness = answer
	}
	if len(offer.Instances) > 0 && choice.TakeLabels == "" && choice.Roles == "" {
		var ok bool
		if choice, ok = c.askShare(offer, choice); !ok {
			return choice, false
		}
	}
	if choice.Sources == "" && len(offer.Sources) > 0 {
		answer, ok := c.ask("Which outside systems should become issues here? The repository describes "+strings.Join(offer.Sources, ", ")+". Write them with commas.", nil, setup.None)
		if !ok {
			return choice, false
		}
		choice.Sources = answer
	}
	if choice.Config != "" || offer.Config == setup.ConfigReady {
		return choice, true
	}
	answer, ok := c.choose(configQuestion(offer), configOptions(offer.Config), offer.Config)
	choice.Config = answer
	return choice, ok
}

func configQuestion(offer setup.Offer) string {
	lead := "This repository does not describe its process yet.\n"
	if len(offer.Found) > 0 {
		lead = "Found in the repository: " + shortFound(offer.Found) + ".\nFedor also needs a description of the process that it can read: " + offer.NotReady + ".\n"
	}
	return lead + "How should Fedor work with this repository?"
}

// configOptions leaves out the kind of configuration that does not fit: the
// repository either has something to build on or it does not.
func configOptions(offered string) []option {
	first := option{setup.ConfigBase, "Set up the standard process of Fedor in a pull request"}
	if offered == setup.ConfigFromRepository {
		first = option{setup.ConfigFromRepository, "Keep your labels, CI, and files; add what is missing"}
	}
	return []option{
		first,
		{setup.ConfigMinimal, "No new files or labels, no CI; takes open tickets at once"},
		{setup.ConfigRefuse, "Do not connect this repository"},
	}
}

// shortFound counts the labels instead of naming them.
func shortFound(found []string) string {
	var out []string
	labels := 0
	for _, item := range found {
		if strings.HasPrefix(item, "the label ") {
			labels++
			continue
		}
		out = append(out, item)
	}
	if labels > 0 {
		out = append(out, fmt.Sprintf("labels that fit (%d)", labels))
	}
	return strings.Join(out, ", ")
}

// askShared asks about the whole machine when it gets its first instance.
func (c *call) askShared(shared setup.Shared) (setup.Shared, bool) {
	list, _ := instance.List(c.paths)
	if len(list) > 0 {
		return shared, true
	}
	if shared.MaxSessions == "" {
		now := strconv.Itoa(c.fleetState().MaxSessions)
		answer, ok := c.ask("How many agent sessions may run at once on this machine, for all its repositories?", nil, now)
		if !ok {
			return shared, false
		}
		if answer != now {
			shared.MaxSessions = answer
		}
	}
	if shared.AutoUpdate == "" {
		answer, ok := c.ask("Should this machine install new releases of Fedor by itself, a day after they appear?", []string{"on", "off"}, "on")
		if !ok {
			return shared, false
		}
		if answer == "off" {
			shared.AutoUpdate = answer
		}
	}
	return shared, true
}

// askShare asks what a new instance takes from the ones that already work.
func (c *call) askShare(offer setup.Offer, choice setup.Choice) (setup.Choice, bool) {
	text := "These instances already serve " + offer.Repository + ":\n"
	for _, member := range offer.Instances {
		text += "  " + member.Text() + "\n"
	}
	var ok bool
	if choice.TakeLabels, ok = c.ask(text+"Which ticket labels does the new one take? Write them with commas.", nil, setup.None); !ok {
		return choice, false
	}
	choice.Roles, ok = c.ask("Which roles move to it? They are "+strings.Join(claims.Roles, ", ")+". Write them with commas.", nil, setup.None)
	return choice, ok
}

// planText groups a plan by where it changes something.
func planText(p paint, offer setup.Offer, plan setup.Plan) string {
	var remote []string
	if len(plan.Files) > 0 {
		remote = append(remote, "open a pull request to "+offer.BaseBranch+" with "+strings.Join(slices.Sorted(maps.Keys(plan.Files)), ", "))
	}
	if len(plan.Labels) > 0 {
		remote = append(remote, "create the labels "+strings.Join(plan.Labels, ", "))
	}
	text := p.bold("Plan for "+offer.Repository) + p.dim(" (configuration "+plan.Config+")") + "\n"
	text += section(p, "On GitHub", p.green("+"), remote)
	text += section(p, "On this machine", p.green("+"), []string{"install and start a service that runs " + plan.Harness})
	return text + section(p, "Then Fedor will", p.cyan("-"), planWork(offer, plan))
}

func section(p paint, title, mark string, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return "  " + p.bold(title) + "\n    " + mark + " " + strings.Join(lines, "\n    "+mark+" ") + "\n"
}

// planWork says how the instance will work after the setup.
func planWork(offer setup.Offer, plan setup.Plan) []string {
	lines := []string{"take tickets at once"}
	if len(plan.Files) > 0 {
		lines[0] = "take tickets only after you merge the pull request"
	}
	if len(plan.TakeLabels) > 0 {
		lines = append(lines, "take the tickets with the labels "+strings.Join(plan.TakeLabels, ", "))
	}
	if len(plan.Roles) > 0 {
		lines = append(lines, "take over the roles "+strings.Join(plan.Roles, ", "))
	}
	if len(plan.Sources) > 0 {
		lines = append(lines, "open issues about problems in "+strings.Join(plan.Sources, ", "))
	}
	switch {
	case plan.CI && plan.Config == setup.ConfigReady:
		lines = append(lines, "wait for the CI that .fedor/process.json names")
	case plan.CI:
		lines = append(lines, "wait for CI: workflow "+offer.CI.Workflow+", job "+offer.CI.Job)
	default:
		lines = append(lines, "not wait for CI and not merge; you merge on GitHub")
	}
	return lines
}

// finish runs what is left of the setup and says what comes next.
func (c *call) finish(ctx context.Context, machine setup.Machine, dir instance.Dir) outcome {
	result, changed, warnings, err := machine.Continue(ctx, dir)
	if err != nil {
		out := failed(err)
		out.Changed, out.Warnings, out.Result = changed, warnings, result
		out.Next = "fedor tune --instance " + dir.Name
		return out
	}
	c.steps.end(true)
	out := outcome{Changed: changed, Result: result, Warnings: warnings, Next: "fedor status --instance " + dir.Name}
	out.Text = c.shade.green("The instance "+dir.Name+" is ready.") + "\n"
	if result.PR > 0 {
		out.Text = "\n" + out.Text + c.pullText(result)
		out.Next, out.told = "review and merge the setup pull request "+result.URL, true
	}
	return out
}

// pullText says what a person does with the setup pull request.
func (c *call) pullText(result setup.Result) string {
	p := c.shade
	steps := []string{"Check that " + strings.Join(result.Files, ", ") + " describe how your team works."}
	if slices.Contains(result.Files, "SDLC.md") {
		steps = append(steps, "Add your own rules to SDLC.md if some are missing. Labels, the base branch, and CI\n     must stay the same in SDLC.md and .fedor/process.json.")
	}
	if slices.Contains(result.Files, ".fedor/project.json") {
		steps = append(steps, "Name the commands that prepare, format, and check the code in .fedor/project.json.")
	}
	steps = append(steps, "Merge the pull request. Fedor takes no tickets before that.")
	text := "\n" + p.bold("One thing is left for you: the setup pull request") + "\n  " + p.cyan(result.URL) + "\n\n"
	for i, step := range steps {
		text += "  " + p.cyan(strconv.Itoa(i+1)+".") + " " + step + "\n"
	}
	return text + "\nAfter the merge, look at the work with: " + p.cyan("fedor status --instance "+result.Instance) + "\n"
}

// shared are the settings of the whole machine in this call.
func (c *call) machineFlags() setup.Shared {
	return setup.Shared{MaxSessions: c.values[flagSessions], GitHubReserve: c.values[flagReserve], SelfImprovement: c.values[flagImprove], AutoUpdate: c.values[flagUpdates]}
}

// tuneMachine changes what belongs to no single instance.
func (c *call) tuneMachine() outcome {
	if c.dry() {
		return outcome{Text: "Would change the settings of this machine.\n"}
	}
	changed, err := c.machine().TuneMachine(c.machineFlags())
	if err != nil {
		return failed(err)
	}
	return outcome{Changed: changed, Result: c.fleetState(), Text: "The settings of this machine are written.\n", Next: "fedor status"}
}

func runTune(c *call) outcome {
	ofInstance := slices.ContainsFunc([]string{flagInstance, flagHarness, flagModel, flagSlots, flagAccess, flagLabels, flagRoles, flagSources, flagUndo}, c.has)
	if c.machineFlags() != (setup.Shared{}) && !ofInstance {
		return c.tuneMachine()
	}
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	return c.tuneInstance(item)
}

func (c *call) tuneInstance(item target) outcome {
	state, err := registry.LoadSetup(item.dir.Setup())
	if err != nil {
		return failed(err)
	}
	if c.has(flagUndo) {
		return c.undo(item)
	}
	settings := setup.Settings{Harness: c.values[flagHarness], Model: c.values[flagModel], Permissions: c.values[flagAccess], MaxSlots: c.values[flagSlots], TakeLabels: c.values[flagLabels], Roles: c.values[flagRoles], Sources: c.values[flagSources]}
	unfinished := state.Config != "" && !state.Done
	if settings == (setup.Settings{}) && !unfinished && c.asks() {
		var ok bool
		if settings, ok = c.askSettings(c.state(item)); !ok {
			return cancelled()
		}
	}
	if c.dry() {
		return outcome{Result: map[string]any{"instance": c.state(item), "set": settings}, Text: "Would change " + item.rec.Name + ".\n"}
	}
	if c.has(flagRoles) && c.asks() {
		if stopped, ok := c.agree("The roles " + settings.Roles + " move to " + item.rec.Name + ". The instance that has them now stops this work."); !ok {
			return stopped
		}
	}
	machine := c.machine()
	changed, err := c.tuneBoth(machine, item.dir, settings)
	if err != nil {
		out := failed(err)
		out.Changed = changed
		return out
	}
	out := outcome{Text: "The settings of " + item.rec.Name + " are written.\n", Result: c.state(item), Next: "fedor status --instance " + item.rec.Name}
	if unfinished {
		out = c.finish(context.Background(), machine, item.dir)
	}
	out.Changed = append(changed, out.Changed...)
	return out
}

// tuneBoth writes the settings of the machine and of one instance.
func (c *call) tuneBoth(machine setup.Machine, dir instance.Dir, settings setup.Settings) ([]string, error) {
	changed, err := machine.TuneMachine(c.machineFlags())
	if err != nil {
		return nil, err
	}
	own, err := machine.Tune(context.Background(), dir, settings)
	return append(changed, own...), err
}

// undo takes back the last change of the settings that is still in effect.
func (c *call) undo(item target) outcome {
	for _, name := range []string{flagHarness, flagModel, flagSlots, flagAccess, flagLabels, flagRoles, flagSources, flagSessions, flagReserve, flagImprove} {
		if c.has(name) {
			return usage(flagUndo, flagUndo+" goes without "+name)
		}
	}
	change, ok := settings.Latest(item.dir)
	if !ok {
		return outcome{Changed: []string{}, Result: c.state(item), Text: "There is no change to take back.\n"}
	}
	text := strings.Join(change.Changed, ", ") + " from " + change.At.Local().Format(time.DateTime) + ", made by " + change.By
	if c.dry() {
		return outcome{Result: change, Text: "Would take back " + text + ".\n"}
	}
	if err := settings.Undo(item.dir, change); err != nil {
		return failed(err)
	}
	if item.rec.DispatcherVersion != "" {
		// The sources may be on or off again.
		if err := c.machine().Collectors(context.Background(), item.dir, item.rec, false); err != nil {
			return failed(err)
		}
	}
	return outcome{Changed: change.Changed, Result: c.state(item), Text: "Took back " + text + ".\n", Next: "fedor status --instance " + item.rec.Name}
}

func (c *call) askSettings(now instanceState) (setup.Settings, bool) {
	var settings setup.Settings
	questions := []struct {
		text    string
		allowed []string
		current string
		dest    *string
	}{
		{"Which harness runs the agent?", harness.Kinds(), now.Harness, &settings.Harness},
		{"Which model should it use? \"default\" keeps the harness's own choice.", nil, onOff(now.Model != "", now.Model, "default"), &settings.Model},
		{"How many tasks may run at once?", nil, fmt.Sprint(now.Places), &settings.MaxSlots},
		{"Which ticket labels does it take? Write them with commas.", nil, onOff(len(now.TakeLabels) > 0, strings.Join(now.TakeLabels, ", "), setup.None), &settings.TakeLabels},
		{"Which outside systems should become issues? They are " + strings.Join(ingress.Sources, ", ") + ". Write them with commas.", nil, onOff(len(now.enabled) > 0, strings.Join(now.enabled, ", "), setup.None), &settings.Sources},
	}
	for _, question := range questions {
		answer, ok := c.ask(question.text, question.allowed, question.current)
		if !ok {
			return settings, false
		}
		if answer != question.current {
			*question.dest = answer
		}
	}
	return settings, true
}
