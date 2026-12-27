package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/loop"
)

func TestInitTriesTheHarnessFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fedor(ExitOK, "init", "--config", "minimal", "--dry-run")
	if len(w.tried) != 0 {
		t.Fatal("a dry run started a session")
	}
	w.fail["trial"] = true
	has(t, w.fedor(ExitFail, "init", "--config", "minimal"), "cursor-cli did not complete a trial run", "could not edit a file")
	if list, _ := instance.List(w.home); len(list) != 0 {
		t.Fatal("an instance was created")
	}
}

// The agent of a slot reads another session from its worktree.
func TestReadSession(t *testing.T) {
	w := newWorld(t)
	dispatch := filepath.Join(w.checkout, ".dispatch")
	must(t, os.MkdirAll(filepath.Join(dispatch, "sessions"), 0o755))
	must(t, os.WriteFile(filepath.Join(dispatch, "sessions.json"), []byte(`[{"name":"1","kind":"codex","log":"sessions/1.log"}]`), 0o644))
	must(t, os.WriteFile(filepath.Join(dispatch, "sessions", "1.log"), []byte(`{"type":"item.completed","item":{"type":"agent_message","text":"I chose a queue"}}`), 0o644))
	has(t, w.fedor(ExitOK, loop.ReadSession, "1"), "I chose a queue")
	has(t, w.fedor(ExitFail, loop.ReadSession, "2"), "no session 2")
	t.Chdir(w.checkout)
	var out bytes.Buffer
	if code := RunWith([]string{loop.ReadSession, "1"}, &out, &out, Options{}); code != ExitOK {
		t.Fatal(out.String())
	}
	if help := w.fedor(ExitOK, "help"); strings.Contains(help, "__") {
		t.Fatal("help lists an internal entry")
	}
}

func TestWatchBB(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.answers["bb thread spawn"] = `{"id":"t1"}`
	w.answers["bb thread show"] = `{"id":"t1","status":"idle"}`
	w.answers["bb thread output"] = "I did it"
	settings := `{"kind":"bb","bb":{"projectId":"p1"}}`
	has(t, w.fedor(ExitOK, harness.WatchBB, settings, w.checkout, "/prompt.md", ""), `"session":"t1"`, "I did it")
	var out bytes.Buffer
	if code := RunWith([]string{harness.WatchBB}, &out, &out, Options{}); code != ExitFail {
		t.Fatal(out.String())
	}
}
