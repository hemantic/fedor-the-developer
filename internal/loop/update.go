package loop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// ErrRestart ends a loop whose machine uses another version now. The caller
// starts the program again in the same process.
var ErrRestart = ferr.New(ferr.KindConflict, "the machine uses another version now")

const (
	// jobsLimit is how long jobs may go on after an update asked for quiet. A
	// job that is cut off starts again, as after any restart.
	jobsLimit = 2 * time.Minute
	// orphanAfter is how long a switch may stand before a service looks whether
	// its process still lives.
	orphanAfter = 30 * time.Second
	updatePoll  = time.Second
)

func (s *Service) unit() update.Unit {
	return update.Unit{Instance: s.Dir.Name, Collectors: s.collects}
}

// admitted returns nil when the loop may work. While the machine switches its
// version, it stays inside and writes nothing but its own answer.
func (s *Service) admitted(ctx context.Context) error {
	cut := false
	rested := s.now()
	for {
		state, err := update.Load(s.Home)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			s.holdBeat(err.Error())
		} else if state.Txn == nil {
			return s.after(cut)
		} else if s.outdatedIn(*state.Txn) {
			return ErrRestart
		} else {
			cut = s.join(*state.Txn) || cut
			rested = s.resumeOrphan(*state.Txn, rested)
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.holdPoll):
		}
	}
}

// after decides whether this process may go on when no switch is open.
func (s *Service) after(cut bool) error {
	current := update.Current(s.Home)
	if cut || s.version != "" && current != "" && current != s.version {
		return ErrRestart
	}
	return nil
}

// outdatedIn reports whether another version has to take part in the switch.
func (s *Service) outdatedIn(txn update.Txn) bool {
	switch txn.Step {
	case update.StepVerifying:
		return s.version == txn.Old
	case update.StepRollingBack:
		return s.version == txn.New
	case update.StepBarrier:
	}
	return false
}

// join does what the switch expects of this service now. It reports whether
// jobs were cut off.
func (s *Service) join(txn update.Txn) bool {
	if txn.Step == update.StepVerifying && s.version == txn.New {
		s.verify(txn.ID)
		return false
	}
	cut := s.settle()
	s.answer(update.Answer{Txn: txn.ID, Stage: update.StageHeld})
	return cut
}

// resumeOrphan looks now and then whether the process of the switch still lives, and
// starts another one when it does not.
func (s *Service) resumeOrphan(txn update.Txn, rested time.Time) time.Time {
	if s.now().Sub(rested) <= orphanAfter {
		return rested
	}
	if update.Orphaned(s.Home) {
		s.startUpdate(update.Program(s.Home, txn.Old), update.ModeResume)
	}
	return s.now()
}

func (s *Service) holdBeat(problem string) {
	if !s.collects {
		_ = registry.SaveHeartbeat(s.Dir.Heartbeat(), registry.Heartbeat{At: s.now(), Error: problem})
	}
}

// answer tells the update what this service did. An answer that is there
// already is not written again.
func (s *Service) answer(answer update.Answer) {
	answer.Version = s.version
	if update.LoadAnswer(s.Home, s.unit(), answer.Txn) != answer {
		s.logFailure(update.SaveAnswer(s.Home, s.unit(), answer))
	}
}

// settle waits for the jobs. It reports whether some were cut off.
func (s *Service) settle() bool {
	done := make(chan struct{})
	go func() {
		s.jobs.wait.Wait()
		close(done)
	}()
	select {
	case <-done:
		return s.jobs.unread()
	case <-time.After(s.settleLimit):
		s.stopJobs()
		<-done
		return true
	}
}

// unread reports whether a job ended and no tick has seen its result.
func (b *jobBoard) unread() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.done) > 0
}

// verify looks whether this version can work with what the last one left: the
// tasks, their sessions, and the results that nobody has read. It asks nobody
// outside, so an outage there does not count against the version.
func (s *Service) verify(txn string) {
	answer := update.LoadAnswer(s.Home, s.unit(), txn)
	if answer.Version == s.version && (answer.Stage == update.StageVerified || answer.Problem != "") {
		return
	}
	starts := 1
	if answer.Version == s.version {
		starts += answer.Starts
	}
	s.answer(update.Answer{Txn: txn, Stage: update.StageStarting, Starts: starts})
	next := update.Answer{Txn: txn, Stage: update.StageVerified, Starts: starts}
	if err := update.ReadState(s.Dir); err != nil {
		next.Stage, next.Problem = update.StageStarting, err.Error()
	}
	s.answer(next)
}

// stepUpdate starts the look for a new release once an hour. It runs in a
// process of its own, because the switch ends this one.
func (s *Service) stepUpdate() {
	if s.version == "" || s.limited() || s.now().Sub(s.updateTried) < 10*time.Minute || !update.Due(s.Home, s.now()) {
		return
	}
	s.updateTried = s.now()
	s.startUpdate(update.Program(s.Home, s.version), update.ModeAuto)
}

// startUpdate starts a process that outlives this service.
func (s *Service) startUpdate(program, mode string) {
	path := update.Log(s.Home)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	log, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.logFailure(err)
		return
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(program, update.Entry, mode)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		s.logFailure(err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// noteVersion keeps the version in the record of the instance true.
func (s *Service) noteVersion() {
	if s.version == "" || s.version == s.Record.DispatcherVersion {
		return
	}
	s.Record.DispatcherVersion = s.version
	s.logFailure(instance.Save(s.Dir, s.Record))
}
