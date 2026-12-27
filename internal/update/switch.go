package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/service"
)

// Entry is the internal entry of the program for everything that an update
// starts by itself. It is not an operator command.
const Entry = "__update"

// The modes of the internal entry.
const (
	// ModeAuto looks for a release and installs it when it may.
	ModeAuto = "auto"
	// ModeResume finishes a switch whose process died.
	ModeResume = "resume"
	// ModeAbout prints the version of a program.
	ModeAbout = "about"
	// ModeCheck reads the settings and the state of every instance.
	ModeCheck = "check"
	// ModeSkills writes the skills of this version.
	ModeSkills = "skills"
	// ModeConvert also writes them in the form of this version.
	ModeConvert = "convert"
)

// Limits are the times of a switch.
type Limits struct {
	// Hold is how long the services may take to stop writing.
	Hold time.Duration
	// Verify is how long the new version may take to read its state.
	Verify time.Duration
	// Poll is how often their answers are read.
	Poll time.Duration
}

// DefaultLimits are the times that the plan names.
var DefaultLimits = Limits{Hold: 10 * time.Minute, Verify: 10 * time.Minute, Poll: time.Second}

// maxStarts is how often a new version may begin to look at its state without
// finishing.
const maxStarts = 3

// Updater changes the version of the machine.
type Updater struct {
	Home     home.Paths
	Runner   proc.Runner
	Services service.Manager
	Now      func() time.Time
	Limits   Limits
	OS, Arch string
}

// switchTo moves the machine from one installed version to another. The caller
// holds the update lock.
func (u Updater) switchTo(ctx context.Context, state *State, version string, back bool) error {
	old := Current(u.Home)
	txn := &Txn{
		ID: u.Now().UTC().Format("20060102T150405.000000000"), Old: old, New: version, Previous: Previous(u.Home),
		Step: StepBarrier, Since: u.Now(), Expected: running(u.Home), Back: back,
	}
	_ = os.Remove(startsFile(u.Home))
	if err := writeName(recoverFile(u.Home), old); err != nil {
		return err
	}
	state.Txn = txn
	if err := save(u.Home, *state); err != nil {
		return err
	}
	if err := u.held(ctx, *txn); err != nil {
		return u.abort(state, err)
	}
	if err := u.convert(ctx, state); err != nil {
		return u.abort(state, err)
	}
	// The files of the version come first. A service that starts now holds,
	// because the step still says so.
	err := activate(u.Home, old, version)
	if err == nil {
		txn.Step, txn.Since = StepVerifying, u.Now()
		err = save(u.Home, *state)
	}
	if err != nil {
		return u.abort(state, err)
	}
	return u.finish(ctx, state)
}

// running lists the services of the machine that run now.
func running(paths home.Paths) []Unit {
	out := []Unit{}
	list, _ := instance.List(paths)
	for _, rec := range list {
		for _, unit := range []Unit{{Instance: rec.Name}, {Instance: rec.Name, Collectors: true}} {
			if live(paths, unit) {
				out = append(out, unit)
			}
		}
	}
	return out
}

func live(paths home.Paths, unit Unit) bool {
	dir := instance.Dir{Home: paths, Name: unit.Instance}
	if unit.Collectors {
		return lock.Live(dir.IngressLock())
	}
	return lock.Live(dir.Lock())
}

func (n Unit) name() string {
	if n.Collectors {
		return machine.Collectors(n.Instance)
	}
	return n.Instance
}

// await asks done again and again until it answers or the time is over.
func (u Updater) await(ctx context.Context, limit time.Duration, done func() (bool, error)) error {
	for deadline := u.Now().Add(limit); ; {
		ok, err := done()
		if ok || err != nil {
			return err
		}
		if u.Now().After(deadline) {
			return errLate
		}
		select {
		case <-ctx.Done():
			return ferr.Wrap(ferr.KindProcess, "the update was interrupted", ctx.Err())
		case <-time.After(u.Limits.Poll):
		}
	}
}

var errLate = ferr.New(ferr.KindProcess, "no answer in time")

// held waits until no service writes any more. One that ended writes nothing.
func (u Updater) held(ctx context.Context, txn Txn) error {
	late := ""
	err := u.await(ctx, u.Limits.Hold, func() (bool, error) {
		for _, unit := range txn.Expected {
			if LoadAnswer(u.Home, unit, txn.ID).Stage != StageHeld && live(u.Home, unit) {
				late = unit.name()
				return false, nil
			}
		}
		return true, nil
	})
	if err == errLate {
		return ferr.New(ferr.KindProcess, late+" did not stop its work in time")
	}
	return err
}

// finish waits for the new version and keeps it, or brings the old one back.
func (u Updater) finish(ctx context.Context, state *State) error {
	txn := *state.Txn
	late := ""
	limit := txn.Since.Add(u.Limits.Verify).Sub(u.Now())
	err := u.await(ctx, limit, func() (bool, error) {
		late = ""
		for _, unit := range txn.Expected {
			ready, err := u.verified(txn, unit)
			if err != nil {
				return false, err
			}
			if !ready {
				late = unit.name()
			}
		}
		return late == "", nil
	})
	if ctx.Err() != nil {
		// The next process goes on from here.
		return err
	}
	if err == errLate {
		err = ferr.New(ferr.KindProcess, late+" did not get ready in time")
	}
	if err != nil {
		return u.rollBack(ctx, state, err)
	}
	return u.commit(state)
}

// verified reports whether a service works with the new version. An error means
// that it never will.
func (u Updater) verified(txn Txn, unit Unit) (bool, error) {
	answer := LoadAnswer(u.Home, unit, txn.ID)
	switch {
	case answer.Version == "" && answer.Stage == StageHeld:
		// It runs from a checkout, which an update does not touch.
		return true, nil
	case answer.Version == txn.New && answer.Stage == StageVerified:
		return true, nil
	case answer.Version == txn.New && answer.Problem != "":
		return false, ferr.New(ferr.KindConfig, unit.name()+" cannot work with it: "+answer.Problem)
	case answer.Version == txn.New && answer.Starts >= maxStarts, starts(u.Home, txn.New, unit) > maxStarts:
		return false, ferr.New(ferr.KindProcess, fmt.Sprintf("%s started %d times and did not get ready", unit.name(), maxStarts))
	}
	// Somebody may have ended a service that ran in a terminal.
	return !live(u.Home, unit) && !u.Services.Installed(unit.name()), nil
}

func (u Updater) commit(state *State) error {
	txn := *state.Txn
	if txn.Back {
		state.skip(txn.Old)
	}
	state.Skipped = slices.DeleteFunc(state.Skipped, func(version string) bool { return version == txn.New })
	state.Txn, state.Failure, state.Waiting = nil, nil, nil
	if err := save(u.Home, *state); err != nil {
		return err
	}
	u.clean(txn)
	// Skills are a help for people. The switch stands without them.
	_, _ = u.Runner.Run(context.Background(), "", Program(u.Home, txn.New), Entry, ModeSkills)
	return nil
}

func (s *State) skip(version string) {
	if !slices.Contains(s.Skipped, version) {
		s.Skipped = append(s.Skipped, version)
	}
}

// clean removes what only an unfinished switch needs.
func (u Updater) clean(txn Txn) {
	_ = os.Remove(recoverFile(u.Home))
	_ = os.Remove(startsFile(u.Home))
	needed := []string{Current(u.Home), Previous(u.Home), txn.Old, txn.New}
	list, _ := instance.List(u.Home)
	for _, rec := range list {
		slots, _ := registry.LoadSlots(instance.Dir{Home: u.Home, Name: rec.Name}.Slots())
		for _, item := range slots.Slots {
			for _, session := range item.Sessions {
				needed = append(needed, session.Version)
			}
		}
	}
	prune(u.Home, needed)
}

// abort ends a switch before the new version was active.
func (u Updater) abort(state *State, cause error) error { return u.restore(state, cause) }

// rollBack brings the old version and its files back. GitHub, the worktrees,
// and what the sessions wrote stay as they are.
func (u Updater) rollBack(ctx context.Context, state *State, cause error) error {
	txn := *state.Txn
	state.Txn.Step = StepRollingBack
	state.Failure = &Failure{Version: txn.New, Reason: cause.Error(), At: u.Now()}
	state.skip(txn.New)
	if err := save(u.Home, *state); err != nil {
		return err
	}
	if err := u.restore(state, cause); state.Txn != nil {
		return err
	}
	u.revive(ctx, txn)
	return cause
}

// restore makes the old version current again and ends the switch.
func (u Updater) restore(state *State, cause error) error {
	txn := *state.Txn
	if txn.Kept {
		if err := u.bringBack(txn); err != nil {
			return err
		}
	}
	if txn.Previous != "" {
		if err := writeName(previousFile(u.Home), txn.Previous); err != nil {
			return err
		}
	}
	if err := writeName(currentFile(u.Home), txn.Old); err != nil {
		return err
	}
	state.Txn = nil
	if err := save(u.Home, *state); err != nil {
		state.Txn = &txn
		return err
	}
	_ = os.Remove(recoverFile(u.Home))
	return cause
}

// revive restarts the services that hang in the version that failed. The
// others see by themselves that the machine uses another version.
func (u Updater) revive(ctx context.Context, txn Txn) {
	stuck := func(unit Unit) bool {
		answer := LoadAnswer(u.Home, unit, txn.ID)
		return u.Services.Installed(unit.name()) && (answer.Version != txn.Old || !live(u.Home, unit))
	}
	_ = u.await(ctx, u.Limits.Hold/20, func() (bool, error) { return !slices.ContainsFunc(txn.Expected, stuck), nil })
	for _, unit := range txn.Expected {
		if !stuck(unit) {
			continue
		}
		choice, _ := registry.LoadService(instance.Dir{Home: u.Home, Name: unit.Instance}.ServiceState())
		_ = u.Services.Stop(ctx, unit.name())
		_ = u.Services.Start(ctx, unit.name(), !choice.Disabled)
	}
}

// Resume finishes a switch whose process died. It does nothing while another
// process works on it.
func (u Updater) Resume(ctx context.Context) error {
	hold, ok, err := lock.Try(lockPath(u.Home))
	if err != nil || !ok {
		return err
	}
	defer func() { _ = hold.Close() }()
	state, err := Load(u.Home)
	if err != nil {
		return err
	}
	return u.resume(ctx, &state)
}

func (u Updater) resume(ctx context.Context, state *State) error {
	interrupted := ferr.New(ferr.KindProcess, "the update was interrupted")
	if state.Txn == nil {
		_ = os.Remove(recoverFile(u.Home))
		return nil
	}
	switch state.Txn.Step {
	case StepBarrier:
		_ = u.abort(state, interrupted)
	case StepVerifying:
		_ = u.finish(ctx, state)
	case StepRollingBack:
		_ = u.rollBack(ctx, state, ferr.New(ferr.KindProcess, state.Failure.Reason))
	}
	if state.Txn != nil {
		return ferr.New(ferr.KindProcess, "the switch to "+state.Txn.New+" is not finished")
	}
	return nil
}

// Orphaned reports that a switch is open and that no process works on it.
func Orphaned(paths home.Paths) bool {
	hold, ok, err := lock.Try(lockPath(paths))
	if err != nil || !ok {
		return false
	}
	_ = hold.Close()
	return true
}

func snapshotDir(paths home.Paths, txn Txn) string {
	return filepath.Join(paths.Machine(), "updates", txn.ID)
}

// kept reports whether a file belongs to the state of a service. The other ones
// describe running processes.
func kept(name string) bool {
	return strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, "lock.json") && !strings.HasSuffix(name, "update.json") && name != "heartbeat.json"
}

// stateFiles lists the settings and the state of the machine and of every
// instance, relative to ~/.fedor.
func stateFiles(paths home.Paths) []string {
	out := []string{}
	list, _ := instance.List(paths)
	dirs := []string{}
	for _, rec := range list {
		dir := instance.Dir{Home: paths, Name: rec.Name}
		dirs = append(dirs, dir.Settings(), dir.State())
	}
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if entry.Type().IsRegular() && kept(entry.Name()) {
				name, _ := filepath.Rel(paths.Root, filepath.Join(dir, entry.Name()))
				out = append(out, name)
			}
		}
	}
	return append(out, filepath.Join("machine", "settings.json"))
}
