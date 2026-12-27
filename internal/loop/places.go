package loop

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/slot"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

const noPlace = "waits for a free place: the sessions of this machine are at their limit"

// pool is this instance's view of the places on the machine.
func (s *Service) pool(layers config.Layers) machine.Pool {
	tick := time.Duration(layers.Service.TickIntervalMs) * time.Millisecond
	if s.collects {
		return machine.Pool{Home: s.Home, Instance: machine.Collectors(s.Dir.Name), Own: 1, Now: s.now, Patience: 2*time.Duration(layers.Service.IngressTickIntervalMs)*time.Millisecond + time.Minute}
	}
	return machine.Pool{Home: s.Home, Instance: s.Dir.Name, Own: layers.Service.MaxSlots, Now: s.now, Patience: 3*tick + time.Minute}
}

// place reserves the right to run one session. Without it the caller tries
// again on a later tick, and the instance keeps its turn.
func (s *Service) place(in stepInput, launch, kind string) bool {
	got, err := s.pool(in.layers).Take(launch, kind)
	if err != nil {
		s.placeErr = "no session starts: " + err.Error()
	}
	s.waiting = s.waiting || !got
	return got
}

// occupy ties the reserved place to the process of the session.
func (s *Service) occupy(in stepInput, launch string, session *harness.Session) {
	if err := s.pool(in.layers).Started(launch, session.PID, session.Started); err != nil {
		s.placeErr = err.Error()
	}
}

func kindOf(item registry.Slot) string {
	switch item.Phase {
	case phasePlan:
		return machine.KindPlan
	case phaseCheck:
		return machine.KindReview
	default:
		return machine.KindWork
	}
}

// recover finds a session that started right before the service was killed,
// when the slot had not been saved yet.
func (s *Service) recover(in stepInput, item registry.Slot) (registry.Slot, *harness.Session) {
	launch := registry.Key(item.Issue)
	place, ok := s.pool(in.layers).Find(launch)
	if !ok {
		session := harness.Unrecorded(s.sessionDir(item))
		if session == nil {
			return item, nil
		}
		place = machine.Place{PID: session.PID, Start: session.Started, At: s.now()}
		s.place(in, launch, kindOf(item))
		s.occupy(in, launch, session)
	}
	item.SessionPID, item.SessionStart, item.SessionSince = place.PID, place.Start, place.At
	session := s.sessionOf(item)
	if session != nil {
		var note launchNote
		data, err := os.ReadFile(filepath.Join(s.sessionDir(item), ".dispatch", launchFile))
		if err == nil && json.Unmarshal(data, &note) == nil {
			item = launched(item, note)
		}
	}
	return item, session
}

// noRoom says why no new ticket is taken now. It is empty when one is.
func (s *Service) noRoom(in stepInput, claiming registry.Claiming, slots registry.File) string {
	pause, _ := registry.LoadHarnessPause(s.Dir.HarnessPause())
	settings, err := machine.LoadSettings(s.Home)
	switch needed := in.layers.Process.MinVersion; {
	case claiming.Paused:
		return "claiming is paused"
	case update.Older(s.version, needed):
		return "the repository needs Fedor " + needed + ", and this machine has " + s.version
	case in.view != nil && in.view.Newer:
		return claims.ErrNewer.Error()
	case retry.HarnessBlocked(pause, s.now()):
		return cmp.Or(pause.Reason, "the harness did not start")
	case err != nil:
		return err.Error()
	case s.github.Account().Low(s.now(), settings.GitHubReserve):
		return belowReserve
	case Occupying(slots) >= in.layers.Service.MaxSlots:
		return "all places of this instance are taken"
	}
	free, err := s.pool(in.layers).Free(wanted(slots))
	if err != nil {
		return err.Error()
	}
	if !free {
		s.waiting = true
		return "the sessions of this machine are at their limit"
	}
	return ""
}

const belowReserve = "the GitHub budget is below its reserve"

// wanted counts the tasks that will ask for a place before a new ticket does.
func wanted(slots registry.File) int {
	n := 0
	for _, item := range slots.Slots {
		if item.Holder == "" && item.Wait == retry.WaitRunning && item.SessionPID == 0 && !slot.ChatKeepsTask(item.Owner) {
			n++
		}
	}
	return n
}

// limited reports that GitHub gives no more answers to this account for now.
func (s *Service) limited() bool {
	api, _ := s.github.Account().Used(s.now())
	return api != ""
}
