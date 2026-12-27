package claims

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/proc"
)

var bg = context.Background()

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// faulty fails the calls whose text contains a needle, before or after they
// run.
type faulty struct{ before, after string }

func (f *faulty) LookPath(name string) (string, error) { return name, nil }

func (f *faulty) Run(ctx context.Context, dir, name string, args ...string) (proc.Result, error) {
	call := strings.Join(args, " ")
	if f.before != "" && strings.Contains(call, f.before) {
		return proc.Result{}, errors.New("refused")
	}
	result, err := proc.OS{}.Run(ctx, dir, name, args...)
	if f.after != "" && strings.Contains(call, f.after) {
		return proc.Result{}, errors.New("the answer is lost")
	}
	return result, err
}

type world struct {
	t      *testing.T
	origin string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, origin: filepath.Join(t.TempDir(), "origin")}
	must(t, os.MkdirAll(w.origin, 0o755))
	gitIn(t, w.origin, "init", "-q", "--bare")
	return w
}

func (w *world) store(name string) (*Store, *faulty) {
	w.t.Helper()
	dir := filepath.Join(filepath.Dir(w.origin), name)
	gitIn(w.t, filepath.Dir(w.origin), "clone", "-q", w.origin, dir)
	runner := &faulty{}
	return &Store{Runner: runner, Checkout: dir, Name: name}, runner
}

func (w *world) view(s *Store) *View {
	w.t.Helper()
	view, err := s.Read(bg)
	must(w.t, err)
	return view
}

func own(name string) func(int, *Claim) error {
	return func(_ int, claim *Claim) error {
		if claim.Owner != "" && !claim.Ended {
			return ErrLost
		}
		*claim = Claim{Owner: name, Attempt: claim.Attempt + 1}
		return nil
	}
}

func TestOneOfTwoClaimsEachTicket(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	names := []string{"a", "b"}
	won := make([][]int, len(names))
	var wait sync.WaitGroup
	for i, name := range names {
		store, _ := w.store(name)
		view := w.view(store)
		wait.Go(func() {
			for issue := 1; issue <= 20; issue++ {
				if store.Update(bg, view, []int{issue}, own(name)) == nil {
					won[i] = append(won[i], issue)
				}
			}
		})
	}
	wait.Wait()
	all := slices.Concat(won...)
	slices.Sort(all)
	if len(all) != 20 || len(slices.Compact(all)) != 20 {
		t.Fatalf("%v", won)
	}
	reader, _ := w.store("c")
	view := w.view(reader)
	for i, name := range names {
		for _, issue := range won[i] {
			if view.Claims[issue].Owner != name {
				t.Fatalf("issue %d: %+v", issue, view.Claims[issue])
			}
		}
	}
	if text := gitIn(t, w.origin, "branch", "--list"); text != "" {
		t.Fatalf("branches %s", text)
	}
}

func TestUpdateSeesWhatOthersWrote(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.store("a")
	b, _ := w.store("b")
	va, vb := w.view(a), w.view(b)
	must(t, a.Update(bg, va, []int{1, 2}, own("a")))
	must(t, a.Update(bg, va, []int{1}, func(_ int, claim *Claim) error { claim.Ended = true; return nil }))
	must(t, b.Update(bg, vb, []int{1}, own("b")))
	if got := vb.Claims[1]; got.Owner != "b" || got.Attempt != 2 || vb.Claims[2].Owner != "a" {
		t.Fatalf("%+v", vb.Claims)
	}
	// Both or none: ticket 2 belongs to a.
	if err := b.Update(bg, vb, []int{2, 3}, own("b")); !errors.Is(err, ErrLost) {
		t.Fatal(err)
	}
	if _, ok := w.view(a).Claims[3]; ok {
		t.Fatal("half of a change was written")
	}
	// Somebody writes before every try.
	calls := 0
	err := b.Update(bg, vb, []int{5}, func(_ int, claim *Claim) error {
		calls++
		view := w.view(a)
		must(t, a.Update(bg, view, []int{5}, func(_ int, theirs *Claim) error { theirs.Owner, theirs.Command = "a", calls; return nil }))
		claim.Owner = "b"
		return nil
	})
	if !errors.Is(err, ErrLost) || calls != tries {
		t.Fatalf("%v after %d tries", err, calls)
	}
}

func TestInstancesAndRoles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.store("a")
	view := w.view(a)
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	must(t, a.Forget(bg, view, "a", ""))
	must(t, a.Announce(bg, view, "a", Instance{Active: at}, Roles))
	must(t, a.Announce(bg, view, "b", Instance{Labels: []string{"docs"}, Active: at}, nil))
	must(t, a.Forget(bg, view, "a", "b"))
	view = w.view(a)
	if len(view.Instances) != 1 || view.Roles[RoleLanding] != "b" || !view.Instances["b"].Active.Equal(at) {
		t.Fatalf("%+v", view)
	}
	must(t, a.Forget(bg, view, "b", ""))
	if len(view.Instances)+len(view.Roles)+len(w.view(a).Roles) != 0 {
		t.Fatalf("%+v", view)
	}
}

func TestRecordsOfOthers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.store("a")
	tree := gitIn(t, w.origin, "hash-object", "-t", "tree", "-w", "/dev/null")
	sha := gitIn(t, w.origin, "-c", "user.name=x", "-c", "user.email=x", "commit-tree", tree, "-m", "not a record")
	for _, ref := range []string{"claims/7", "claims/x", "instances/b", "roles/general", "later/kind"} {
		gitIn(t, w.origin, "update-ref", "refs/fedor/"+ref, sha)
	}
	view := w.view(a)
	if len(view.Claims) != 1 || view.Claims[7].Owner != unreadable {
		t.Fatalf("%+v", view)
	}
	if err := a.Update(bg, view, []int{7}, own("a")); !errors.Is(err, ErrLost) {
		t.Fatal(err)
	}
}

// A version that meets a newer format leaves every record as it is.
func TestNewerFormat(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, _ := w.store("a")
	view := w.view(a)
	must(t, a.Announce(bg, view, "a", Instance{}, Roles))
	must(t, a.Update(bg, view, []int{7}, own("a")))
	if text := gitIn(t, w.origin, "log", "-1", "--format=%B", "refs/fedor/claims/7"); !strings.HasPrefix(text, `{"format":1,"owner":"a"`) {
		t.Fatal(text)
	}
	tree := gitIn(t, w.origin, "hash-object", "-t", "tree", "-w", "/dev/null")
	sha := gitIn(t, w.origin, "-c", "user.name=x", "-c", "user.email=x", "commit-tree", tree, "-m", `{"format":2,"owner":"b","attempt":1}`)
	gitIn(t, w.origin, "update-ref", "refs/fedor/claims/8", sha)
	view = w.view(a)
	before := gitIn(t, w.origin, "for-each-ref")
	if !view.Newer || !errors.Is(a.Update(bg, view, []int{7}, func(int, *Claim) error { return nil }), ErrNewer) || !errors.Is(a.Forget(bg, view, "a", ""), ErrNewer) {
		t.Fatal("it writes over a newer format")
	}
	if gitIn(t, w.origin, "for-each-ref") != before {
		t.Fatal("a record changed")
	}
}

func TestLostAnswersAndRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, runner := w.store("a")
	view := w.view(a)
	runner.after = "push"
	must(t, a.Update(bg, view, []int{1}, own("a")))
	runner.after = ""
	for _, needle := range []string{"push", "hash-object", "commit-tree"} {
		runner.before, a.tree = needle, ""
		if err := a.Update(bg, view, []int{2}, own("a")); err == nil || errors.Is(err, ErrLost) {
			t.Fatalf("%s: %v", needle, err)
		}
	}
	runner.before = "ls-remote"
	if _, err := a.Read(bg); err == nil {
		t.Fatal("unread records decided something")
	}
	// The push fails, and nobody can say why.
	runner.after = "push"
	if err := a.Update(bg, view, []int{2}, own("a")); err == nil {
		t.Fatal("an unknown result counted")
	}
	// Another instance was first, and its record cannot be read.
	runner.before, runner.after = "", ""
	b, _ := w.store("b")
	must(t, b.Update(bg, w.view(b), []int{3}, own("b")))
	runner.before = "fetch"
	if err := a.Update(bg, view, []int{3}, own("a")); err == nil || errors.Is(err, ErrLost) {
		t.Fatal(err)
	}
	runner.before, runner.after = "", "fetch"
	fresh := &Store{Runner: runner, Checkout: a.Checkout, Name: "a"}
	runner.after, runner.before = "", "log"
	if _, err := fresh.Read(bg); err == nil {
		t.Fatal("texts that cannot be read are records")
	}
}

func TestWhoTakesWhat(t *testing.T) {
	t.Parallel()
	now := time.Now()
	view := &View{
		Instances: map[string]Instance{
			"general": {Active: now},
			"docs":    {Labels: []string{"docs"}, Active: now},
			"away":    {Labels: []string{"infra"}, Active: now.Add(-Silence)},
		},
		Roles: map[string]string{RoleGeneral: "general"},
	}
	for _, item := range []struct {
		name   string
		labels []string
		want   bool
	}{
		{"general", nil, true},
		{"general", []string{"bug"}, true},
		{"general", []string{"docs", "bug"}, false},
		{"general", []string{"infra"}, true},
		{"docs", []string{"docs"}, true},
		{"docs", []string{"bug"}, false},
		{"docs", nil, false},
		{"away", []string{"infra"}, false},
		{"nobody", nil, false},
	} {
		if got := view.Fits(item.name, item.labels, now); got != item.want {
			t.Errorf("%s with %v: %v", item.name, item.labels, got)
		}
	}
	if !view.Watches("general", now) || view.Watches("docs", now) || !view.Silent("nobody", now) {
		t.Fatal("the general instance looks after the silent ones")
	}
	view.Roles[RoleGeneral] = "away"
	if !view.Watches("docs", now) {
		t.Fatal("nobody looks after the silent ones")
	}
	if a, b := view.Silence("away"), view.Silence("docs"); a == b || !strings.HasPrefix(a, "away ") {
		t.Fatal(a, b)
	}
}

func TestOps(t *testing.T) {
	t.Parallel()
	var claim Claim
	claim.Begin(Op{By: "a", Kind: OpLabels, Unknown: true})
	before := claim
	claim.Begin(Op{By: "a", Kind: OpLabels})
	claim.Begin(Op{By: "b", Kind: OpLand})
	if len(claim.Ops) != 2 || claim.Ops[0].Unknown || !before.Ops[0].Unknown || !claim.Has("b", OpLand) || claim.Settled() {
		t.Fatalf("%+v", claim)
	}
	claim.Settle("a", OpLabels)
	claim.Settle("b", OpLand)
	if !claim.Settled() {
		t.Fatalf("%+v", claim)
	}
}

func TestNothingToChange(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, runner := w.store("a")
	view := w.view(a)
	runner.before = "push"
	must(t, a.Update(bg, view, []int{1, 2}, func(int, *Claim) error { return ErrSkip }))
}

func TestRecordNeedsATemporaryFile(t *testing.T) {
	w := newWorld(t)
	a, _ := w.store("a")
	view := w.view(a)
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "none"))
	if err := a.Update(bg, view, []int{1}, own("a")); err == nil {
		t.Fatal("the record has no file")
	}
}

func TestRecordThatGitDropped(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, runner := w.store("a")
	view := w.view(a)
	must(t, a.Update(bg, view, []int{1}, own("a")))
	drop := func() {
		gitIn(t, a.Checkout, "reflog", "expire", "--expire=now", "--all")
		gitIn(t, a.Checkout, "gc", "-q", "--prune=now")
		// The empty tree goes too.
		a.tree = ""
	}
	end := func(_ int, claim *Claim) error { claim.Ended = true; return nil }
	drop()
	runner.before = "fetch"
	if a.Update(bg, view, []int{1}, end) == nil {
		t.Fatal("the parent is missing")
	}
	runner.before = ""
	drop()
	must(t, a.Update(bg, view, []int{1}, end))
	b, _ := w.store("b")
	if !w.view(b).Claims[1].Ended {
		t.Fatal("the record did not change")
	}
}
