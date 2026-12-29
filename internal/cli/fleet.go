package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/check"
	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/loop"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/rules"
	"github.com/hemantic/fedor-the-developer/internal/setup"
)

// target is one instance that a command works on.
type target struct {
	rec instance.Record
	dir instance.Dir
}

// one selects a single instance, and asks when the directory does not decide.
func (c *call) one() (target, outcome, bool) {
	rec, dir, err := instance.Select(c.paths, c.values[flagInstance], c.opt.Cwd)
	if err == nil {
		return target{rec, dir}, outcome{}, true
	}
	list, listErr := instance.List(c.paths)
	if listErr != nil {
		return target{}, failed(listErr), false
	}
	var names []string
	for _, item := range list {
		names = append(names, item.Name)
	}
	if len(names) == 0 {
		return target{}, outcome{Err: &problem{Code: ExitFail, Message: "no instance exists on this machine"}, Next: "fedor init"}, false
	}
	if c.asks() && !c.has(flagInstance) {
		name, ok := c.ask("Which instance?", names, "")
		if !ok {
			return target{}, cancelled(), false
		}
		return target{list[slices.Index(names, name)], instance.Dir{Home: c.paths, Name: name}}, outcome{}, true
	}
	out := usage(flagInstance, err.Error()+"; the instances are "+strings.Join(names, ", "))
	out.Result = map[string]any{"instances": names}
	return target{}, out, false
}

// action changes one switch of one instance.
type action func(context.Context, *call, target) error

// fleet runs an action on one instance or on all of them.
func fleet(act action) func(*call) outcome {
	return func(c *call) outcome {
		targets, stopped, ok := c.targets()
		if !ok {
			return stopped
		}
		out := outcome{}
		var states []instanceState
		for _, item := range targets {
			if !c.dry() {
				if err := act(context.Background(), c, item); err != nil {
					stopped := failed(err)
					stopped.Err.Message = item.rec.Name + ": " + stopped.Err.Message
					stopped.Changed, stopped.Result = out.Changed, map[string]any{"instances": states}
					return stopped
				}
				out.Changed = append(out.Changed, item.rec.Name)
			}
			state := c.state(item)
			states = append(states, state)
			out.Text += state.line()
		}
		if c.dry() {
			out.Text = "Would " + c.cmd.Name + ":\n" + out.Text
		}
		out.Result = map[string]any{"instances": states}
		out.Next = "fedor status"
		return out
	}
}

func (c *call) targets() ([]target, outcome, bool) {
	if !c.has(flagAll) {
		item, stopped, ok := c.one()
		return []target{item}, stopped, ok
	}
	if c.has(flagInstance) {
		return nil, usage(flagAll, "--all and --instance do not go together"), false
	}
	list, err := instance.List(c.paths)
	if err != nil {
		return nil, failed(err), false
	}
	var targets []target
	var names []string
	for _, rec := range list {
		targets = append(targets, target{rec, instance.Dir{Home: c.paths, Name: rec.Name}})
		names = append(names, rec.Name)
	}
	if c.dry() || len(list) == 0 {
		return targets, outcome{}, true
	}
	stopped, ok := c.confirm("fedor " + c.cmd.Name + " for " + strings.Join(names, ", "))
	return targets, stopped, ok
}

func pause(_ context.Context, _ *call, item target) error {
	return registry.SaveClaiming(item.dir.Claiming(), registry.Claiming{Paused: true})
}

func resume(_ context.Context, _ *call, item target) error {
	if !lock.Live(item.dir.Lock()) {
		return ferr.New(ferr.KindConflict, "the service does not run; start it with fedor start --instance "+item.rec.Name)
	}
	return registry.SaveClaiming(item.dir.Claiming(), registry.Claiming{})
}

// installed refuses commands about a service that was never installed.
func (c *call) installed(item target) error {
	if c.opt.Services.Installed(item.rec.Name) {
		return nil
	}
	return ferr.New(ferr.KindNotFound, "this instance has no service; keep it running with fedor daemon run --instance "+item.rec.Name)
}

func start(ctx context.Context, c *call, item target) error {
	if err := c.installed(item); err != nil {
		return err
	}
	choice, err := registry.LoadService(item.dir.ServiceState())
	if err != nil {
		return err
	}
	if err := c.opt.Services.Start(ctx, item.rec.Name, !choice.Disabled); err != nil {
		return err
	}
	if err := c.machine().Collectors(ctx, item.dir, item.rec, false); err != nil {
		return err
	}
	return c.settle(item, true)
}

func stop(ctx context.Context, c *call, item target) error {
	if err := c.installed(item); err != nil {
		return err
	}
	for _, unit := range c.units(item) {
		if err := c.opt.Services.Stop(ctx, unit); err != nil {
			return err
		}
	}
	return c.settle(item, false)
}

// units are the installed services of an instance.
func (c *call) units(item target) []string {
	units := []string{item.rec.Name}
	if name := machine.Collectors(item.rec.Name); c.opt.Services.Installed(name) {
		units = append(units, name)
	}
	return units
}

// settle waits until the service really runs or really ended.
func (c *call) settle(item target, running bool) error {
	for deadline := time.Now().Add(c.opt.Wait); lock.Live(item.dir.Lock()) != running; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			return ferr.New(ferr.KindProcess, "the service did not change its state; see "+filepath.Join(item.dir.Logs(), "service.log"))
		}
	}
	return nil
}

func enable(ctx context.Context, c *call, item target) error { return c.setEnabled(ctx, item, true) }

func disable(ctx context.Context, c *call, item target) error {
	if err := stop(ctx, c, item); err != nil {
		return err
	}
	return c.setEnabled(ctx, item, false)
}

func (c *call) setEnabled(ctx context.Context, item target, enabled bool) error {
	if err := c.installed(item); err != nil {
		return err
	}
	for _, unit := range c.units(item) {
		if err := c.opt.Services.SetEnabled(ctx, unit, enabled); err != nil {
			return err
		}
	}
	return registry.SaveService(item.dir.ServiceState(), registry.Service{Disabled: !enabled})
}

// runRemove keeps the directory of the instance aside, because its history
// and settings cannot be made again.
func runRemove(c *call) outcome {
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	slots, err := registry.LoadSlots(item.dir.Slots())
	if err != nil {
		return failed(err)
	}
	if len(slots.Slots) > 0 {
		return outcome{Err: &problem{Code: ExitFail, Message: fmt.Sprintf("%s still has %d tasks; finish them, close them, or comment /transfer <instance> on them first", item.rec.Name, len(slots.Slots))}, Next: "fedor status --instance " + item.rec.Name}
	}
	aside := filepath.Join(c.paths.Machine(), "removed", item.rec.Name)
	ctx := context.Background()
	leaving, err := c.machine().Leave(ctx, item.rec, c.values[flagRolesTo])
	if err != nil && !gone(item, err) {
		return failed(err)
	}
	var warnings []string
	if err != nil {
		warnings = append(warnings, "the records of the instance on GitHub stay as they are: "+err.Error())
	}
	roles := ""
	if leaving.Next != "" && len(leaving.Roles) > 0 {
		roles = " The roles " + strings.Join(leaving.Roles, ", ") + " go to " + leaving.Next + "."
	}
	result := map[string]any{"instance": item.rec.Name, "keptAt": aside, "roles": leaving.Roles, "rolesTo": leaving.Next}
	if c.dry() {
		return outcome{Result: result, Warnings: warnings, Text: "Would remove " + item.rec.Name + " and keep its files at " + aside + "." + roles + "\n"}
	}
	if stopped, ok := c.confirm("Removing " + item.rec.Name + "." + roles); !ok {
		return stopped
	}
	if err := c.remove(ctx, item, aside, len(warnings) == 0); err != nil {
		return failed(err)
	}
	return outcome{Changed: []string{item.rec.Name}, Result: result, Warnings: warnings, Text: "Removed " + item.rec.Name + ". Its files are at " + aside + "." + roles + "\n"}
}

// gone reports that the records cannot be read again: the checkout or the
// repository on GitHub does not exist any more.
func gone(item target, err error) bool {
	var stop *setup.Stop
	if errors.As(err, &stop) {
		return false
	}
	_, statErr := os.Stat(item.rec.Checkout)
	return statErr != nil || strings.Contains(strings.ToLower(err.Error()), "repository not found")
}

func (c *call) remove(ctx context.Context, item target, aside string, shared bool) error {
	if c.opt.Services.Installed(item.rec.Name) {
		if err := stop(ctx, c, item); err != nil {
			return err
		}
		for _, unit := range c.units(item) {
			if err := c.opt.Services.Uninstall(ctx, unit); err != nil {
				return err
			}
		}
	}
	if lock.Live(item.dir.Lock()) || lock.Live(item.dir.IngressLock()) {
		return ferr.New(ferr.KindConflict, "the dispatcher still runs in the foreground; stop it first")
	}
	for _, name := range []string{item.rec.Name, machine.Collectors(item.rec.Name)} {
		if err := (machine.Pool{Home: c.paths, Instance: name, Now: time.Now}).Settle(false); err != nil {
			return err
		}
	}
	_ = os.Remove(filepath.Join(c.paths.MachineMetrics(), item.rec.Name+".prom"))
	if shared {
		// It may have taken a ticket before it stopped.
		leaving, err := c.machine().Leave(ctx, item.rec, c.values[flagRolesTo])
		if err != nil {
			return err
		}
		if err := leaving.Forget(ctx); err != nil {
			return err
		}
	}
	// The worktree of the merge queue holds no work. Git would go on listing it
	// after the move. When there is none, git refuses, and nothing is lost.
	_, _ = c.opt.Runner.Run(ctx, item.rec.Checkout, "git", "worktree", "remove", "--force", filepath.Join(item.dir.Worktrees(), landing.Branch))
	if err := os.MkdirAll(filepath.Dir(aside), 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "removed instances", err)
	}
	if err := os.Rename(item.dir.Root(), aside); err != nil {
		return ferr.Wrap(ferr.KindIO, "move the instance aside", err)
	}
	return nil
}

func runRetry(c *call) outcome {
	issue, bad := c.issue()
	if bad != nil {
		return outcome{Err: bad}
	}
	if strings.TrimSpace(c.values[flagReason]) == "" {
		return usage(flagReason, "say why the retries are reset")
	}
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	text := fmt.Sprintf("The retries of issue %d are reset.\n", issue)
	if c.dry() {
		return outcome{Text: fmt.Sprintf("Would reset the retries of issue %d in %s.\n", issue, item.rec.Name)}
	}
	hold, err := lock.Shared(item.dir.StateLock())
	if err != nil {
		return failed(err)
	}
	defer func() { _ = hold.Close() }()
	if _, err := retry.ResetIssue(item.dir.Retries(), item.dir.History(), issue, c.values[flagReason], time.Now()); err != nil {
		return failed(err)
	}
	out := outcome{Changed: []string{"retries"}, Result: map[string]any{"issue": issue, "instance": item.rec.Name}, Text: text}
	if lock.Live(item.dir.Lock()) {
		out.Text += "The task continues on the next heartbeat.\n"
	} else {
		out.Warnings = []string{"the service does not run, so the task continues after it starts"}
	}
	return out
}

// issue reads the one issue number of a command.
func (c *call) issue() (int, *problem) {
	if len(c.args) == 1 {
		if number, err := strconv.Atoi(strings.TrimPrefix(c.args[0], "#")); err == nil && number > 0 {
			return number, nil
		}
	}
	return 0, &problem{Code: ExitUsage, Message: "fedor " + c.cmd.Name + " needs one issue number", next: "fedor help " + c.cmd.Name}
}

func runWhy(c *call) outcome {
	issue, bad := c.issue()
	if bad != nil {
		return outcome{Err: bad}
	}
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	for _, task := range c.state(item).Tasks {
		if task.Issue == issue {
			return outcome{Result: task, Text: task.line()}
		}
	}
	if view, err := c.shared(item); err == nil {
		if claim, ok := view.Claims[issue]; ok && !claim.Ended {
			return outcome{Result: map[string]any{"issue": issue, "instance": claim.Owner}, Text: fmt.Sprintf("  #%d belongs to the instance %s\n", issue, claim.Owner)}
		}
	}
	return outcome{Err: &problem{Code: ExitFail, Message: fmt.Sprintf("%s has no task for issue %d; the issue has no start signal, or its work ended", item.rec.Name, issue)}}
}

func runHandoff(c *call) outcome { return runChat(c, loop.Handoff, "The task is in this chat now.\n") }

func runRelease(c *call) outcome {
	return runChat(c, loop.Release, "The task is back with the agent.\n")
}

func runChat(c *call, change func(loop.StatePaths, string) error, text string) outcome {
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	if c.dry() {
		return outcome{Text: "Would " + c.cmd.Name + " the task of " + c.opt.Cwd + "\n"}
	}
	if err := change(item.dir, c.opt.Cwd); err != nil {
		return failed(err)
	}
	return outcome{Changed: []string{"slot"}, Result: map[string]any{"instance": item.rec.Name}, Text: text}
}

var (
	runLoop       = func(ctx context.Context, svc *loop.Service) error { return svc.Run(ctx) }
	runCollectors = func(ctx context.Context, svc *loop.Service) error { return svc.RunCollectors(ctx) }
)

func runDaemon(c *call) outcome {
	item, stopped, ok := c.one()
	if !ok {
		return stopped
	}
	proc.Inherit()
	svc, err := loop.Open(c.paths, item.rec.Name, c.opt.Cwd, c.opt.Runner)
	if err != nil {
		return failed(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	run, what := runLoop, "dispatcher"
	if c.has(flagCollect) {
		run, what = runCollectors, "collectors"
	}
	writef(c.stderr, "%s loop running for %s\n", what, item.rec.Name)
	err = run(ctx, svc)
	if errors.Is(err, loop.ErrRestart) {
		err = c.restart()
	}
	if err != nil {
		return failed(err)
	}
	return outcome{Result: map[string]any{"instance": item.rec.Name}, Text: "The " + what + " loop ended.\n"}
}

func runTuneCheck(c *call) outcome {
	report := check.Run(context.Background(), check.Input{Home: c.paths, Cwd: c.opt.Cwd, Instance: c.values[flagInstance], Runner: c.opt.Runner})
	out := outcome{Result: report, Text: check.Text(report)}
	if !report.OK {
		out.Err = &problem{Code: ExitFail, Message: "a required item is missing"}
	}
	return out
}

// taskState is one task as fedor status and fedor why show it.
type taskState struct {
	Issue   int    `json:"issue"`
	Phase   string `json:"phase"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	PR      int    `json:"pullRequest,omitempty"`
	Branch  string `json:"branch"`
	Session int    `json:"session,omitempty"`
}

func (t taskState) line() string {
	text := fmt.Sprintf("  #%d %s: %s", t.Issue, t.Phase, t.State)
	if t.PR > 0 {
		text += fmt.Sprintf(", pull request %d", t.PR)
	}
	if t.Reason != "" {
		text += "\n    " + strings.ReplaceAll(t.Reason, "\n", "\n    ")
	}
	return text + "\n"
}

// localState is one instance as the files of this machine describe it.
type localState struct {
	Name       string       `json:"name"`
	Repository string       `json:"repository"`
	Checkout   string       `json:"checkout"`
	Version    string       `json:"version"`
	Running    bool         `json:"running"`
	Claiming   bool         `json:"claiming"`
	AtLogin    bool         `json:"startsAtLogin"`
	Harness    string       `json:"harness"`
	Model      string       `json:"model,omitempty"`
	Places     int          `json:"places"`
	Used       int          `json:"usedPlaces"`
	Heartbeat  *time.Time   `json:"heartbeat"`
	Problem    string       `json:"problem,omitempty"`
	Setup      string       `json:"setup"`
	Declined   []string     `json:"declined"`
	Tasks      []taskState  `json:"tasks"`
	Rules      rules.Report `json:"baseBranchRules"`
	// Idle says why no new ticket is taken, and Skipped names ready tickets
	// that wait.
	Idle         string          `json:"takesNoTickets,omitempty"`
	Skipped      []registry.Skip `json:"skipped"`
	Instructions []string        `json:"instructions"`
	SelfHeal     string          `json:"selfHeal,omitempty"`
	Recovery     string          `json:"recovery,omitempty"`
	TakeLabels   []string        `json:"takeLabels"`
	// Sources says how the last check of each source went. Collecting says
	// that the service which checks them runs.
	Sources    []string `json:"sources"`
	Collecting bool     `json:"collecting"`
	enabled    []string
}

// instanceState is one instance as fedor status shows it.
type instanceState struct {
	localState
	// Roles, Vacant, and Others come from the records on GitHub.
	Roles  []string        `json:"roles"`
	Vacant []string        `json:"rolesWithoutHolder"`
	Others []claims.Member `json:"otherInstances"`
}

func (c *call) state(item target) instanceState {
	return instanceState{localState: c.local(item), Roles: []string{}, Vacant: []string{}, Others: []claims.Member{}}
}

func (c *call) local(item target) localState {
	state := localState{
		Name: item.rec.Name, Repository: item.rec.Repository, Checkout: item.rec.Checkout, Version: item.rec.DispatcherVersion,
		Running: lock.Live(item.dir.Lock()), Declined: item.rec.Declined, Tasks: []taskState{}, Setup: "done", Skipped: []registry.Skip{},
	}
	var problems []string
	note := func(err error) {
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	claiming, err := registry.LoadClaiming(item.dir.Claiming())
	note(err)
	state.Claiming = !claiming.Paused
	choice, err := registry.LoadService(item.dir.ServiceState())
	note(err)
	state.AtLogin = c.opt.Services.Installed(item.rec.Name) && !choice.Disabled
	layers, err := config.Load(config.Source{Instance: item.dir, Base: func(string) (string, bool, error) { return "", false, nil }})
	note(err)
	state.Harness, state.Model, state.Places = layers.Harness.Kind, layers.Harness.Model, layers.Service.MaxSlots
	state.TakeLabels = layers.Service.TakeLabels
	policy, err := registry.LoadPolicy(item.dir.Policy())
	note(err)
	layers.Process = policy.Process
	state.enabled = ingress.Enabled(layers)
	collected, err := ingress.Load(item.dir.Ingress())
	note(err)
	state.Sources, state.Collecting = collected.Text(state.enabled), lock.Live(item.dir.IngressLock())
	if len(state.enabled) > 0 {
		if !state.Collecting {
			problems = append(problems, "the collectors do not run; start them with fedor start --instance "+item.rec.Name)
		} else if collected.Problem != "" {
			problems = append(problems, "the collectors wait: "+collected.Problem)
		}
	}
	saved, err := registry.LoadSetup(item.dir.Setup())
	note(err)
	if saved.Config != "" && !saved.Done {
		state.Setup = "unfinished"
		switch {
		case saved.Merged:
			state.Setup = "is merged; claiming starts when SDLC.md and .fedor/ are compared"
		case saved.PR > 0:
			state.Setup = fmt.Sprintf("waits for the merge of pull request %d", saved.PR)
		}
	}
	beat, err := registry.LoadHeartbeat(item.dir.Heartbeat())
	note(err)
	if !beat.At.IsZero() {
		state.Heartbeat = &beat.At
	}
	if beat.Error != "" {
		problems = append(problems, beat.Error)
	}
	slots, err := registry.LoadSlots(item.dir.Slots())
	note(err)
	state.addTasks(slots)
	state.Rules, err = rules.Load(item.dir.BranchRules())
	note(err)
	healed, err := registry.LoadHeal(item.dir.Heal())
	note(err)
	state.SelfHeal = healed.Result
	recovering := loop.LoadRecovery(item.dir.Recovery())
	state.Recovery = recovering.Result
	if recovering.PID != 0 {
		state.Recovery = "runs now"
	}
	skipped, err := registry.LoadSkipped(item.dir.Skipped())
	note(err)
	state.Idle = skipped.Reason
	state.Skipped = append(state.Skipped, skipped.Tickets...)
	state.Instructions = instructionsOf(item.dir, layers.Service.InstructionsFile)
	state.Problem = strings.Join(problems, "; ")
	return state
}

// shared reads the records that the instances of the repository share.
func (c *call) shared(item target) (*claims.View, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store := claims.Store{Runner: c.opt.Runner, Checkout: item.rec.Checkout, Name: item.rec.Name}
	return store.Read(ctx)
}

// addOthers shows who else serves the repository, on any machine.
func (s *instanceState) addOthers(view *claims.View, err error) {
	if err != nil {
		s.Problem = strings.TrimPrefix(s.Problem+"; the other instances could not be read: "+err.Error(), "; ")
		return
	}
	for _, member := range view.Members(time.Now()) {
		if member.Name == s.Name {
			s.Roles = member.Roles
			continue
		}
		s.Others = append(s.Others, member)
	}
	if len(view.Instances) > 0 {
		s.Vacant = view.Vacant()
	}
}

func (s *localState) addTasks(slots registry.File) {
	for _, item := range slots.Slots {
		s.Tasks = append(s.Tasks, taskOf(item))
	}
	s.Used = loop.Occupying(slots)
	slices.SortFunc(s.Tasks, func(a, b taskState) int { return a.Issue - b.Issue })
}

func taskOf(item registry.Slot) taskState {
	return taskState{Issue: item.Issue, Phase: item.Phase, State: waitText(item), PR: item.PR, Branch: item.Branch, Reason: item.Reason, Session: item.SessionPID}
}

func waitText(item registry.Slot) string {
	switch item.Wait {
	case retry.WaitRunning:
		return "the agent works or the dispatcher prepares and publishes"
	case retry.WaitRetry:
		return "waits for the next try"
	case retry.WaitPerson:
		if item.Phase == "review" {
			return "the pull request waits for a person"
		}
		return "waits for a person"
	case retry.WaitCI:
		return "waits for CI"
	case retry.WaitBaseBroken:
		return "waits until the base branch passes its checks"
	case retry.WaitChat:
		return "a chat holds it"
	case retry.WaitLanding:
		return "waits for the merge"
	default:
		return string(item.Wait)
	}
}

func onOff(value bool, on, off string) string {
	if value {
		return on
	}
	return off
}

func (s instanceState) line() string {
	return fmt.Sprintf("%s  %s, %s, %s, %d of %d places\n", s.Name,
		onOff(s.Running, "running", "stopped"), onOff(s.Claiming, "claiming", "paused"),
		onOff(s.AtLogin, "starts at login", "does not start at login"), s.Used, s.Places)
}

func (s instanceState) others() string {
	names := make([]string, len(s.Others))
	for i, other := range s.Others {
		names[i] = other.Text()
	}
	return strings.Join(names, "\n  other instance ")
}

func (s instanceState) text() string {
	heartbeat := "never"
	if s.Heartbeat != nil {
		heartbeat = s.Heartbeat.Local().Format(time.DateTime)
	}
	out := s.line()
	out += fmt.Sprintf("  repository %s at %s\n  harness %s, version %s, heartbeat %s\n", s.Repository, s.Checkout, strings.TrimSpace(s.Harness+" "+s.Model), s.Version, heartbeat)
	for _, part := range [][2]string{
		{"setup ", strings.TrimSuffix(s.Setup, "done")},
		{"declined ", strings.Join(s.Declined, ", ")},
		{"takes the labels ", strings.Join(s.TakeLabels, ", ")},
		{"has the roles ", strings.Join(s.Roles, ", ")},
		{"other instance ", s.others()},
		{"no instance has the roles ", strings.Join(s.Vacant, ", ")},
		{"problem: ", s.Problem},
		{"recovery of stopped tasks: ", s.Recovery},
		{"last self-heal: ", s.SelfHeal},
		{"source ", strings.Join(s.Sources, "\n  source ")},
		{"instructions ", strings.Join(s.Instructions, ", ")},
		{"takes no new tickets: ", s.Idle},
	} {
		if part[1] != "" {
			out += "  " + part[0] + part[1] + "\n"
		}
	}
	for _, line := range s.Rules.Text() {
		out += "  branch " + s.Rules.BaseBranch + " " + line + "\n"
	}
	for _, task := range s.Tasks {
		out += task.line()
	}
	for _, skip := range s.Skipped {
		out += fmt.Sprintf("  #%d is not taken: %s\n", skip.Issue, skip.Reason)
	}
	return out
}

func runStatus(c *call) outcome {
	var targets []target
	if c.has(flagInstance) {
		item, stopped, ok := c.one()
		if !ok {
			return stopped
		}
		targets = append(targets, item)
	} else {
		list, err := instance.List(c.paths)
		if err != nil {
			return failed(err)
		}
		for _, rec := range list {
			targets = append(targets, target{rec, instance.Dir{Home: c.paths, Name: rec.Name}})
		}
	}
	watch := machine.GitHub{Runner: c.opt.Runner, Home: c.paths, Now: time.Now}
	watch.Use("gh")
	watch.Refresh(context.Background())
	shared := c.fleetState()
	if len(targets) == 0 {
		return outcome{Result: map[string]any{"instances": []instanceState{}, "machine": shared}, Text: "No instance exists on this machine.\n", Next: "fedor init"}
	}
	var states []instanceState
	text := shared.text()
	for _, item := range targets {
		state := c.state(item)
		state.addOthers(c.shared(item))
		states = append(states, state)
		text += state.text()
	}
	return outcome{Result: map[string]any{"instances": states, "machine": shared}, Text: text}
}

// instructionsOf names the files that specialize the agents of an instance.
func instructionsOf(dir instance.Dir, named string) []string {
	files := []string{}
	for _, path := range []string{named, dir.Agents(), dir.Notes()} {
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			files = append(files, path)
		}
	}
	return files
}

// machineState is what all instances share, as fedor status shows it.
type machineState struct {
	MaxSessions     int               `json:"maxSessions"`
	Sessions        []machine.Place   `json:"sessions"`
	Waiting         []machine.Waiter  `json:"waiting"`
	GitHubReserve   int               `json:"githubReserve"`
	GitHub          []machine.Account `json:"github"`
	SelfImprovement string            `json:"selfImprovement"`
	Updates         updateState       `json:"updates"`
	Problem         string            `json:"problem,omitempty"`
}

func (c *call) fleetState() machineState {
	settings, err := machine.LoadSettings(c.paths)
	agents, readErr := machine.Read(c.paths)
	if os.IsNotExist(readErr) {
		readErr = nil
	}
	improve, improveErr := machine.LoadImprove(c.paths)
	state := machineState{
		MaxSessions: settings.MaxSessions, GitHubReserve: settings.GitHubReserve,
		Sessions: append([]machine.Place{}, agents.Places...), Waiting: append([]machine.Waiter{}, agents.Waiting...),
		GitHub: append([]machine.Account{}, machine.Accounts(c.paths)...), SelfImprovement: onOff(settings.SelfImprovement, "on", "off"),
	}
	if improve.Result != "" {
		state.SelfImprovement += ", last time " + improve.At.Local().Format(time.DateTime) + ": " + improve.Result
	}
	updates, updateErr := c.updateState()
	state.Updates = updates
	if err := errors.Join(err, readErr, improveErr, updateErr); err != nil {
		state.Problem = strings.ReplaceAll(err.Error(), "\n", "; ")
	}
	return state
}

func (m machineState) text() string {
	out := fmt.Sprintf("this machine  %d of %d sessions, self-improvement %s\n", len(m.Sessions), m.MaxSessions, m.SelfImprovement) + m.Updates.text()
	for _, place := range m.Sessions {
		what := place.Kind
		if place.Launch != place.Kind {
			what += " on #" + place.Launch
		}
		out += "  " + place.Instance + ": " + what + onOff(place.PID == 0, ", its session is not known yet", "") + "\n"
	}
	for _, waiter := range m.Waiting {
		out += "  " + waiter.Instance + " waits for a place since " + waiter.Since.Local().Format(time.DateTime) + "\n"
	}
	for _, account := range m.GitHub {
		for _, api := range []string{machine.REST, machine.GraphQL} {
			budget := account.APIs[api]
			out += fmt.Sprintf("  GitHub budget of %s, %s: %d of %d until %s\n", account.Name, api, budget.Remaining, budget.Limit, budget.Reset.Local().Format(time.TimeOnly))
		}
	}
	if m.Problem != "" {
		out += "  problem: " + m.Problem + "\n"
	}
	return out
}
