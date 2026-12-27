package machine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(text), 0o644))
}

// park makes a home with instances and one clock for all of them.
type park struct {
	t     *testing.T
	home  home.Paths
	clock time.Time
}

func newPark(t *testing.T, names ...string) *park {
	t.Helper()
	p := &park{t: t, home: home.New(filepath.Join(t.TempDir(), "home")), clock: time.Now()}
	for _, name := range names {
		_, err := instance.Create(p.home, instance.Record{Name: name, Repository: "owner/" + name, Checkout: t.TempDir()})
		must(t, err)
	}
	return p
}

func (p *park) pool(name string) Pool {
	return Pool{Home: p.home, Instance: name, Own: 5, Now: func() time.Time { return p.clock }, Patience: time.Minute}
}

func (p *park) take(name, launch string) bool {
	p.t.Helper()
	p.clock = p.clock.Add(time.Second)
	got, err := p.pool(name).Take(launch, KindWork)
	must(p.t, err)
	return got
}

// lives ties a place to this test process, so it counts as a live session.
func (p *park) lives(name, launch string) {
	p.t.Helper()
	start, err := lock.StartOf(os.Getpid())
	must(p.t, err)
	must(p.t, p.pool(name).Started(launch, os.Getpid(), start))
}

// ends makes the session of a place a process that is not there.
func (p *park) ends(name, launch string) {
	p.t.Helper()
	must(p.t, p.pool(name).Started(launch, 1<<30, time.Unix(1, 0)))
}

func TestSettings(t *testing.T) {
	t.Parallel()
	p := newPark(t)
	got, err := LoadSettings(p.home)
	must(t, err)
	if got != (Settings{MaxSessions: 5, GitHubReserve: 20, Update: Update{Auto: true, DelayHours: 24}}) {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []string{`{`, `{"other":1}`, `{"maxSessions":0}`, `{"githubReserve":101}`, `{"update":{"delayHours":-1}}`} {
		write(t, settingsPath(p.home), bad)
		if _, err := LoadSettings(p.home); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := p.pool("a").Take("1", KindWork); err == nil {
		t.Fatal("no session starts under settings that cannot be read")
	}
	if SaveSettings(p.home, Settings{}) == nil {
		t.Fatal("zero sessions")
	}
	must(t, os.Remove(settingsPath(p.home)))
	must(t, os.Mkdir(settingsPath(p.home), 0o755))
	if _, err := LoadSettings(p.home); err == nil {
		t.Fatal("a directory")
	}
}

func TestPlacesGoToTheOldestWaiter(t *testing.T) {
	t.Parallel()
	p := newPark(t, "a", "b", "c")
	must(t, SaveSettings(p.home, Settings{MaxSessions: 2, GitHubReserve: 20}))
	for _, launch := range []string{"1", "2"} {
		if first, again := p.take("a", launch), p.take("a", launch); !first || !again {
			t.Fatal("a free place, also when asked again")
		}
		p.lives("a", launch)
	}
	if p.take("b", "1") || p.take("c", "1") || p.take("a", "3") || p.take("b", "1") {
		t.Fatal("the limit of the machine")
	}
	p.ends("a", "1")
	if p.take("a", "3") || p.take("c", "1") {
		t.Fatal("b waits longer")
	}
	if !p.take("b", "1") {
		t.Fatal("it is the turn of b")
	}
	p.lives("b", "1")
	p.ends("a", "2")
	if p.take("b", "2") || !p.take("c", "1") {
		t.Fatal("then of c")
	}
}

func TestWishesEnd(t *testing.T) {
	t.Parallel()
	p := newPark(t, "a", "b", "c")
	must(t, SaveSettings(p.home, Settings{MaxSessions: 2, GitHubReserve: 20}))
	p.take("b", "1")
	p.lives("b", "1")
	p.take("c", "1")
	p.take("a", "1")
	// c gives its reservation back, and a wish that nobody repeats ends.
	must(t, p.pool("c").Settle(false))
	p.clock = p.clock.Add(time.Hour)
	if !p.take("b", "2") {
		t.Fatal("nobody waits any more")
	}
	if free, err := p.pool("a").Free(0); err != nil || free {
		t.Fatal("no place for a new ticket", err)
	}
	must(t, p.pool("a").Settle(true))
	agents, err := Read(p.home)
	must(t, err)
	if len(agents.Places) != 2 || len(agents.Waiting) != 1 {
		t.Fatalf("%+v", agents)
	}
	must(t, p.pool("a").Settle(false))
	if agents, _ = Read(p.home); len(agents.Waiting) != 0 {
		t.Fatalf("%+v", agents)
	}
}

func TestOwnLimitAndLowering(t *testing.T) {
	t.Parallel()
	p := newPark(t, "a", "b")
	small := p.pool("a")
	small.Own = 1
	if got, _ := small.Take("1", KindWork); !got {
		t.Fatal("the first")
	}
	p.lives("a", "1")
	if got, _ := small.Take("2", KindWork); got {
		t.Fatal("above the own limit")
	}
	if free, _ := p.pool("b").Free(3); !free {
		t.Fatal("b may take more")
	}
	must(t, SaveSettings(p.home, Settings{MaxSessions: 1}))
	if p.take("b", "1") {
		t.Fatal("the lower limit")
	}
	if place, ok := small.Find("1"); !ok || place.PID != os.Getpid() {
		t.Fatal("lowering stops nothing")
	}
	if _, ok := small.Find("2"); ok {
		t.Fatal("no such place")
	}
	if _, ok := newPark(t).pool("a").Find("1"); ok {
		t.Fatal("no file")
	}
}

func TestDamagedFileIsBuiltAgain(t *testing.T) {
	t.Parallel()
	p := newPark(t, "a", "b")
	start, err := lock.StartOf(os.Getpid())
	must(t, err)
	a := instance.Dir{Home: p.home, Name: "a"}
	must(t, registry.SaveSlots(a.Slots(), registry.File{Slots: map[string]registry.Slot{
		"12": {Issue: 12, SessionPID: os.Getpid(), SessionStart: start}, "13": {Issue: 13},
	}}))
	must(t, registry.SaveHeal(a.Heal(), registry.HealFile{PID: os.Getpid(), Start: start}))
	must(t, SaveImprove(p.home, Improve{Instance: "b", PID: os.Getpid(), Start: start}))
	write(t, agentsPath(p.home), "{")
	write(t, a.Ingress(), "{}")
	if _, err := Read(p.home); err == nil {
		t.Fatal("damaged")
	}
	if !p.take("b", "1") || p.take("b", "2") && p.take("b", "3") {
		t.Fatal("three sessions live already")
	}
	if _, err := os.Stat(agentsPath(p.home) + ".damaged"); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{a.Slots(): "{", a.Heal(): "{", improvePath(p.home): "{", filepath.Join(a.Root(), "instance.json"): "{"} {
		old, _ := os.ReadFile(path)
		write(t, path, text)
		write(t, agentsPath(p.home), "{")
		if got, err := p.pool("b").Take("9", KindWork); err == nil || got {
			t.Fatal("no session starts while the sessions are unknown: " + path)
		}
		write(t, path, string(old))
	}
	must(t, os.RemoveAll(agentsPath(p.home)))
	must(t, os.MkdirAll(agentsPath(p.home), 0o755))
	if _, err := p.pool("b").Take("9", KindWork); err == nil {
		t.Fatal("a directory")
	}
	must(t, os.RemoveAll(agentsPath(p.home)))
	write(t, agentsPath(p.home), `{"lastGot":null}`)
	if !p.take("b", "9") {
		t.Fatal("an old file without turns")
	}
	must(t, os.RemoveAll(filepath.Join(p.home.Machine(), "agents.lock")))
	must(t, os.Mkdir(filepath.Join(p.home.Machine(), "agents.lock"), 0o755))
	if _, err := p.pool("b").Take("9", KindWork); err == nil {
		t.Fatal("no lock")
	}
}

func TestOnlyAConfirmedEndFreesAPlace(t *testing.T) { //nolint:paralleltest // It replaces how processes are read.
	old := startOf
	defer func() { startOf = old }()
	now := time.Now()
	for _, item := range []struct {
		start time.Time
		err   error
		place Place
		want  bool
	}{
		{place: Place{}, want: false},
		{err: ferr.New(ferr.KindNotFound, "no process"), place: Place{PID: 7}, want: true},
		{err: ferr.New(ferr.KindIO, "ps failed"), place: Place{PID: 7}, want: false},
		{start: now, place: Place{PID: 7, Start: now}, want: false},
		{start: now, place: Place{PID: 7}, want: false},
		{start: now, place: Place{PID: 7, Start: now.Add(-time.Hour)}, want: true},
	} {
		startOf = func(int) (time.Time, error) { return item.start, item.err }
		if ended(item.place) != item.want {
			t.Fatalf("%+v", item)
		}
	}
}

// hub answers like gh and counts the calls that reach GitHub.
type hub struct {
	core, graph, user string
	refuse            string
	calls             []string
}

func (h *hub) LookPath(name string) (string, error) { return name, nil }

func (h *hub) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	call := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(call, "api user"):
		if h.user == "" {
			return proc.Result{}, ferr.New(ferr.KindProcess, "down")
		}
		return proc.Result{Stdout: h.user + "\n"}, nil
	case strings.Contains(call, "rate_limit"):
		if h.core == "" {
			return proc.Result{}, ferr.New(ferr.KindProcess, "down")
		}
		return proc.Result{Stdout: `{"resources":{"core":` + h.core + `,"graphql":` + h.graph + `}}`}, nil
	}
	h.calls = append(h.calls, call)
	if h.refuse != "" {
		return proc.Result{Stderr: h.refuse}, ferr.New(ferr.KindProcess, "gh failed")
	}
	return proc.Result{Stdout: "ok"}, nil
}

func (p *park) github(h *hub) *GitHub {
	g := &GitHub{Runner: h, Home: p.home, Now: func() time.Time { return p.clock }}
	g.Use("gh")
	return g
}

func number(limit, remaining int, reset time.Time) string {
	return fmt.Sprintf(`{"limit":%d,"remaining":%d,"reset":%d}`, limit, remaining, reset.Unix())
}

func TestBudgetIsRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPark(t)
	reset := p.clock.Add(time.Hour)
	h := &hub{core: number(5000, 4000, reset), graph: number(5000, 900, reset)}
	first := p.github(h)
	// Without an account nothing is known and nothing is stopped.
	if first.Refresh(ctx).Name != "" {
		t.Fatal("no account")
	}
	h.refuse = "API rate limit exceeded"
	_, _ = first.Run(ctx, "", "gh", "pr", "list")
	h.refuse, h.user = "", "operator"
	account := first.Refresh(ctx)
	if account.Name != "operator" || account.APIs[GraphQL].Remaining != 900 || !account.Low(p.clock, 20) || account.Low(p.clock, 10) || account.Low(reset, 20) {
		t.Fatalf("%+v", account)
	}
	if api, _ := account.Used(p.clock); api != "" {
		t.Fatal(api)
	}
}

func TestBudgetIsShared(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPark(t)
	reset := p.clock.Add(time.Hour)
	h := &hub{user: "operator", core: number(5000, 4000, reset), graph: number(5000, 0, reset)}
	first, second := p.github(h), p.github(h)
	h.graph = number(5000, 900, reset)
	first.Refresh(ctx)
	second.Refresh(ctx)
	h.graph = number(5000, 0, reset)
	h.refuse = "API rate limit exceeded"
	if _, err := first.Run(ctx, "", "gh", "pr", "list"); err == nil {
		t.Fatal("refused")
	}
	h.refuse = ""
	sent := len(h.calls)
	for _, args := range [][]string{{"issue", "list"}, {"api", "graphql"}} {
		if _, err := second.Run(ctx, "", "gh", args...); err == nil || len(h.calls) != sent {
			t.Fatal("the other instance sends nothing")
		}
	}
	if _, err := second.Run(ctx, "", "gh", "api", "repos/owner/a"); err != nil {
		t.Fatal("REST has a budget of its own", err)
	}
	if _, err := second.Run(ctx, "", "git", "fetch"); err != nil {
		t.Fatal(err)
	}
	if api, until := second.Refresh(ctx).Used(p.clock); api != GraphQL || until.Unix() != reset.Unix() {
		t.Fatal(api, until)
	}
	p.clock = reset.Add(time.Second)
	if _, err := second.Run(ctx, "", "gh", "issue", "list"); err != nil {
		t.Fatal(err)
	}
	if second.Spent() != 1 || second.Spent() != 0 || len(Accounts(p.home)) != 1 {
		t.Fatal("spent")
	}
}

func TestTooManyRequestsAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPark(t)
	reset := p.clock.Add(time.Hour)
	h := &hub{user: "operator", core: number(5000, 4000, reset), graph: number(5000, 4000, reset)}
	g := p.github(h)
	g.Refresh(ctx)
	h.refuse = "You have exceeded a secondary rate limit"
	_, _ = g.Run(ctx, "", "gh", "api", "repos/owner/a")
	if api, until := g.Account().Used(p.clock); api != REST || !until.Equal(p.clock.Add(refusalPause)) {
		t.Fatal(api, until)
	}
	h.refuse, h.core = "", ""
	p.clock = p.clock.Add(2 * refusalPause)
	if account := g.Refresh(ctx); account.APIs[REST].Remaining != 4000 {
		t.Fatalf("the last answer stays: %+v", account)
	}
	h.core = "nope"
	g.Refresh(ctx)
	used := Account{APIs: map[string]Budget{REST: {Limit: 10, Reset: reset}}}
	if api, until := used.Used(p.clock); api != REST || !until.Equal(reset) {
		t.Fatal("used up without a refusal")
	}
	path := accountPath(p.home, "operator")
	write(t, path, "{")
	if len(Accounts(p.home)) != 0 || g.Account().Name != "" {
		t.Fatal("damaged")
	}
	h.core = number(5000, 4000, reset)
	if g.Refresh(ctx).Name != "operator" {
		t.Fatal("written again")
	}
	must(t, os.Remove(path))
	must(t, os.Remove(strings.TrimSuffix(path, ".json")+".lock"))
	must(t, os.Mkdir(strings.TrimSuffix(path, ".json")+".lock", 0o755))
	if g.Refresh(ctx).Name != "" {
		t.Fatal("no lock, no change")
	}
}

func TestPathsOfTheImprovement(t *testing.T) {
	t.Parallel()
	p := newPark(t)
	if filepath.Dir(ImproveLock(p.home)) != p.home.Machine() || filepath.Dir(ImproveClone(p.home)) != p.home.Machine() {
		t.Fatal("it belongs to the machine")
	}
}

// The collectors' session belongs to the collectors, so their service finds its
// own place again.
func TestPlaceOfTheCollectors(t *testing.T) {
	t.Parallel()
	p := newPark(t, "a")
	start, err := lock.StartOf(os.Getpid())
	must(t, err)
	a := instance.Dir{Home: p.home, Name: "a"}
	data, err := json.Marshal(map[string]any{"pid": os.Getpid(), "start": start})
	must(t, err)
	write(t, a.Ingress(), string(data))
	places, err := saved(a, time.Now())
	if err != nil || len(places) != 1 || places[0].Instance != Collectors("a") || places[0].Kind != KindCollect {
		t.Fatal(places, err)
	}
}
