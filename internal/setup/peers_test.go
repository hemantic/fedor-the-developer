package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// share puts records on GitHub. Each key is a ref under refs/fedor/.
func (w *world) share(records map[string]string) {
	refs, texts := "", ""
	for ref, text := range records {
		sha := strings.ReplaceAll(ref, "/", "-")
		refs += sha + "\trefs/fedor/" + ref + "\n"
		texts += sha + " " + text + "\x00"
	}
	w.answers["ls-remote"], w.answers["log --no-walk"] = refs, texts
}

func active(labels string) string {
	return `{"labels":[` + labels + `],"active":"` + time.Now().UTC().Format(time.RFC3339) + `"}`
}

const stopped = `{"labels":[],"active":"2026-01-01T00:00:00Z"}`

func roles(name string) map[string]string {
	holder := `{"holder":"` + name + `"}`
	return map[string]string{"roles/general": holder, "roles/landing": holder, "roles/ingress": holder}
}

func with(records map[string]string, more ...string) map[string]string {
	for i := 0; i < len(more); i += 2 {
		records[more[i]] = more[i+1]
	}
	return records
}

func TestAnotherInstance(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	readyPair(w)
	w.share(with(roles("far"), "instances/far", active(`"docs"`)))
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	if len(offer.Instances) != 1 || offer.Instances[0].Name != "far" || offer.Existing != "" {
		t.Fatalf("%+v", offer.Instances)
	}
	_, err = m.Decide(bg, offer, Choice{})
	if stop := stopOf(t, err); stop.Flag != "--take-labels" || !strings.Contains(stop.Message, "far") {
		t.Fatalf("%+v", stop)
	}
	_, err = m.Decide(bg, offer, Choice{Roles: "king"})
	if stop := stopOf(t, err); stop.Flag != "--roles" || stop.Reason != ReasonUsage {
		t.Fatalf("%+v", stop)
	}
}

func TestAnotherInstanceIsConnected(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	readyPair(w)
	w.share(with(roles("far"), "instances/far", active(`"docs"`)))
	offer, err := m.Probe(bg, w.checkout)
	must(t, err)
	minimal, err := m.Decide(bg, offer, Choice{Config: ConfigMinimal, TakeLabels: "ui"})
	if err != nil || len(minimal.Labels) != 0 || !strings.Contains(strings.Join(minimal.Warnings, ""), "no label ui") {
		t.Fatalf("%+v %v", minimal, err)
	}
	plan, err := m.Decide(bg, offer, Choice{TakeLabels: "ui, go,ui", Roles: "landing"})
	must(t, err)
	if strings.Join(plan.TakeLabels, " ") != "ui go" || strings.Join(plan.Labels, " ") != "ui" || strings.Join(plan.Roles, " ") != "landing" {
		t.Fatalf("%+v", plan)
	}
	dir, err := m.Create(offer, plan)
	must(t, err)
	w.fail["push"] = true
	if _, _, _, err := m.Continue(bg, dir); err == nil {
		t.Fatal("the role did not move")
	}
	w.fail["push"] = false
	_, changed, _, err := m.Continue(bg, dir)
	if err != nil || strings.Join(changed, " ") != "role landing service" {
		t.Fatalf("%v %v", changed, err)
	}
	layers, err := config.Load(config.Source{Instance: dir})
	if err != nil || strings.Join(layers.Service.TakeLabels, " ") != "ui go" {
		t.Fatalf("%+v %v", layers.Service, err)
	}
}

func TestSecondInstanceOnTheSameMachine(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	m.Another = true
	_, err := m.Probe(bg, w.checkout)
	if stop := stopOf(t, err); !strings.Contains(stop.Message, "not finished") {
		t.Fatalf("%+v", stop)
	}
	must(t, registry.SaveSetup(dir.Setup(), registry.Setup{Config: ConfigMinimal, Done: true}))
	offer, err := m.Probe(bg, w.checkout)
	if err != nil || len(offer.Instances) != 1 || offer.Instances[0].Name != dir.Name || !offer.Instances[0].Silent {
		t.Fatalf("%+v %v", offer.Instances, err)
	}
	w.share(map[string]string{"instances/" + dir.Name: active("")})
	offer, err = m.Probe(bg, w.checkout)
	if err != nil || len(offer.Instances) != 1 || offer.Instances[0].Silent {
		t.Fatalf("%+v %v", offer.Instances, err)
	}
	must(t, os.WriteFile(dir.Setup(), []byte("{"), 0o644))
	if _, err := m.Probe(bg, w.checkout); err == nil {
		t.Fatal("an unreadable setup is not finished")
	}
}

func TestPeersThatCannotBeRead(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	w.fail["ls-remote"] = true
	if _, err := m.Probe(bg, w.checkout); err == nil {
		t.Fatal("nobody knows whether there is another instance")
	}
	m.DryRun = true
	if _, err := m.Probe(bg, w.checkout); err == nil {
		t.Fatal("a dry run needs the records too")
	}
	w.fail["ls-remote"], w.fail["include.path"] = false, true
	if _, err := m.Probe(bg, w.checkout); err == nil {
		t.Fatal("no settings")
	}
}

func TestTakeRoles(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	rec, _, err := instance.Load(m.Home, dir.Name)
	must(t, err)
	take := func(names ...string) ([]string, error) { return m.TakeRoles(bg, dir, rec, names) }
	if changed, err := take("landing", "general"); err != nil || len(changed) != 2 {
		t.Fatalf("%v %v", changed, err)
	}
	w.share(with(roles(dir.Name), "instances/"+dir.Name, active("")))
	if changed, err := take("landing"); err != nil || len(changed) != 0 {
		t.Fatalf("%v %v", changed, err)
	}
	w.share(with(roles("far"), "instances/"+dir.Name, active("")))
	if changed, err := take("landing"); err != nil || len(changed) != 1 {
		t.Fatalf("%v %v", changed, err)
	}
	w.fail["ls-remote"] = true
	if _, err := take("landing"); err == nil {
		t.Fatal("read")
	}
	must(t, os.WriteFile(dir.ServiceJSON(), []byte("{"), 0o644))
	if _, err := take("landing"); err == nil {
		t.Fatal("settings")
	}
}

func TestTuneShare(t *testing.T) {
	t.Parallel()
	w, m, dir := prepared(t, Choice{Config: ConfigMinimal}, func(*world) {})
	changed, err := m.Tune(bg, dir, Settings{TakeLabels: "ui,docs", Roles: "ingress"})
	if err != nil || strings.Join(changed, ", ") != "takeLabels, role ingress" {
		t.Fatalf("%v %v", changed, err)
	}
	if changed, err = m.Tune(bg, dir, Settings{TakeLabels: None}); err != nil || strings.Join(changed, ", ") != "takeLabels" {
		t.Fatalf("%v %v", changed, err)
	}
	layers, err := config.Load(config.Source{Instance: dir})
	if err != nil || len(layers.Service.TakeLabels) != 0 {
		t.Fatalf("%+v %v", layers.Service, err)
	}
	if changed, err = m.Tune(bg, dir, Settings{Roles: "landing"}); err != nil || len(changed) != 1 {
		t.Fatalf("%v %v", changed, err)
	}
	if _, err := m.Tune(bg, dir, Settings{Roles: "king"}); err == nil {
		t.Fatal("there is no such role")
	}
	w.fail["push"] = true
	if changed, err := m.Tune(bg, dir, Settings{TakeLabels: "ui", Roles: "landing"}); err == nil || len(changed) != 1 {
		t.Fatalf("%v %v", changed, err)
	}
	must(t, os.WriteFile(dir.InstanceJSON(), []byte("{"), 0o644))
	if _, err := m.Tune(bg, dir, Settings{TakeLabels: "ui"}); err == nil {
		t.Fatal("the instance cannot be read")
	}
}

func TestLeave(t *testing.T) {
	t.Parallel()
	w, m := newWorld(t)
	rec := instance.Record{Name: "me", Checkout: w.checkout}
	leaves := func(next, want string, records map[string]string) {
		t.Helper()
		w.share(records)
		out, err := m.Leave(bg, rec, next)
		if err != nil || out.Next != want {
			t.Fatalf("%+v %v", out, err)
		}
		must(t, out.Forget(bg))
	}
	stays := func(next, message string, records map[string]string) {
		t.Helper()
		w.share(records)
		_, err := m.Leave(bg, rec, next)
		if stop := stopOf(t, err); !strings.Contains(stop.Message, message) {
			t.Fatalf("%+v", stop)
		}
	}
	leaves("", "", map[string]string{})
	leaves("", "", with(roles("me"), "instances/me", active("")))
	leaves("", "far", with(roles("me"), "instances/me", active(""), "instances/far", active(""), "instances/old", stopped))
	leaves("old", "old", with(roles("me"), "instances/me", active(""), "instances/far", active(""), "instances/old", stopped))
	leaves("", "", with(roles("far"), "instances/me", active(""), "instances/far", active("")))
	stays("", "choose who gets the roles general, landing, ingress: far, near", with(roles("me"), "instances/me", active(""), "instances/far", active(""), "instances/near", active("")))
	stays("", "choose who gets", with(roles("me"), "instances/me", active(""), "instances/old", stopped))
	stays("nobody", "no other instance nobody", with(roles("me"), "instances/me", active("")))
	stays("", "still owns #12, #40", map[string]string{"claims/12": `{"owner":"me"}`, "claims/40": `{"owner":"me"}`, "claims/41": `{"owner":"me","ended":true}`, "instances/me": active("")})
	w.fail["ls-remote"] = true
	if _, err := m.Leave(bg, rec, ""); err == nil {
		t.Fatal("read")
	}
}

func TestDryRunNeedsATemporaryDirectory(t *testing.T) {
	w, m := newWorld(t)
	m.DryRun = true
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "none"))
	if _, err := m.Probe(bg, w.checkout); err == nil {
		t.Fatal("there is no place for the records")
	}
}
