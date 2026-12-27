package machine

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// The kinds of sessions. Each one takes a place.
const (
	KindWork     = "work"
	KindPlan     = "plan"
	KindReview   = "review"
	KindCompare  = "sdlc-compare"
	KindRepair   = "sdlc-repair"
	KindRecovery = "recovery"
	KindHeal     = "self-heal"
	KindImprove  = "self-improvement"
	KindCollect  = "collect"
)

// Collectors is how the collectors' service of an instance is named among the
// places, so it waits in a turn of its own.
func Collectors(name string) string { return name + ".ingress" }

// Place is one running session, or one that is about to start.
type Place struct {
	Instance string `json:"instance"`
	// Launch names the session inside its instance: the issue, or the kind.
	Launch string `json:"launch"`
	Kind   string `json:"kind"`
	// PID is zero until the session has started.
	PID   int       `json:"pid"`
	Start time.Time `json:"start"`
	At    time.Time `json:"at"`
}

// Waiter is an instance that asked for a place and did not get one.
type Waiter struct {
	Instance string    `json:"instance"`
	Since    time.Time `json:"since"`
	// Until is when the wish expires, because a stopped instance cannot take it
	// back.
	Until time.Time `json:"until"`
}

// Agents is ~/.fedor/machine/agents.json.
type Agents struct {
	Places  []Place  `json:"places"`
	Waiting []Waiter `json:"waiting"`
	// LastGot is when each instance last got a place.
	LastGot map[string]time.Time `json:"lastGot"`
}

// startOf is how a session is told from another process with the same pid.
var startOf = lock.StartOf

// Pool is the shared list of places as one instance sees it.
type Pool struct {
	Home     home.Paths
	Instance string
	// Own is the task limit of the instance. It works inside the machine limit.
	Own int
	Now func() time.Time
	// Patience is how long a wish for a place lasts without being repeated.
	Patience time.Duration
}

func agentsPath(paths home.Paths) string { return filepath.Join(paths.Machine(), "agents.json") }

// Take reserves a place for one session. It returns false when the instance has
// to wait, and then the instance keeps its turn.
func (p Pool) Take(launch, kind string) (bool, error) {
	got := false
	err := p.change(func(agents *Agents, limit int) {
		if slices.ContainsFunc(agents.Places, p.is(launch)) {
			got = true
			return
		}
		if got = p.may(agents, limit, 0); got {
			agents.Places = append(agents.Places, Place{Instance: p.Instance, Launch: launch, Kind: kind, At: p.Now()})
			agents.LastGot[p.Instance] = p.Now()
			agents.Waiting = slices.DeleteFunc(agents.Waiting, p.waits)
		}
	})
	return got && err == nil, err
}

// Free reports whether a new ticket would get a place after the tasks that
// already want one. It reserves nothing.
func (p Pool) Free(wanted int) (bool, error) {
	free := false
	err := p.change(func(agents *Agents, limit int) { free = p.may(agents, limit, wanted) })
	return free && err == nil, err
}

// Started ties a reserved place to its process.
func (p Pool) Started(launch string, pid int, start time.Time) error {
	return p.change(func(agents *Agents, _ int) {
		if i := slices.IndexFunc(agents.Places, p.is(launch)); i >= 0 {
			agents.Places[i].PID, agents.Places[i].Start = pid, start
		}
	})
}

// Settle ends a tick: a reservation that led to no session is given back, and
// an instance that no longer wants a place leaves the queue.
func (p Pool) Settle(waits bool) error {
	return p.change(func(agents *Agents, _ int) {
		agents.Places = slices.DeleteFunc(agents.Places, func(place Place) bool { return place.Instance == p.Instance && place.PID == 0 })
		if !waits {
			agents.Waiting = slices.DeleteFunc(agents.Waiting, p.waits)
		}
	})
}

// Find returns the place of one launch, also after a restart that forgot it.
func (p Pool) Find(launch string) (Place, bool) {
	agents, err := Read(p.Home)
	if err != nil {
		return Place{}, false
	}
	i := slices.IndexFunc(agents.Places, p.is(launch))
	if i < 0 || agents.Places[i].PID == 0 {
		return Place{}, false
	}
	return agents.Places[i], true
}

func (p Pool) is(launch string) func(Place) bool {
	return func(place Place) bool { return place.Instance == p.Instance && place.Launch == launch }
}

func (p Pool) waits(waiter Waiter) bool { return waiter.Instance == p.Instance }

// may applies both limits and the turn. The instance that got a place longest
// ago goes first.
func (p Pool) may(agents *Agents, limit, wanted int) bool {
	own := 0
	for _, place := range agents.Places {
		if place.Instance == p.Instance {
			own++
		}
	}
	if own+wanted >= p.Own {
		return false
	}
	ahead := 0
	for _, waiter := range agents.Waiting {
		if waiter.Instance != p.Instance && p.before(agents, waiter) {
			ahead++
		}
	}
	if len(agents.Places)+ahead+wanted < limit {
		return true
	}
	p.wait(agents)
	return false
}

func (p Pool) wait(agents *Agents) {
	until := p.Now().Add(p.Patience)
	if i := slices.IndexFunc(agents.Waiting, p.waits); i >= 0 {
		agents.Waiting[i].Until = until
		return
	}
	agents.Waiting = append(agents.Waiting, Waiter{Instance: p.Instance, Since: p.Now(), Until: until})
}

func (p Pool) before(agents *Agents, other Waiter) bool {
	since := p.Now()
	if i := slices.IndexFunc(agents.Waiting, p.waits); i >= 0 {
		since = agents.Waiting[i].Since
	}
	return cmp.Or(
		agents.LastGot[other.Instance].Compare(agents.LastGot[p.Instance]),
		other.Since.Compare(since),
		cmp.Compare(other.Instance, p.Instance),
	) < 0
}

// change reads the file, drops what ended, and writes it as a whole.
func (p Pool) change(edit func(agents *Agents, limit int)) error {
	settings, err := LoadSettings(p.Home)
	if err != nil {
		return err
	}
	hold, err := lock.Shared(filepath.Join(p.Home.Machine(), "agents.lock"))
	if err != nil {
		return err
	}
	defer func() { _ = hold.Close() }()
	agents, err := load(p.Home, p.Now())
	if err != nil {
		return err
	}
	agents.Places = slices.DeleteFunc(agents.Places, ended)
	agents.Waiting = slices.DeleteFunc(agents.Waiting, func(waiter Waiter) bool { return waiter.Until.Before(p.Now()) })
	edit(&agents, settings.MaxSessions)
	return durable.WriteJSON(agentsPath(p.Home), agents)
}

// Read returns the places without changing them, for a status.
func Read(paths home.Paths) (Agents, error) {
	agents, err := decode(paths)
	agents.Places = slices.DeleteFunc(agents.Places, ended)
	return agents, err
}

func decode(paths home.Paths) (Agents, error) {
	agents := Agents{LastGot: map[string]time.Time{}}
	data, err := os.ReadFile(agentsPath(paths))
	if err != nil {
		return agents, err
	}
	if err := json.Unmarshal(data, &agents); err != nil {
		return Agents{LastGot: map[string]time.Time{}}, ferr.Wrap(ferr.KindConfig, "machine/agents.json", err)
	}
	if agents.LastGot == nil {
		agents.LastGot = map[string]time.Time{}
	}
	return agents, nil
}

// load builds a missing or damaged file again from the state of the instances.
// Nothing starts until that has worked.
func load(paths home.Paths, now time.Time) (Agents, error) {
	agents, err := decode(paths)
	if err == nil {
		return agents, nil
	}
	if ferr.IsKind(err, ferr.KindConfig) {
		_ = os.Rename(agentsPath(paths), agentsPath(paths)+".damaged")
	} else if !os.IsNotExist(err) {
		return agents, ferr.Wrap(ferr.KindIO, "machine/agents.json", err)
	}
	list, err := instance.List(paths)
	if err != nil {
		return agents, err
	}
	for _, rec := range list {
		places, err := saved(instance.Dir{Home: paths, Name: rec.Name}, now)
		if err != nil {
			return agents, ferr.Wrap(ferr.KindConfig, "the running sessions of "+rec.Name+" are unknown", err)
		}
		agents.Places = append(agents.Places, places...)
	}
	improve, err := LoadImprove(paths)
	if err != nil {
		return agents, err
	}
	if improve.PID != 0 {
		agents.Places = append(agents.Places, Place{Instance: improve.Instance, Launch: KindImprove, Kind: KindImprove, PID: improve.PID, Start: improve.Start, At: now})
	}
	return agents, nil
}

// saved reads the sessions that one instance recorded in its own state.
func saved(dir instance.Dir, now time.Time) ([]Place, error) {
	slots, err := registry.LoadSlots(dir.Slots())
	if err != nil {
		return nil, err
	}
	var places []Place
	for key, item := range slots.Slots {
		if item.SessionPID != 0 {
			places = append(places, Place{Instance: dir.Name, Launch: key, Kind: KindWork, PID: item.SessionPID, Start: item.SessionStart, At: now})
		}
	}
	for path, kind := range map[string]string{dir.Ingress(): KindCollect, dir.Heal(): KindHeal, dir.Recovery(): KindRecovery, dir.Repair(): KindRepair, dir.Compare(): KindCompare} {
		var session struct {
			PID   int       `json:"pid"`
			Start time.Time `json:"start"`
		}
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &session)
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if session.PID != 0 {
			name := dir.Name
			if kind == KindCollect {
				name = Collectors(name)
			}
			places = append(places, Place{Instance: name, Launch: kind, Kind: kind, PID: session.PID, Start: session.Start, At: now})
		}
	}
	return places, nil
}

// ended is true only for a session that is confirmed to be over.
func ended(place Place) bool {
	if place.PID == 0 {
		return false
	}
	start, err := startOf(place.PID)
	if err != nil {
		return ferr.IsKind(err, ferr.KindNotFound)
	}
	return !place.Start.IsZero() && !start.Equal(place.Start)
}
