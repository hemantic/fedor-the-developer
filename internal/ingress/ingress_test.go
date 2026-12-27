package ingress

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
)

func layers(t *testing.T) config.Layers {
	t.Helper()
	got, err := config.Load(config.Source{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Without any setting of the repository, the documented defaults hold.
func TestDefaults(t *testing.T) {
	t.Parallel()
	got := layers(t)
	scope, own := got.RepoIngress, got.InstanceIngress
	if scope.Sentry.Host != "https://sentry.io" || scope.Sentry.MinEvents != 1 || !slices.Equal(scope.Aikido.Severities, []string{"critical", "high"}) || own.MaxOpen != 20 || own.CheckEveryMin != 60 {
		t.Fatal(scope, own)
	}
	for _, name := range Sources {
		if start, noise := startOf(name, scope); start != "manual" || len(noise) != 0 {
			t.Fatal(name, start, noise)
		}
	}
	if len(Missing(Sentry, scope)) != 2 || len(Missing(BrokenBase, scope)) != 0 {
		t.Fatal(Missing(Sentry, scope))
	}
}

func TestEnabled(t *testing.T) {
	t.Parallel()
	got := layers(t)
	if Switched(got.InstanceIngress) || len(Enabled(got)) != 0 {
		t.Fatal("a source is on")
	}
	got.InstanceIngress.BrokenBase.Enabled = true
	if !Switched(got.InstanceIngress) || len(Enabled(got)) != 0 {
		t.Fatal("without CI there is no evidence")
	}
	got.Process.CI.Enabled = true
	if !slices.Equal(Enabled(got), []string{BrokenBase}) {
		t.Fatal(Enabled(got))
	}
}

func TestAuto(t *testing.T) {
	t.Parallel()
	scope := layers(t).RepoIngress
	if Auto(Grafana, scope, "High errors") {
		t.Fatal("manual")
	}
	scope.Grafana.Start, scope.Aikido.Start = StartAuto, StartAuto
	scope.Grafana.InfraAlertNames = []string{"Disk full"}
	if !Auto(Grafana, scope, "High errors") || Auto(Grafana, scope, "Disk full") || !Auto(Aikido, scope, "Disk full") {
		t.Fatal("an infrastructure alert never starts an agent")
	}
	scope.Grafana.AppAlertNames = []string{"Slow login"}
	if Auto(Grafana, scope, "High errors") || !Auto(Grafana, scope, "Slow login") {
		t.Fatal("only the named alerts of the application start")
	}
}

func TestPrompt(t *testing.T) {
	t.Parallel()
	scope := layers(t).RepoIngress
	scope.Grafana.URL, scope.Grafana.App = "https://grafana.example.com", "example-app"
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if text := Prompt(Grafana, scope, since); !strings.Contains(text, "since 2026-01-02T03:04:05Z") || strings.Contains(text, "in the project") {
		t.Fatal(text)
	}
	scope.Grafana.Project = "web"
	if text := Prompt(Grafana, scope, since); !strings.Contains(text, `in the project "web"`) {
		t.Fatal(text)
	}
	if text := Prompt(Aikido, scope, since); !strings.Contains(text, "critical, high") {
		t.Fatal(text)
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	scope := layers(t).RepoIngress
	good := `{"id":"A-1","url":"https://example.sentry.io/1","title":"Login <b>fails</b> @everyone","events":2}`
	for text, want := range map[string]string{
		"nothing": "no list",
		"{x}":     "no list",
		`{"answered":false,"problem":"No login."}`: "No login.",
		`{"answered":true}`:                        "no usable list",
		`{"answered":true,"items":[{"id":"A-1","url":"https://evil.example.com/1","title":"x"},7]}`: "no entry",
	} {
		if _, _, err := Parse(Sentry, scope, text); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", text, err)
		}
	}
	got, refused, err := Parse(Sentry, scope, "Here it is:\n```json\n"+`{"answered":true,"items":[`+good+","+good+`,{"id":"-- x"}]}`+"\n```")
	if err != nil || refused != 1 || len(got) != 1 || got[0].Title != "Login bfails/b ＠everyone" {
		t.Fatal(got, refused, err)
	}
	if got, _, err := Parse(Sentry, scope, `{"answered":true,"items":[]}`); err != nil || len(got) != 0 {
		t.Fatal("an empty list is an answer")
	}
}

func TestBelongs(t *testing.T) {
	t.Parallel()
	scope := layers(t).RepoIngress
	if belongs(Grafana, scope, "https://grafana.example.com/x") {
		t.Fatal("no address is configured")
	}
	scope.Grafana.URL = "https://grafana.example.com/base"
	for link, want := range map[string]bool{
		"https://grafana.example.com/x": true, "https://evil.grafana.example.com/x": false, "http://grafana.example.com/x": false,
		"https://user@grafana.example.com/x": false, "https://grafana.example.com/x) [y](z": false, ":": false,
	} {
		if belongs(Grafana, scope, link) != want {
			t.Fatal(link)
		}
	}
}

func TestClean(t *testing.T) {
	t.Parallel()
	if got := clean(" a\n\tb\x00`c` ", 10); got != "a bc" {
		t.Fatal(got)
	}
	if got := clean("abcdefgh", 5); got != "abcd…" {
		t.Fatal(got)
	}
}

func TestWanted(t *testing.T) {
	t.Parallel()
	scope := layers(t).RepoIngress
	item := Problem{Title: "ResizeObserver loop limit", Place: "app/chart", Level: "HIGH", Events: 1}
	for _, source := range []string{Sentry, Grafana, Aikido} {
		if !Wanted(source, scope, item) {
			t.Fatal(source)
		}
	}
	scope.Sentry.Noise = []string{"", "resizeobserver"}
	scope.Grafana.Noise = []string{"^app/"}
	scope.Aikido.Noise = []string{"[loop", "CHART"}
	for _, source := range []string{Sentry, Grafana, Aikido} {
		if Wanted(source, scope, item) {
			t.Fatal(source)
		}
	}
	scope.Aikido.Noise = []string{"[loop"}
	item.Level = "low"
	if Wanted(Aikido, scope, item) || !matches("[Loop", "a [loop") {
		t.Fatal("the level is not asked for")
	}
}

func TestStateFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ingress.json")
	state, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	state.Sources[Sentry] = Source{Problem: "No login."}
	state.Sources[Aikido] = Source{Checked: time.Now(), Found: 3, Held: 2}
	state.Run = Run{Source: Grafana, PID: 7}
	if err := Save(path, state); err != nil {
		t.Fatal(err)
	}
	state, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(state.Text(Sources), "\n")
	for _, want := range []string{"broken-base: not checked yet", "sentry: not read: No login.", "grafana: is read now", "3 found, 2 wait"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in %s", want, text)
		}
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("damaged")
	}
}

func TestLearn(t *testing.T) {
	t.Parallel()
	state := State{Known: map[string]Known{}}
	body := Marker("sentry:A-1")
	now := time.Now()
	state.Learn([]github.Issue{
		{Number: 5, Body: body, State: "open", Member: true, UpdatedAt: now},
		{Number: 3, Body: body, State: "closed", Member: true},
		{Number: 6, Body: body, State: "open", Author: "stranger"},
		{Number: 7, Body: body, State: "open", Member: true, Pull: true},
		{Number: 8, Body: Marker("source:sentry"), State: "open", Author: "me"},
	}, "me")
	if state.Known["sentry:A-1"].Issue != 5 || state.Known["source:sentry"].Issue != 8 || !state.Read.Equal(now) {
		t.Fatal(state)
	}
	known := state.Known["sentry:A-1"]
	known.Said = "x"
	state.Known["sentry:A-1"] = known
	state.Learn([]github.Issue{{Number: 5, Body: body, State: "closed", Member: true}}, "me")
	if got := state.Known["sentry:A-1"]; got.Open || got.Said != "x" {
		t.Fatal(got)
	}
	if KeyOf(github.Issue{Body: body}, "") != "" {
		t.Fatal("an unknown account is nobody")
	}
}

func TestSameTitlesNameTheirPlace(t *testing.T) {
	t.Parallel()
	actions, _ := State{Known: map[string]Known{}}.Plan(Sentry, layers(t), []Problem{
		{ID: "a", Title: "Slow query", Place: "/orders", Events: 4},
		{ID: "b", Title: "Slow query", Place: "/users", Events: 3},
		{ID: "c", Title: "Slow query", Events: 2},
		{ID: "d", Title: "Crash", Place: "/users", Events: 1},
	}, time.Now())
	titles := []string{}
	for _, action := range actions {
		titles = append(titles, action.Title)
	}
	if got := strings.Join(titles, "; "); got != "Sentry: Slow query in /orders; Sentry: Slow query in /users; Sentry: Slow query; Sentry: Crash" {
		t.Fatal(got)
	}
}

func TestPlanLimits(t *testing.T) {
	t.Parallel()
	got := layers(t)
	got.InstanceIngress.MaxOpen = 2
	state := State{Known: map[string]Known{"source:sentry": {Issue: 1, Open: true}, "broken-base:abc": {Issue: 2, Open: true}, "aikido:9": {Issue: 3, Open: true}}}
	actions, held := state.Plan(Sentry, got, []Problem{{ID: "a", Title: "Rare", Events: 1}, {ID: "b", Title: "Often", Place: "app", Events: 9}}, time.Now())
	if len(actions) != 1 || actions[0].Title != "Sentry: Often" || held != 1 {
		t.Fatal(actions, held)
	}
	if text := actions[0].Text; !strings.Contains(text, "- Place: `app`") || strings.Contains(text, "First seen") {
		t.Fatal(text)
	}
	if got := facts(Problem{FirstSeen: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}); !strings.Contains(got, "First seen: 2026-01-02T00:00:00Z") {
		t.Fatal(got)
	}
}

func TestPlanAfterClosing(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for name, item := range map[string]struct {
		known Known
		last  time.Time
		want  int
	}{
		"not planned":  {Known{Issue: 1, Reason: "not_planned", ClosedAt: now.Add(-30 * 24 * time.Hour)}, now, 0},
		"six days":     {Known{Issue: 1, Reason: "completed", ClosedAt: now.Add(-6 * 24 * time.Hour)}, now, 0},
		"not seen":     {Known{Issue: 1, Reason: "completed", ClosedAt: now.Add(-9 * 24 * time.Hour)}, now.Add(-10 * 24 * time.Hour), 0},
		"still there":  {Known{Issue: 1, Reason: "completed", ClosedAt: now.Add(-9 * 24 * time.Hour)}, now, 1},
		"without time": {Known{Issue: 1, Reason: "completed", ClosedAt: now.Add(-9 * 24 * time.Hour)}, time.Time{}, 1},
	} {
		state := State{Known: map[string]Known{"sentry:a": item.known}}
		if actions, _ := state.Plan(Sentry, layers(t), []Problem{{ID: "a", Title: "x", Events: 1, LastSeen: item.last}}, now); len(actions) != item.want {
			t.Fatal(name, actions)
		}
	}
}

func TestPlanForOpenIssues(t *testing.T) {
	t.Parallel()
	state := State{Known: map[string]Known{"sentry:a": {Issue: 4, Open: true}, "source:aikido": {Issue: 5, Open: true}}}
	item := Problem{ID: "a", Title: "x", Events: 3}
	got := layers(t)
	actions, _ := state.Plan(Sentry, got, []Problem{item}, time.Now())
	if len(actions) != 1 || actions[0].Issue != 4 || !strings.Contains(actions[0].Text, "Events: 3") {
		t.Fatal(actions)
	}
	state.Known["sentry:a"] = Known{Issue: 4, Open: true, Said: actions[0].Text}
	if actions, _ := state.Plan(Sentry, got, []Problem{item}, time.Now()); len(actions) != 0 {
		t.Fatal("nothing changed")
	}
	got.RepoIngress.Sentry.MinEvents = 5
	if actions, _ := state.Plan(Sentry, got, []Problem{item}, time.Now()); len(actions) != 0 {
		t.Fatal("below the threshold")
	}
	if keys := state.OpenKeys(FailureKey("")); !slices.Equal(keys, []string{"source:aikido"}) {
		t.Fatal(keys)
	}
}
