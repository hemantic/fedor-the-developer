//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestTwoInstancesOfOneRepository adds a specialist next to the first
// instance, gives a task to it and back, and removes the first one.
func TestTwoInstancesOfOneRepository(t *testing.T) {
	t.Parallel()
	w := newWorld(t, doneBehaviour)
	w.connected()
	if got := w.json("init", "--config", "base", "--no-ci"); !got.OK {
		t.Fatalf("%+v", got.Error)
	}
	w.adopt()
	first := w.status().Instances[0].Name
	w.mergeSetup()
	w.until("the setup ends", func() bool { return w.status().Instances[0].Setup == "done" })

	if got := w.json("init"); !got.OK || len(got.Changed) != 0 || !strings.Contains(strings.Join(got.Warnings, ""), "--take-labels") {
		t.Fatalf("%+v", got)
	}
	w.until("GitHub knows the first instance", func() bool { return w.git(w.origin, "for-each-ref", "refs/fedor/roles") != "" })
	second := w.addSpecialist(first)

	w.openIssue(12, "Write the guide", "Text.", "go", "docs")
	w.openIssue(13, "Fix login", "Broken.", "go")
	w.until("both work", func() bool { return len(w.gh().list("pulls")) == 3 })
	said := strings.Join(w.commentsBy("operator"), "\n")
	if !strings.Contains(said, "`"+first+"` works on this issue") || !strings.Contains(said, "`"+second+"` works on this issue") {
		t.Fatal(said)
	}
	if out, code := w.fedor("why", "12", "--instance", first); code != 0 || !strings.Contains(out, "belongs to the instance "+second) {
		t.Fatal(out)
	}
	if got := w.json("remove", "--yes", "--instance", first); got.OK || !strings.Contains(got.Error.Message, "/transfer") {
		t.Fatalf("%+v", got)
	}
	w.moveAndRemove(first, second)
}

// moveAndRemove gives the last task of the first instance away and removes it.
func (w *world) moveAndRemove(first, second string) {
	t := w.t
	t.Helper()
	w.comment(13, "writer", "/transfer "+second)
	w.until("the task has moved", func() bool {
		out, code := w.fedor("why", "13", "--instance", second)
		return code == 0 && strings.Contains(out, "waits for a person")
	})
	w.until("the first instance lets it go", func() bool {
		out, _ := w.fedor("why", "13", "--instance", first)
		return strings.Contains(out, "belongs to the instance "+second)
	})
	if got := w.json("remove", "--yes", "--instance", first); !got.OK {
		t.Fatalf("%+v", got.Error)
	}
	out, _ := w.fedor("status")
	if !strings.Contains(out, "has the roles general, landing, ingress") || strings.Contains(out, "other instance") {
		t.Fatal(out)
	}
}

// addSpecialist connects a second instance that takes the label docs.
func (w *world) addSpecialist(first string) string {
	t := w.t
	t.Helper()
	got := w.json("init", "--take-labels", "docs")
	if !got.OK || !strings.Contains(strings.Join(got.Changed, ","), "label docs") {
		t.Fatalf("%+v %+v", got, got.Error)
	}
	second := ""
	for _, item := range w.status().Instances {
		if item.Name != first {
			second = item.Name
		}
	}
	w.write(filepath.Join(w.home, ".fedor", second, "settings", "service.json"), `{"tickIntervalMs":100,"accessTtlMs":1,"takeLabels":["docs"]}`)
	for _, step := range []string{"stop", "start"} {
		if out, code := w.fedor(step, "--instance", second); code != 0 {
			t.Fatal(out)
		}
	}
	w.until("GitHub knows the second instance", func() bool { return strings.Contains(w.git(w.origin, "for-each-ref", "refs/fedor/instances"), second) })
	return second
}
