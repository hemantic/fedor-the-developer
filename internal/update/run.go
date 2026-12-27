package update

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// CheckEvery is the time between two looks at the releases.
const CheckEvery = time.Hour

// Result is what an update command did.
type Result struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Changed means that the machine uses another version now.
	Changed bool     `json:"changed"`
	Waiting *Waiting `json:"waiting,omitempty"`
}

// locked runs one operation of an operator or of a service. An interrupted
// switch is finished first.
func (u Updater) locked(ctx context.Context, run func(*State) error) error {
	hold, ok, err := lock.Try(lockPath(u.Home))
	if err != nil {
		return err
	}
	if !ok {
		return ferr.New(ferr.KindConflict, "another update runs on this machine")
	}
	defer func() { _ = hold.Close() }()
	state, err := Load(u.Home)
	if err != nil {
		return err
	}
	if Current(u.Home) == "" {
		return ferr.New(ferr.KindNotFound, "no version is installed on this machine")
	}
	if err := u.resume(ctx, &state); err != nil {
		return err
	}
	return run(&state)
}

// Due reports whether a service should look for releases now.
func Due(paths home.Paths, now time.Time) bool {
	_, ok := due(paths, now)
	return ok
}

func due(paths home.Paths, now time.Time) (time.Duration, bool) {
	settings, err := machine.LoadSettings(paths)
	if err != nil || !settings.Update.Auto || settings.Update.Pin != "" || !IsRelease(Current(paths)) {
		return 0, false
	}
	state, err := Load(paths)
	return time.Duration(settings.Update.DelayHours) * time.Hour, err == nil && state.Txn == nil && !now.Before(state.Checked.Add(CheckEvery))
}

// Auto looks for a release and installs it after its delay.
func (u Updater) Auto(ctx context.Context) error {
	return u.locked(ctx, func(state *State) error {
		delay, ok := due(u.Home, u.Now())
		if !ok {
			return nil
		}
		state.Checked, state.Problem = u.Now(), ""
		version, waiting, err := u.choose(ctx, *state, delay)
		if err == nil && version != "" {
			err = u.install(ctx, state, version, false)
		}
		state.Waiting = waiting
		if err != nil && state.Txn == nil {
			state.Problem = err.Error()
			_ = save(u.Home, *state)
			return err
		}
		if state.Txn != nil {
			return err
		}
		return save(u.Home, *state)
	})
}

func (u Updater) choose(ctx context.Context, state State, delay time.Duration) (string, *Waiting, error) {
	list, err := u.releases(ctx)
	if err != nil {
		return "", nil, err
	}
	version, waiting := newest(list, Current(u.Home), state.Skipped, delay, u.Now())
	return version, waiting, nil
}

// install brings a version to the machine and switches to it.
func (u Updater) install(ctx context.Context, state *State, version string, back bool) error {
	if err := u.fetch(ctx, version); err != nil {
		return err
	}
	about, err := askAbout(ctx, u.Runner, Program(u.Home, version))
	if err != nil {
		return err
	}
	if about.State < StateFormat {
		return ferr.New(ferr.KindConflict, "the version "+version+" cannot read what this one has written, so work would be lost; the machine stays on "+Current(u.Home))
	}
	found, err := doubts(ctx, u.Runner, Program(u.Home, version), ModeCheck)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		u.ask(ctx, state, version, found[0])
		return ferr.New(ferr.KindConfig, "the version "+version+" cannot use the settings of "+found[0].place()+": "+found[0].Text)
	}
	if err := u.switchTo(ctx, state, version, back); err != nil {
		return err
	}
	u.answered(ctx, state)
	return nil
}

func (d Doubt) place() string {
	if d.Instance == "" {
		return "this machine"
	}
	return d.Instance
}

// ask opens one issue in the repository of the instance whose settings need a
// decision. It names no path and no other repository.
func (u Updater) ask(ctx context.Context, state *State, version string, doubt Doubt) {
	if state.Question != nil && state.Question.Version == version && state.Question.Text == doubt.Text {
		return
	}
	u.answered(ctx, state)
	question := &Question{Version: version, Instance: doubt.Instance, Text: doubt.Text}
	state.Question = question
	list, _ := instance.List(u.Home)
	i := max(0, slices.IndexFunc(list, func(rec instance.Record) bool { return rec.Name == doubt.Instance }))
	if i < len(list) {
		rec := list[i]
		question.Repository = rec.Repository
		client := clientOf(u, rec.Repository)
		number, err := client.CreateIssue(ctx, "Fedor cannot update to "+version, "The version "+version+" of Fedor cannot use a setting of this dispatcher and needs a decision:\n\n"+
			"> "+strings.ReplaceAll(doubt.Text, "\n", "\n> ")+"\n\nThe dispatcher keeps working on its present version. After the setting is corrected, the next check installs the new one and closes this issue. `fedor update` does it at once.\n\n<!-- fedor-update:"+version+" -->")
		if err == nil {
			question.Issue = number
			policy, _ := registry.LoadPolicy(instance.Dir{Home: u.Home, Name: rec.Name}.Policy())
			if label := policy.Process.Labels.NeedsInput; label != "" && !rec.NoLabels() {
				_ = client.AddLabel(ctx, number, label)
			}
		}
	}
	_ = save(u.Home, *state)
}

// answered closes the issue of a question that no longer stands.
func (u Updater) answered(ctx context.Context, state *State) {
	if state.Question == nil {
		return
	}
	if state.Question.Issue > 0 && clientOf(u, state.Question.Repository).CloseIssue(ctx, state.Question.Issue) != nil {
		// The next check tries it again.
		return
	}
	state.Question = nil
	_ = save(u.Home, *state)
}

func clientOf(u Updater, repository string) github.Client {
	owner, name, _ := strings.Cut(repository, "/")
	return github.Client{Runner: u.Runner, Owner: owner, Repo: name}
}

// Look says which version an update would install now, and changes nothing.
func (u Updater) Look(ctx context.Context) (Result, error) {
	state, err := Load(u.Home)
	out := Result{From: Current(u.Home)}
	if err != nil {
		return out, err
	}
	out.To, _, err = u.choose(ctx, state, 0)
	if err != nil {
		return out, err
	}
	settings, err := machine.LoadSettings(u.Home)
	if err != nil {
		return out, err
	}
	_, out.Waiting, err = u.choose(ctx, state, time.Duration(settings.Update.DelayHours)*time.Hour)
	return out, err
}

// Update installs the newest release without the delay.
func (u Updater) Update(ctx context.Context) (Result, error) {
	out := Result{From: Current(u.Home)}
	settings, err := machine.LoadSettings(u.Home)
	if err != nil {
		return out, err
	}
	if settings.Update.Pin != "" {
		return out, ferr.New(ferr.KindConflict, "the machine stays on "+settings.Update.Pin+" until fedor update --unpin")
	}
	err = u.locked(ctx, func(state *State) error {
		version, _, err := u.choose(ctx, State{}, 0)
		if err != nil {
			return err
		}
		out.To = version
		if version == "" {
			out.To = out.From
			return nil
		}
		return u.install(ctx, state, version, false)
	})
	out.Changed = err == nil && out.To != out.From
	return out, err
}

// To installs one version and stays on it.
func (u Updater) To(ctx context.Context, version string) (Result, error) {
	out := Result{From: Current(u.Home), To: version}
	err := u.locked(ctx, func(state *State) error {
		if version != Current(u.Home) {
			if err := u.install(ctx, state, version, false); err != nil {
				return err
			}
			out.Changed = true
		}
		return u.pin(version)
	})
	return out, err
}

// Unpin follows the releases again.
func (u Updater) Unpin() error { return u.pin("") }

func (u Updater) pin(version string) error {
	settings, err := machine.LoadSettings(u.Home)
	if err != nil {
		return err
	}
	settings.Update.Pin = version
	return machine.SaveSettings(u.Home, settings)
}

// Back returns to the earlier version. The one that is left is not installed
// again by itself.
func (u Updater) Back(ctx context.Context) (Result, error) {
	out := Result{From: Current(u.Home), To: Previous(u.Home)}
	if out.To == "" || out.To == out.From {
		return out, ferr.New(ferr.KindNotFound, "this machine has no earlier version")
	}
	err := u.locked(ctx, func(state *State) error { return u.install(ctx, state, out.To, true) })
	out.Changed = err == nil
	return out, err
}

// SetAuto changes whether and how late the machine follows the releases.
func SetAuto(paths home.Paths, auto bool, delay string) error {
	settings, err := machine.LoadSettings(paths)
	if err != nil {
		return err
	}
	settings.Update.Auto = auto
	if delay != "" {
		hours, err := strconv.Atoi(delay)
		if err != nil {
			return ferr.New(ferr.KindUsage, "the delay is a number of hours")
		}
		settings.Update.DelayHours = hours
	}
	return machine.SaveSettings(paths, settings)
}
