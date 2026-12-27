package cli

import (
	"os"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/lock"
)

const scopes = `{"sentry":{"org":"example","project":"example-app"},"aikido":{"repoName":"example-app"}}`

func TestSourcesOfAnInstance(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	w.files[".fedor/ingress.json"] = scopes
	has(t, w.fedor(ExitFail, "tune", "--sources", "grafana"), "grafana.url", ".fedor/ingress.json", "pull request")
	w.fail["look sentry"] = true
	has(t, w.fedor(ExitFail, "tune", "--sources", "sentry"), "the login has expired", "MCP server")
	w.fail["look sentry"] = false
	has(t, w.fedor(ExitUsage, "tune", "--undo", "--sources", "sentry"), "goes without")
	has(t, w.fedor(ExitOK, "tune", "--sources", "sentry"), "are written")
	w.fail["bootout"] = true
	w.fedor(ExitFail, "tune", "--undo")
	w.fail["bootout"] = false
	w.fedor(ExitOK, "tune", "--sources", "sentry")
	has(t, w.fedor(ExitOK, "tune", "--undo"), "Took back sources")
	if w.collectors[dir.Name] || w.opt.Services.Installed(dir.Name+".ingress") {
		t.Fatal("the collectors run without a source")
	}
	has(t, w.fedor(ExitOK, "tune", "--sources", "sentry"), "are written")
	has(t, w.fedor(ExitOK, "status"), "source sentry: not checked yet")
	must(t, ingress.Save(dir.Ingress(), ingress.State{Problem: "collecting is paused", Sources: map[string]ingress.Source{"sentry": {Checked: time.Now(), Found: 3}}}))
	has(t, w.fedor(ExitOK, "status"), "3 found", "the collectors wait: collecting is paused")

	has(t, w.fedor(ExitOK, "stop"), "stopped")
	if w.collectors[dir.Name] {
		t.Fatal("the collectors run on")
	}
	has(t, w.fedor(ExitOK, "status"), "the collectors do not run")
	w.fedor(ExitOK, "start")
	w.fedor(ExitOK, "disable")
	w.fedor(ExitOK, "enable")
	w.fedor(ExitOK, "start")
	if !w.collectors[dir.Name] {
		t.Fatal("the collectors do not run")
	}
	must(t, os.WriteFile(dir.IngressJSON(), []byte("{"), 0o644))
	w.fedor(ExitFail, "start")
	must(t, os.Remove(dir.IngressJSON()))
	w.fedor(ExitOK, "remove", "--yes")
	if w.collectors[dir.Name] || w.opt.Services.Installed(dir.Name+".ingress") {
		t.Fatal("the second service is left")
	}
}

func TestRemoveNeedsStoppedCollectors(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	started, err := lock.StartOf(os.Getpid())
	must(t, err)
	must(t, durable.WriteJSON(dir.IngressLock(), durable.Lock{PID: os.Getpid(), StartedAt: started}))
	has(t, w.fedor(ExitFail, "remove", "--yes"), "still runs in the foreground")
}

func TestInitAsksAboutSources(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.files[".fedor/ingress.json"] = scopes
	has(t, w.answer("q\n", ExitOK, "init", "--config", "minimal"), "describes sentry, aikido", "Cancelled")
	has(t, w.answer("sentry\n4\n\nyes\n", ExitOK, "init", "--config", "minimal"), "open issues about problems in sentry", "is ready")
	if len(w.collectors) != 1 {
		t.Fatal("the collectors do not run")
	}
}
