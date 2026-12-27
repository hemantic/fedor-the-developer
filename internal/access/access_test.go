package access

import (
	"context"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

type fakeRunner struct {
	body string
	err  error
}

func (f fakeRunner) LookPath(string) (string, error) { return "gh", nil }

func (f fakeRunner) Run(context.Context, string, string, ...string) (proc.Result, error) {
	if f.err != nil {
		return proc.Result{Stderr: f.err.Error()}, f.err
	}
	return proc.Result{Stdout: f.body}, nil
}

func TestHasWrite(t *testing.T) {
	t.Parallel()

	if !HasWrite(PermissionWrite) || !HasWrite(PermissionMaintain) || !HasWrite(PermissionAdmin) {
		t.Fatal("writers")
	}
	if HasWrite(PermissionNone) || HasWrite(PermissionRead) || HasWrite(PermissionTriage) || HasWrite("other") {
		t.Fatal("non-writers")
	}
}

func TestCheckUsesGitHubAndCache(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	cache := NewCache()
	runner := fakeRunner{body: `{"permission":"admin","role_name":"admin"}`}
	got := Check(context.Background(), runner, "gh", "owner", "example-app", "writer", cache, time.Minute, now)
	if !got.Known || !got.Write || got.Permission != PermissionAdmin {
		t.Fatalf("admin %#v", got)
	}

	later := Check(context.Background(), fakeRunner{err: ferr.New(ferr.KindProcess, "down")}, "gh", "owner", "example-app", "writer", cache, time.Minute, now.Add(30*time.Second))
	if !later.Known || later.At != now {
		t.Fatalf("cache %#v", later)
	}

	expired := Check(context.Background(), fakeRunner{body: `{"permission":"read"}`}, "gh", "owner", "example-app", "writer", cache, time.Minute, now.Add(2*time.Minute))
	if !expired.Known || expired.Write {
		t.Fatalf("expired %#v", expired)
	}
}

func TestCheckUnknownWhenGitHubFails(t *testing.T) {
	t.Parallel()

	now := time.Now()
	got := Check(context.Background(), fakeRunner{err: ferr.New(ferr.KindProcess, "down")}, "gh", "o", "r", "u", NewCache(), time.Minute, now)
	if got.Known || got.Write {
		t.Fatalf("unknown %#v", got)
	}
	got = Check(context.Background(), nil, "gh", "o", "r", "u", nil, 0, now)
	if got.Known {
		t.Fatal("nil runner")
	}
	got = Check(context.Background(), fakeRunner{body: `{"permission":"read"}`}, "gh", "o", "r", "", nil, 0, now)
	if got.Known {
		t.Fatal("empty user")
	}
	got = Check(context.Background(), fakeRunner{body: `{`}, "gh", "o", "r", "u", nil, 0, now)
	if got.Known {
		t.Fatal("bad json")
	}
	got = Check(context.Background(), fakeRunner{body: `{"permission":"triage"}`}, "gh", "o", "r", "triage-user", nil, 0, now)
	if !got.Known || got.Write || got.Permission != PermissionTriage {
		t.Fatalf("triage %#v", got)
	}
	got = Check(context.Background(), fakeRunner{body: `{"role_name":"write"}`}, "gh", "o", "r", "w", nil, 0, now)
	if !got.Write {
		t.Fatalf("role %#v", got)
	}
	got = Check(context.Background(), fakeRunner{body: `{"permission":"nope"}`}, "gh", "o", "r", "w", nil, 0, now)
	if got.Known {
		t.Fatal("unknown permission")
	}
}

func TestCacheZeroTTLAndNilItems(t *testing.T) {
	t.Parallel()

	now := time.Now()
	cache := &Cache{}
	cache.store("u", Answer{User: "u", Known: true, Write: true, At: now})
	got := Check(context.Background(), fakeRunner{err: ferr.New(ferr.KindProcess, "down")}, "gh", "o", "r", "u", cache, 0, now.Add(time.Hour))
	if !got.Known || !got.Write {
		t.Fatalf("zero ttl %#v", got)
	}
	if _, ok := cachedAnswer(cache, "missing", time.Minute, now); ok {
		t.Fatal("missing")
	}
	cache.store("bad", Answer{Known: false})
	if _, ok := cachedAnswer(cache, "bad", time.Minute, now); ok {
		t.Fatal("unknown cached")
	}
}

func TestLastLabelingAndVersions(t *testing.T) {
	t.Parallel()

	events := []Event{
		{Kind: "labeled", Actor: "triage", Label: "go"},
		{Kind: "unlabeled", Actor: "triage", Label: "go"},
		{Kind: "labeled", Actor: "writer", Label: "go"},
		{Kind: "labeled", Actor: "other", Label: "land"},
	}
	if LastLabeling(events, "go").Actor != "writer" {
		t.Fatal("setter")
	}
	if LastLabeling(nil, "go").Actor != "" {
		t.Fatal("empty")
	}
	now := time.Now()
	titles := NewestFirst(TitleEdits([]Event{{Kind: "labeled"}, {Kind: "renamed", Actor: "a", At: now, From: "One", To: "Two"}, {Kind: "renamed", Actor: "b", At: now.Add(time.Minute), From: "Two", To: "Three"}}))
	if len(titles) != 3 || titles[0].Editor != "b" || titles[0].Text != "Three" || titles[2].Text != "One" {
		t.Fatalf("titles %+v", titles)
	}
	if TitleEdits(events) != nil {
		t.Fatal("no renames")
	}
}

func TestReopenedAtAndAfter(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	events := []Event{{Kind: "labeled", At: first}, {Kind: "reopened", At: first.Add(time.Hour)}, {Kind: "labeled", At: first.Add(2 * time.Hour)}}
	at := ReopenedAt(events)
	if !at.Equal(first.Add(time.Hour)) || !ReopenedAt(nil).IsZero() {
		t.Fatal(at)
	}
	if len(After(events, time.Time{})) != 3 || len(After(events, at)) != 1 {
		t.Fatal("after")
	}
}

type notCollaborator struct{ fakeRunner }

func (notCollaborator) Run(context.Context, string, string, ...string) (proc.Result, error) {
	return proc.Result{}, ferr.New(ferr.KindProcess, "gh failed (HTTP 404)")
}

func TestUnknownUserHasNoAccess(t *testing.T) {
	t.Parallel()
	answer := ask(context.Background(), notCollaborator{}, "gh", "owner", "example-app", "ghost", time.Now())
	if !answer.Known || answer.Permission != PermissionNone {
		t.Fatalf("%#v", answer)
	}
}

func TestLastLabelRemover(t *testing.T) {
	t.Parallel()
	events := []Event{{Kind: "unlabeled", Label: "land", Actor: "a"}, {Kind: "unlabeled", Label: "go", Actor: "b"}, {Kind: "labeled", Label: "land", Actor: "c"}}
	if got := LastLabelRemover(events, "land"); got != "a" {
		t.Fatal(got)
	}
	if LastLabelRemover(nil, "land") != "" {
		t.Fatal("empty")
	}
}
