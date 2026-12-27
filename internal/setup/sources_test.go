package setup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

const sentryScope = `{"sentry":{"org":"example","project":"example-app"}}`

// collecting is a repository that describes Sentry, and an instance of it.
func collecting(t *testing.T, sources string) (*world, Machine, instance.Dir) {
	t.Helper()
	w, m := newWorld(t)
	w.files[".fedor/ingress.json"] = sentryScope
	m.Look = func(_ context.Context, _ string, settings config.Harness, source string, scope config.RepoIngress) error {
		if settings.Kind != "cursor-cli" || source != "sentry" || scope.Sentry.Org != "example" {
			t.Error(settings, source, scope)
		}
		if w.fail["look"] {
			return ferr.New(ferr.KindProcess, "the login has expired")
		}
		return nil
	}
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	if !slices.Equal(offer.Sources, []string{"sentry"}) {
		t.Fatal(offer.Sources)
	}
	plan, err := m.Decide(bg, offer, Choice{Config: ConfigMinimal, Sources: sources})
	must(t, err)
	dir, err := m.Create(offer, plan)
	must(t, err)
	return w, m, dir
}

func (w *world) unit(m Machine, dir instance.Dir) string {
	data, _ := os.ReadFile(m.Services.UnitPath(machine.Collectors(dir.Name)))
	return string(data)
}

func TestCollectorsFollowTheSettings(t *testing.T) {
	t.Parallel()
	w, m, dir := collecting(t, "sentry")
	_, _, _, err := m.Continue(bg, dir)
	must(t, err)
	unit := w.unit(m, dir)
	for _, want := range []string{"<string>--collectors</string>", "<string>" + dir.Name + "</string>", "ingress.log", "/bin/fedor"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("no %s in %s", want, unit)
		}
	}
	changed, err := m.Tune(bg, dir, Settings{Sources: None})
	if err != nil || !slices.Equal(changed, []string{"sources"}) || w.unit(m, dir) != "" {
		t.Fatal(changed, err)
	}
	if _, err := m.Tune(bg, dir, Settings{Sources: "broken-base, sentry"}); err != nil || w.unit(m, dir) == "" {
		t.Fatal(err)
	}
	rec, _, err := instance.Load(w.home, dir.Name)
	must(t, err)
	must(t, m.Collectors(bg, dir, rec, false))
	w.fail["launchctl"] = true
	if m.Collectors(bg, dir, rec, true) == nil {
		t.Fatal("launchd refused")
	}
	if _, err := m.Tune(bg, dir, Settings{Sources: "sentry"}); err == nil {
		t.Fatal("the service did not start")
	}
	w.loaded = true
	w.fail["launchctl"], w.fail["bootout"] = false, true
	if _, err := m.Tune(bg, dir, Settings{Sources: None}); err == nil {
		t.Fatal("the service did not stop")
	}
	must(t, os.WriteFile(dir.IngressJSON(), []byte(`{"sentry":{"enabled":true}}`), 0o644))
	must(t, os.WriteFile(dir.ServiceState(), []byte("{"), 0o644))
	if m.Collectors(bg, dir, rec, false) == nil {
		t.Fatal("the choice is unknown")
	}
}

func TestSourcesThatCannotBeRead(t *testing.T) {
	t.Parallel()
	w, m, dir := collecting(t, None)
	for sources, want := range map[string]string{"jira": "no source is called jira", "grafana": "grafana.url, grafana.app is not set"} {
		if _, err := m.Tune(bg, dir, Settings{Sources: sources}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatal(sources, err)
		}
	}
	w.fail["look"] = true
	_, err := m.Tune(bg, dir, Settings{Sources: "sentry"})
	if stop := stopOf(t, err); stop.Flag != "--sources" || !strings.Contains(stop.Message, "the login has expired") {
		t.Fatal(stop)
	}
	offer, err := m.Probe(bg, filepath.Join(w.checkout))
	if err == nil && offer.Existing == "" {
		t.Fatal(offer)
	}
	offer.Harnesses, offer.Config, offer.Existing = []string{"cursor-cli"}, ConfigBase, ""
	if _, err := m.Decide(bg, offer, Choice{Config: ConfigMinimal, Sources: "sentry"}); err == nil {
		t.Fatal("init does not connect a source that is silent")
	}
	m.DryRun = true
	if err := m.checkSources(bg, nil, config.Harness{}, config.RepoIngress{Sentry: config.RepoSentry{Org: "a", Project: "b"}}, []string{"sentry"}); err != nil {
		t.Fatal("a dry run starts no session")
	}
	m.DryRun = false
	w.files[".fedor/ingress.json"] = "{"
	if _, err := m.Decide(bg, offer, Choice{Config: ConfigMinimal, Sources: "sentry"}); err == nil {
		t.Fatal("damaged settings of the repository")
	}
	if _, err := m.Tune(bg, dir, Settings{Sources: "sentry"}); err == nil {
		t.Fatal("damaged settings of the repository")
	}
	must(t, os.WriteFile(dir.Setup(), []byte("{"), 0o644))
	if _, err := m.Tune(bg, dir, Settings{Sources: "sentry"}); err == nil {
		t.Fatal("the base branch is unknown")
	}
}

// Without a stand-in the check runs the harness.
func TestLook(t *testing.T) {
	t.Parallel()
	_, m := newWorld(t)
	m.Runner = proc.OS{}
	tools := t.TempDir()
	program := filepath.Join(tools, "agent")
	text := `{\"answered\":true,\"items\":[]}`
	must(t, os.WriteFile(program, []byte("#!/bin/sh\n[ \"$1\" = mcp ] && { cat \""+tools+"/servers\"; exit; }\necho '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\""+text+"\"}]}}'\necho '{\"type\":\"result\",\"is_error\":false}'\n"), 0o755))
	settings := config.Harness{Kind: "cursor-cli", Command: program}
	scope := config.RepoIngress{Sentry: config.RepoSentry{Org: "a", Project: "b", Host: "https://sentry.io"}}
	if m.checkSources(bg, nil, settings, scope, []string{"sentry"}) == nil {
		t.Fatal("no server")
	}
	must(t, os.WriteFile(filepath.Join(tools, "servers"), []byte("sentry: ready\n"), 0o644))
	must(t, m.checkSources(bg, nil, settings, scope, []string{"broken-base", "sentry"}))
	ended, cancel := context.WithCancel(bg)
	cancel()
	if m.look(ended, "", settings, "sentry", scope) == nil {
		t.Fatal("the check was cancelled")
	}
}

func TestDeployWithDamagedChoice(t *testing.T) {
	t.Parallel()
	_, m, dir := collecting(t, None)
	must(t, os.WriteFile(dir.ServiceState(), []byte("{"), 0o644))
	if _, _, err := m.Deploy(bg, dir, instance.Record{Name: dir.Name}); err == nil {
		t.Fatal("whether the service starts at login is unknown")
	}
}

func TestSourcesNeedAPlace(t *testing.T) {
	w, m, dir := collecting(t, None)
	w.answers["mcp list"] = "sentry: ready\n"
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "none"))
	if m.look(bg, "", config.Harness{Kind: "cursor-cli"}, "sentry", config.RepoIngress{}) == nil {
		t.Fatal("no temporary directory")
	}
	t.Setenv("TMPDIR", t.TempDir())
	if m.look(bg, "", config.Harness{Kind: "cursor-cli", Command: filepath.Join(w.checkout, "none")}, "sentry", config.RepoIngress{}) == nil {
		t.Fatal("no program")
	}
	offer := Offer{Harnesses: []string{"cursor-cli"}, Checkout: w.checkout, BaseBranch: "main", remote: &remoteBase{files: map[string]*string{}}}
	w.files[".fedor/ingress.json"] = "{"
	if _, err := m.Decide(bg, offer, Choice{Config: ConfigMinimal, Sources: "sentry"}); err == nil || !strings.Contains(err.Error(), "ingress.json") {
		t.Fatal(err)
	}
	w.files[".fedor/ingress.json"] = sentryScope
	w.fail["look"] = true
	if _, err := m.Decide(bg, offer, Choice{Config: ConfigMinimal, Sources: "sentry"}); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatal(err)
	}
	must(t, os.WriteFile(dir.IngressJSON(), []byte("{"), 0o644))
	if m.Collectors(bg, dir, instance.Record{Name: dir.Name}, false) == nil {
		t.Fatal("damaged settings")
	}
}

// Cursor CLI keeps the login of a server for one directory, so the check and the
// collectors read in the same one, and the message names it.
func TestSourceKeepsItsDirectory(t *testing.T) {
	t.Parallel()
	w, m, dir := collecting(t, None)
	w.answers["mcp list"] = "sentry: ready\n"
	folder := ""
	m.Look = func(_ context.Context, in string, _ config.Harness, _ string, _ config.RepoIngress) error {
		folder = in
		return ferr.New(ferr.KindProcess, "the login is needed")
	}
	_, err := m.Tune(bg, dir, Settings{Sources: "sentry"})
	if stop := stopOf(t, err); folder != dir.SourceDir("sentry") || !strings.Contains(stop.Next, "cd '"+folder+"' && agent mcp login sentry") {
		t.Fatal(folder, stop.Next)
	}
	if next := m.connect(bg, "", config.Harness{Kind: "cursor-cli"}, "sentry"); !strings.Contains(next, "without --sources, then run fedor tune --sources sentry") {
		t.Fatal(next)
	}
	if next := m.connect(bg, folder, config.Harness{Kind: "claude-code"}, "sentry"); !strings.HasPrefix(next, "Connect the MCP server") {
		t.Fatal(next)
	}
	if m.look(bg, filepath.Join(dir.Setup(), "none"), config.Harness{Kind: "cursor-cli"}, "sentry", config.RepoIngress{}) == nil {
		t.Fatal("the directory cannot be made")
	}
	must(t, ingress.Save(dir.Ingress(), ingress.State{Run: ingress.Run{Source: "sentry", PID: os.Getpid()}}))
	_, err = m.Tune(bg, dir, Settings{Sources: "sentry"})
	if stop := stopOf(t, err); !strings.Contains(stop.Message, "are reading Sentry now") {
		t.Fatal(stop)
	}
	must(t, os.WriteFile(dir.Ingress(), []byte("{"), 0o644))
	if _, err := m.Tune(bg, dir, Settings{Sources: "sentry"}); err == nil {
		t.Fatal("the state of the collectors is damaged")
	}
}

// asking counts the sources that are read, and through which harness.
type asking struct {
	silent bool
	asked  []string
}

func (a *asking) look(_ context.Context, _ string, settings config.Harness, source string, _ config.RepoIngress) error {
	a.asked = append(a.asked, settings.Kind+" "+source)
	if a.silent {
		return ferr.New(ferr.KindProcess, "the login is needed")
	}
	return nil
}

// The collectors read through the harness of the instance, so another harness
// must be able to read what is on.
func TestAnotherHarnessReadsTheSources(t *testing.T) {
	t.Parallel()
	w, m, dir := collecting(t, "sentry,broken-base")
	delete(w.fail, "codex login")
	a := &asking{silent: true}
	m.Look = a.look
	before, _ := os.ReadFile(dir.HarnessJSON())
	_, err := m.Tune(bg, dir, Settings{Harness: "codex"})
	if stop := stopOf(t, err); !strings.Contains(stop.Message, "Sentry did not answer through codex") || !strings.Contains(stop.Next, "or --sources none") {
		t.Fatal(stop)
	}
	if after, _ := os.ReadFile(dir.HarnessJSON()); string(after) != string(before) {
		t.Fatalf("%s", after)
	}
	if _, err := m.Tune(bg, dir, Settings{Harness: "cursor-cli", Model: "m1"}); err != nil || len(a.asked) != 1 {
		t.Fatal("the same harness is not asked again", a.asked, err)
	}
	a.silent = false
	changed, err := m.Tune(bg, dir, Settings{Harness: "codex"})
	if err != nil || !slices.Equal(changed, []string{"kind"}) || !slices.Equal(a.asked, []string{"codex sentry", "codex sentry"}) {
		t.Fatal(changed, a.asked, err)
	}
}

// Together with a new list, the new harness is the one that is asked.
func TestAnotherHarnessWithAnotherList(t *testing.T) {
	t.Parallel()
	w, m, dir := collecting(t, "sentry")
	delete(w.fail, "codex login")
	a := &asking{silent: true}
	m.Look = a.look
	if _, err := m.Tune(bg, dir, Settings{Harness: "codex", Sources: "sentry"}); err == nil || !slices.Equal(a.asked, []string{"codex sentry"}) {
		t.Fatal(a.asked, err)
	}
	for _, in := range []Settings{{Harness: "codex", Sources: None}, {Harness: "cursor-cli"}} {
		if _, err := m.Tune(bg, dir, in); err != nil || len(a.asked) != 1 {
			t.Fatal("nothing is on", a.asked, err)
		}
	}
	must(t, os.WriteFile(dir.IngressJSON(), []byte("{"), 0o644))
	if _, err := m.Tune(bg, dir, Settings{MaxSlots: "2"}); err == nil {
		t.Fatal("damaged settings of the sources")
	}
}
