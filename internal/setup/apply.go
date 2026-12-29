package setup

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/service"
	"github.com/hemantic/fedor-the-developer/internal/settings"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// Choice is every answer that fedor init needs.
type Choice struct {
	Harness string
	Config  string
	// CI is nil when nobody answered. Then an existing CI is taken.
	CI *bool
	// TakeLabels and Roles are lists with commas, or None. Empty means that
	// nobody answered.
	TakeLabels string
	Roles      string
	Sources    string
}

// Plan is what a choice would do.
type Plan struct {
	Harness  string            `json:"harness"`
	Config   string            `json:"config"`
	CI       bool              `json:"ci"`
	Files    map[string]string `json:"files"`
	Labels   []string          `json:"labels"`
	Declined []string          `json:"declined"`
	// TakeLabels are the labels of the tickets that the instance takes, and
	// Roles are the roles of the repository that move to it.
	TakeLabels []string `json:"takeLabels"`
	Roles      []string `json:"roles"`
	// Sources are the outside systems whose problems become issues.
	Sources  []string `json:"sources"`
	Warnings []string `json:"-"`
}

// Decide checks a choice against the offer. It writes nothing.
func (m Machine) Decide(ctx context.Context, offer Offer, choice Choice) (Plan, error) {
	m.step("Preparing the plan")
	plan := Plan{Harness: choice.Harness, Config: choice.Config, Files: map[string]string{}, Labels: []string{}, Declined: []string{}, TakeLabels: []string{}, Roles: []string{}, Sources: []string{}}
	if choice.Config != ConfigRefuse {
		if err := m.decideShare(offer, choice, &plan); err != nil {
			return plan, err
		}
	}
	if plan.Harness == "" && len(offer.Harnesses) == 1 {
		plan.Harness = offer.Harnesses[0]
	}
	if plan.Harness == "" {
		return plan, &Stop{Reason: ReasonUsage, Flag: "--harness", Message: "several harnesses are ready: " + strings.Join(offer.Harnesses, ", ")}
	}
	if !slices.Contains(offer.Harnesses, plan.Harness) {
		return plan, &Stop{Reason: ReasonFailed, Flag: "--harness", Message: plan.Harness + " is not ready", Next: "Install it, log in, and run fedor init again"}
	}
	if plan.Config == "" && offer.Config == ConfigReady {
		plan.Config = ConfigReady
	}
	if choice.Sources != "" {
		found, err := scope(instance.Dir{}, m.baseReader(ctx, offer))
		if err != nil {
			return plan, err
		}
		plan.Sources = words(choice.Sources)
		if err := m.checkSources(ctx, nil, config.Harness{Kind: plan.Harness}, found, plan.Sources); err != nil {
			return plan, err
		}
	}
	return m.decideConfig(ctx, offer, choice, plan)
}

func (m Machine) decideConfig(ctx context.Context, offer Offer, choice Choice, plan Plan) (Plan, error) {
	switch plan.Config {
	case ConfigReady:
		if offer.Config != ConfigReady {
			return plan, &Stop{Reason: ReasonFailed, Flag: "--config", Message: "the repository has no ready configuration: " + offer.NotReady, Next: "Choose --config " + offer.Config}
		}
		text, _ := m.baseFile(ctx, offer, ".fedor/process.json")
		process, _ := config.ParseProcess(text)
		plan.CI = process.CI.Enabled
		if choice.CI != nil && *choice.CI != plan.CI {
			plan.Warnings = append(plan.Warnings, "the repository's own configuration decides about CI; change .fedor/process.json and SDLC.md to change it")
		}
		return plan, nil
	case ConfigMinimal:
		plan.Declined = []string{instance.DeclinedLabels, "ci"}
		return plan, nil
	case ConfigBase, ConfigFromRepository:
		return m.decideFiles(ctx, offer, choice, plan)
	case ConfigRefuse:
		return plan, nil
	default:
		return plan, &Stop{Reason: ReasonUsage, Flag: "--config", Message: "choose the configuration; the offer is " + offer.Config + "; the repository has no ready one: " + offer.NotReady}
	}
}

func (m Machine) decideFiles(ctx context.Context, offer Offer, choice Choice, plan Plan) (Plan, error) {
	plan.CI = offer.CI != nil
	if choice.CI != nil {
		plan.CI = *choice.CI
	}
	if plan.CI && offer.CI == nil {
		return plan, &Stop{Reason: ReasonFailed, Flag: "--no-ci", Message: "the repository has no CI that runs on pull requests", Next: "Add a workflow that runs on pull requests, or use --no-ci"}
	}
	if plan.CI && offer.CI.Job == "" {
		return plan, &Stop{Reason: ReasonUsage, Flag: "--no-ci", Message: "the workflow " + offer.CI.Workflow + " has never run, so its job is unknown", Next: "Run the workflow once, or use --no-ci"}
	}
	if plan.CI && len(offer.CI.OtherJobs) > 0 {
		plan.Warnings = append(plan.Warnings, "CI counts as passed when the job "+offer.CI.Job+" passes. Fedor does not wait for "+strings.Join(offer.CI.OtherJobs, ", ")+". If one of them ends later, name it as ci.job in .fedor/process.json of the setup pull request")
	}
	if !plan.CI {
		plan.Declined = append(plan.Declined, "ci")
	}
	files, labels, warnings := m.files(ctx, offer, plan.CI)
	plan.Files = files
	plan.Labels = append(plan.Labels, labels...)
	plan.Warnings = append(plan.Warnings, warnings...)
	return plan, offer.remote.err
}

// Create makes the instance directory with everything the rest of the setup
// needs, so an interrupted setup continues from it.
func (m Machine) Create(offer Offer, plan Plan) (instance.Dir, error) {
	name, err := instance.NewName(offer.Repository)
	if err != nil {
		return instance.Dir{}, err
	}
	dir, err := instance.Create(m.Home, instance.Record{Name: name, Repository: offer.Repository, Checkout: offer.Checkout, Declined: plan.Declined})
	if err != nil {
		return dir, err
	}
	err = errors.Join(
		writeJSON(dir.HarnessJSON(), map[string]string{"kind": plan.Harness}),
		registry.SaveClaiming(dir.Claiming(), registry.Claiming{Paused: true, Setup: true}),
		registry.SaveSetup(dir.Setup(), registry.Setup{Config: plan.Config, Base: offer.BaseBranch, Files: plan.Files, Labels: plan.Labels, Roles: plan.Roles}),
		settings.Merge(dir.ServiceJSON(), map[string]any{"takeLabels": plan.TakeLabels}),
		settings.Merge(dir.IngressJSON(), sourceSwitches(plan.Sources)),
	)
	if err == nil && plan.Config == ConfigMinimal {
		err = m.remember(firstRunFile, offer.id, string(sdlc.RecordMinimal(m.Authorization(offer.id), true)))
	}
	return dir, err
}

// Result is how the setup ended.
type Result struct {
	Instance string `json:"instance"`
	PR       int    `json:"pullRequest,omitempty"`
	// URL is the page of that pull request, and Files are the files in it.
	URL      string   `json:"pullRequestUrl,omitempty"`
	Files    []string `json:"-"`
	Running  bool     `json:"running"`
	Claiming bool     `json:"claiming"`
}

// Continue does what is left of the setup. Each step looks at what already
// exists, so it can run again after an interruption.
func (m Machine) Continue(ctx context.Context, dir instance.Dir) (Result, []string, []string, error) {
	result := Result{Instance: dir.Name}
	rec, _, err := instance.Load(m.Home, dir.Name)
	if err != nil {
		return result, nil, nil, err
	}
	state, err := registry.LoadSetup(dir.Setup())
	if err != nil {
		return result, nil, nil, err
	}
	changed, err := m.createLabels(ctx, rec, state)
	if err != nil {
		return result, changed, nil, err
	}
	if len(state.Files) > 0 && state.PR == 0 {
		m.step("Opening the setup pull request")
		if state.PR, err = m.openPull(ctx, dir, rec, state); err != nil {
			return result, changed, nil, err
		}
		changed = append(changed, "setup-pr")
		if err := registry.SaveSetup(dir.Setup(), state); err != nil {
			return result, changed, nil, err
		}
	}
	if result.PR = state.PR; result.PR > 0 {
		result.URL = "https://github.com/" + rec.Repository + "/pull/" + strconv.Itoa(result.PR)
		result.Files = slices.Sorted(maps.Keys(state.Files))
	}
	m.step("Checking that this checkout can hold worktrees")
	if err := m.tryWorktree(ctx, dir, rec, state.Base); err != nil {
		return result, changed, nil, err
	}
	roles, err := m.TakeRoles(ctx, dir, rec, state.Roles)
	if err != nil {
		return result, changed, nil, err
	}
	changed = append(changed, roles...)
	deployed, warnings, err := m.Deploy(ctx, dir, rec)
	if err != nil {
		return result, changed, warnings, err
	}
	result.Running = deployed
	if deployed {
		changed = append(changed, "service")
	}
	if state.PR == 0 {
		if err := registry.SaveClaiming(dir.Claiming(), registry.Claiming{}); err != nil {
			return result, changed, warnings, err
		}
		state.Done = true
		result.Claiming = true
	}
	return result, changed, warnings, registry.SaveSetup(dir.Setup(), state)
}

func (m Machine) createLabels(ctx context.Context, rec instance.Record, state registry.Setup) ([]string, error) {
	changed := []string{}
	if len(state.Labels) == 0 {
		return changed, nil
	}
	m.step("Creating the labels")
	client := m.client(rec.Repository)
	present, err := client.Labels(ctx)
	if err != nil {
		return changed, err
	}
	names := sdlc.ConfiguredLabels(defaultProcess().Labels)
	for _, name := range state.Labels {
		if slices.Contains(present, name) {
			continue
		}
		about := ""
		if i := slices.Index(names, name); i >= 0 {
			about = labelAbout[i]
		}
		if err := client.CreateLabel(ctx, name, "5319e7", about); err != nil {
			return changed, err
		}
		changed = append(changed, "label "+name)
	}
	return changed, nil
}

const pullBody = `This connects the repository to a Fedor dispatcher.

- ` + "`SDLC.md`" + ` describes the process in words. It is the source.
- ` + "`.fedor/process.json`" + ` holds the same process as values that the dispatcher reads.
- ` + "`.fedor/project.json`" + ` names the commands that prepare a worktree, format, and check the work before it is published. Fill in the ones this repository has.

The dispatcher starts to take tickets after this is merged.
`

// openPull publishes the files in one pull request from a worktree of its own.
func (m Machine) openPull(ctx context.Context, dir instance.Dir, rec instance.Record, state registry.Setup) (int, error) {
	client := m.client(rec.Repository)
	branch := registry.SetupBranch(dir.Name)
	pulls, err := client.Pulls(ctx, []string{branch})
	if err != nil {
		return 0, err
	}
	if pull, ok := safety.CurrentPull(pulls, 1); ok {
		return pull.Number, nil
	}
	tree := filepath.Join(dir.State(), "setup-worktree")
	m.dropTree(ctx, rec.Checkout, tree)
	defer m.dropTree(ctx, rec.Checkout, tree)
	if err := m.git(ctx, rec.Checkout, "worktree", "add", "--quiet", "--detach", tree, "origin/"+state.Base); err != nil {
		return 0, err
	}
	names := slices.Sorted(maps.Keys(state.Files))
	for _, name := range names {
		path := filepath.Join(tree, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return 0, ferr.Wrap(ferr.KindIO, "setup files", err)
		}
		if err := os.WriteFile(path, []byte(state.Files[name]), 0o644); err != nil {
			return 0, ferr.Wrap(ferr.KindIO, "setup files", err)
		}
	}
	steps := [][]string{
		append([]string{"add", "--force", "--"}, names...),
		{"commit", "--quiet", "--no-verify", "-m", "Connect the repository to Fedor"},
		{"push", "--quiet", "--no-verify", "--force", "origin", "HEAD:refs/heads/" + branch},
	}
	for _, step := range steps {
		if err := m.git(ctx, tree, step...); err != nil {
			return 0, err
		}
	}
	return client.CreatePR(ctx, "Connect the repository to Fedor", pullBody, branch, state.Base, false)
}

func (m Machine) git(ctx context.Context, dir string, args ...string) error {
	_, err := m.Runner.Run(ctx, dir, "git", args...)
	return err
}

func (m Machine) dropTree(ctx context.Context, checkout, tree string) {
	_ = m.git(ctx, checkout, "worktree", "remove", "--force", tree)
}

// tryWorktree proves that this checkout can hold the worktrees of tasks.
func (m Machine) tryWorktree(ctx context.Context, dir instance.Dir, rec instance.Record, base string) error {
	tree := filepath.Join(dir.State(), "trial-worktree")
	m.dropTree(ctx, rec.Checkout, tree)
	defer m.dropTree(ctx, rec.Checkout, tree)
	return m.git(ctx, rec.Checkout, "worktree", "add", "--quiet", "--detach", tree, "origin/"+base)
}

// Deploy makes sure that the machine has a version of fedor, starts the service
// of the instance with it, and waits for its first heartbeat.
func (m Machine) Deploy(ctx context.Context, dir instance.Dir, rec instance.Record) (bool, []string, error) {
	m.step("Starting the service and waiting for its first sign of life")
	version, err := update.Adopt(m.Home, m.Program, m.Version)
	if err != nil {
		return false, nil, err
	}
	rec.DispatcherVersion = version
	if err := instance.Save(dir, rec); err != nil {
		return false, nil, err
	}
	if !m.Services.Supported() {
		return false, []string{"this system has no supported service manager; keep the dispatcher running with: " + update.Starter(m.Home) + " daemon run --instance " + rec.Name}, nil
	}
	choice, err := registry.LoadService(dir.ServiceState())
	if err != nil {
		return false, nil, err
	}
	since := time.Now()
	err = m.runService(ctx, service.Spec{
		Name: rec.Name, Args: []string{"daemon", "run", "--instance", rec.Name}, Program: update.Starter(m.Home),
		Checkout: rec.Checkout, Log: filepath.Join(dir.Logs(), "service.log"), Path: m.Path,
	}, !choice.Disabled)
	if err == nil {
		err = m.Collectors(ctx, dir, rec, true)
	}
	if err != nil {
		return false, nil, err
	}
	return m.verify(dir, since)
}

func (m Machine) verify(dir instance.Dir, since time.Time) (bool, []string, error) {
	for deadline := time.Now().Add(m.Wait); ; time.Sleep(50 * time.Millisecond) {
		beat, err := registry.LoadHeartbeat(dir.Heartbeat())
		if err == nil && beat.At.After(since) {
			if beat.Error != "" {
				return true, []string{"the service reports: " + beat.Error}, nil
			}
			return true, nil, nil
		}
		if time.Now().After(deadline) {
			return false, nil, ferr.New(ferr.KindProcess, "the service gave no heartbeat; see "+filepath.Join(dir.Logs(), "service.log"))
		}
	}
}

// DefaultModel as a model name leaves the choice to the harness.
const DefaultModel = "default"

// Settings are the instance parameters that fedor tune changes.
type Settings struct {
	Harness     string
	Model       string
	Permissions string
	MaxSlots    string
	// TakeLabels and Roles are lists with commas, or None.
	TakeLabels string
	Roles      string
	// Sources is a list with commas, or None.
	Sources string
}

// Tune writes the given parameters. A value that the settings do not accept
// leaves the files as they were. The earlier files stay in the history.
func (m Machine) Tune(ctx context.Context, dir instance.Dir, in Settings) ([]string, error) {
	if in == (Settings{}) {
		return nil, nil
	}
	if in.Harness != "" && !slices.Contains(ReadyHarnesses(ctx, m.Runner), in.Harness) {
		return nil, &Stop{Reason: ReasonFailed, Flag: "--harness", Message: in.Harness + " is not ready", Next: "Install it, log in, and run fedor tune again"}
	}
	roles, err := readRoles(in.Roles)
	if err != nil {
		return nil, err
	}
	rec, _, err := instance.Load(m.Home, dir.Name)
	if err != nil {
		return nil, err
	}
	harness, next, err := m.tuneHarness(ctx, dir, rec, in)
	if err != nil {
		return nil, err
	}
	sources, err := m.tuneSources(ctx, dir, rec, next, in.Sources)
	if err != nil {
		return nil, err
	}
	service, changed, err := in.service()
	if err != nil {
		return nil, err
	}
	if len(changed) == 0 {
		return m.TakeRoles(ctx, dir, rec, roles)
	}
	err = settings.Apply(dir, settings.Change{At: time.Now(), By: settings.ByPerson, Changed: changed}, func() error {
		return cmp.Or(settings.Merge(dir.HarnessJSON(), harness), settings.Merge(dir.ServiceJSON(), service), settings.Merge(dir.IngressJSON(), sources))
	})
	if err != nil {
		return nil, err
	}
	if in.Sources != "" && rec.DispatcherVersion != "" {
		if err := m.Collectors(ctx, dir, rec, false); err != nil {
			return changed, err
		}
	}
	taken, err := m.TakeRoles(ctx, dir, rec, roles)
	return append(changed, taken...), err
}

// service returns the new service settings and the names of everything that
// changes.
func (in Settings) service() (map[string]any, []string, error) {
	values := map[string]any{}
	var changed []string
	for _, item := range []struct{ key, value string }{{"kind", in.Harness}, {"model", in.Model}, {"permissions", in.Permissions}, {"sources", in.Sources}} {
		if item.value != "" {
			changed = append(changed, item.key)
		}
	}
	if in.MaxSlots != "" {
		number, err := strconv.Atoi(in.MaxSlots)
		if err != nil || number < 1 {
			return nil, nil, &Stop{Reason: ReasonUsage, Flag: "--max-slots", Message: "--max-slots needs a number above zero"}
		}
		values["maxSlots"] = number
		changed = append(changed, "maxSlots")
	}
	if in.TakeLabels != "" {
		values["takeLabels"] = words(in.TakeLabels)
		changed = append(changed, "takeLabels")
	}
	return values, changed, nil
}

// tuneHarness returns the new values of the harness settings, and the harness
// that they give, after a trial run with it. Another harness starts without the
// command, the arguments, and the models of the earlier one.
func (m Machine) tuneHarness(ctx context.Context, dir instance.Dir, rec instance.Record, in Settings) (map[string]any, config.Harness, error) {
	values := map[string]any{}
	if in.Harness == "" && in.Model == "" && in.Permissions == "" {
		return values, config.Harness{}, nil
	}
	layers, err := config.Load(config.Source{Checkout: rec.Checkout, Instance: dir})
	if err != nil {
		return nil, config.Harness{}, err
	}
	next := layers.Harness
	if in.Harness != "" && in.Harness != next.Kind {
		next.Command, next.ExtraArgs, next.Model, next.StrongerModel = "", nil, "", ""
		values["command"], values["extraArgs"], values["model"], values["strongerModel"] = "", []string{}, "", ""
		if next.ReviewKind == "" {
			values["reviewModel"] = ""
		}
	}
	for _, item := range []struct {
		key, value string
		dest       *string
	}{{"kind", in.Harness, &next.Kind}, {"model", in.Model, &next.Model}, {"permissions", in.Permissions, &next.Permissions}} {
		if item.value == "" {
			continue
		}
		if item.value == DefaultModel && item.key == "model" {
			item.value = ""
		}
		*item.dest, values[item.key] = item.value, item.value
	}
	return values, next, m.TryHarness(ctx, next)
}

// Shared are the settings of the whole machine that fedor can change. An empty
// value changes nothing.
type Shared struct {
	MaxSessions     string
	GitHubReserve   string
	SelfImprovement string
	AutoUpdate      string
}

// TuneMachine writes the given settings of the machine.
func (m Machine) TuneMachine(in Shared) ([]string, error) {
	values, err := machine.LoadSettings(m.Home)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, item := range []struct {
		flag, value, key string
		least            int
		dest             *int
	}{
		{"--machine-sessions", in.MaxSessions, "maxSessions", 1, &values.MaxSessions},
		{"--github-reserve", in.GitHubReserve, "githubReserve", 0, &values.GitHubReserve},
	} {
		if item.value == "" {
			continue
		}
		number, err := strconv.Atoi(item.value)
		if err != nil || number < item.least || item.key == "githubReserve" && number > 100 {
			return nil, &Stop{Reason: ReasonUsage, Flag: item.flag, Message: item.flag + " does not take " + item.value}
		}
		*item.dest = number
		changed = append(changed, item.key)
	}
	if in.SelfImprovement != "" {
		values.SelfImprovement = in.SelfImprovement == "on"
		changed = append(changed, "selfImprovement")
	}
	if in.AutoUpdate != "" {
		values.Update.Auto = in.AutoUpdate == "on"
		changed = append(changed, "autoupdate")
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return changed, machine.SaveSettings(m.Home, values)
}
