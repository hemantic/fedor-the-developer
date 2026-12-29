package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/loop"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// versions installs stand-ins for two releases and uses the first one.
func (w *world) versions(current string) {
	w.t.Helper()
	for _, version := range []string{"1.0.0", "1.1.0"} {
		must(w.t, durable.WriteAtomic(update.Program(w.home, version), []byte(version)))
		w.answers[update.Program(w.home, version)+" __update about"] = `{"version":"` + version + `","state":1}`
		w.answers[update.Program(w.home, version)+" __update check"] = `[]`
		w.answers[update.Program(w.home, version)+" __update convert"] = `[]`
	}
	w.setCurrent(current)
	w.releases()
	w.opt.Limits = update.Limits{Hold: 50 * time.Millisecond, Verify: 50 * time.Millisecond, Poll: time.Millisecond}
}

func (w *world) setCurrent(version string) {
	must(w.t, durable.WriteAtomic(filepath.Join(w.home.App(), "current"), []byte(version+"\n")))
}

func (w *world) releases(versions ...string) {
	list := []map[string]any{}
	for _, version := range versions {
		list = append(list, map[string]any{"tag_name": "v" + version, "published_at": time.Now().Add(-time.Hour), "assets": []map[string]string{{"name": update.Archive("darwin", "arm64")}, {"name": update.Archive("darwin", "x64")}, {"name": update.Archive("linux", "arm64")}, {"name": update.Archive("linux", "x64")}}})
	}
	data, err := json.Marshal(list)
	must(w.t, err)
	w.answers["/releases"] = string(data)
}

func (w *world) saveUpdate(state update.State) {
	w.t.Helper()
	must(w.t, durable.WriteJSON(filepath.Join(w.home.Machine(), "update.json"), state))
}

func TestUpdateCommand(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	has(t, w.fedor(ExitFail, "update"), "no version is installed")
	w.versions("1.0.0")
	has(t, w.fedor(ExitOK, "update", "--check"), "The machine has 1.0.0. There is no newer release.")
	has(t, w.fedor(ExitOK, "update"), "has 1.0.0 already")
	w.releases("1.1.0")
	has(t, w.fedor(ExitOK, "update", "--dry-run"), "would install 1.1.0 over 1.0.0", "By itself, the machine installs 1.1.0 after")
	has(t, w.fedor(ExitOK, "update"), "uses 1.1.0 now, after 1.0.0")
	has(t, w.fedor(ExitOK, "update", "--back"), "uses 1.0.0 now")
	has(t, w.fedor(ExitOK, "update", "--to", "1.1.0"), "uses 1.1.0 now")
	has(t, w.fedor(ExitFail, "update"), "--unpin")
	has(t, w.fedor(ExitOK, "autoupdate"), "stays on 1.1.0")
	has(t, w.fedor(ExitOK, "update", "--unpin", "--dry-run"), "Would follow")
	has(t, w.fedor(ExitOK, "update", "--unpin"), "follows the releases again")
	has(t, w.fedor(ExitUsage, "update", "--to", "newest"), "three numbers")
	has(t, w.fedor(ExitUsage, "update", "--back", "--unpin"), "do not go together")
	must(t, os.WriteFile(filepath.Join(w.home.Machine(), "settings.json"), []byte("{"), 0o644))
	w.fedor(ExitFail, "update", "--unpin")
	w.fedor(ExitFail, "update", "--check")
}

func TestAutoupdateCommand(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	has(t, w.fedor(ExitOK, "autoupdate"), "No version is installed")
	w.versions("1.0.0")
	has(t, w.fedor(ExitOK, "autoupdate"), "version 1.0.0, follows the releases after 24 hours")
	has(t, w.fedor(ExitOK, "autoupdate", "on", "--delay", "48", "--dry-run"), "Would turn automatic updates on")
	has(t, w.fedor(ExitOK, "autoupdate", "on", "--delay", "48"), "Automatic updates are on")
	has(t, w.fedor(ExitOK, "autoupdate"), "after 48 hours")
	w.fedor(ExitOK, "autoupdate", "off")
	has(t, w.fedor(ExitOK, "autoupdate"), "is updated by hand")
	w.fedor(ExitOK, "autoupdate", "on")
	w.setCurrent("dev-1")
	has(t, w.fedor(ExitOK, "autoupdate"), "follows no release")
	has(t, w.fedor(ExitUsage, "autoupdate", "maybe"), "on or off")
	has(t, w.fedor(ExitUsage, "autoupdate", "--delay", "3"), "on or off")
	has(t, w.fedor(ExitUsage, "autoupdate", "off", "--delay", "3"), "only with on")
	w.fedor(ExitUsage, "autoupdate", "on", "--delay", "soon")
	must(t, os.WriteFile(filepath.Join(w.home.Machine(), "update.json"), []byte("{"), 0o644))
	w.fedor(ExitFail, "autoupdate")
	w.fedor(ExitFail, "autoupdate", "on")
	w.fedor(ExitFail, "pause")
}

func TestStatusShowsUpdates(t *testing.T) {
	t.Parallel()
	w, _ := connected(t)
	w.versions("1.0.0")
	at := time.Now()
	w.saveUpdate(update.State{
		Checked: at, Problem: "GitHub is away", Waiting: &update.Waiting{Version: "1.2.0", From: at},
		Failure: &update.Failure{Version: "1.1.0", Reason: "it hung"}, Question: &update.Question{Version: "1.1.0", Text: "an unknown key"},
		Txn: &update.Txn{ID: "x", Old: "1.0.0", New: "1.1.0", Step: update.StepBarrier},
	})
	must(t, durable.WriteJSON(filepath.Join(w.home.Machine(), "skills.json"), update.Skills{Kept: []string{"/skills/mine"}}))
	has(t, w.fedor(ExitOK, "status"), "version 1.0.0", "checked ", "version 1.2.0 is installed after", "1.1.0 was not kept: it hung", "waits for a decision: an unknown key",
		"the last look for a release failed: GitHub is away", "switches from 1.0.0 to 1.1.0 now", "/skills/mine was changed here")
	has(t, w.fedor(ExitFail, "pause"), "switches from 1.0.0 to 1.1.0 now", "fedor status")
}

func TestUpdateEntry(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.versions("1.0.0")
	has(t, w.fedor(ExitOK, update.Entry, update.ModeAbout), `"version":"dev"`)
	has(t, w.fedor(ExitOK, update.Entry, update.ModeCheck), "[]")
	has(t, w.fedor(ExitOK, update.Entry, update.ModeConvert), "[]")
	w.fedor(ExitOK, update.Entry, update.ModeSkills)
	w.fedor(ExitOK, update.Entry, update.ModeAuto)
	w.fedor(ExitOK, update.Entry, update.ModeResume)
	has(t, w.fedor(ExitFail, update.Entry, "other"), "internal entry")
}

// A service that has to restart becomes the starter, or its own program when
// it runs from a checkout.
func TestRestart(t *testing.T) {
	defer func(old func(string, []string, []string) error) { execProgram = old }(execProgram)
	started := ""
	execProgram = func(program string, _, _ []string) error {
		started = program
		return errors.New("not replaced")
	}
	w, dir := connected(t)
	w.versions("1.0.0")
	must(t, os.RemoveAll(dir.Lock()))
	w.saveUpdate(update.State{Txn: &update.Txn{ID: "x", Old: "1.0.0", New: "1.1.0", Step: update.StepRollingBack}})
	old := runLoop
	defer func() { runLoop = old }()
	runLoop = func(context.Context, *loop.Service) error { return loop.ErrRestart }
	has(t, w.fedor(ExitFail, "daemon", "run"), "not replaced")
	started = ""
	c := &call{opt: w.opt, paths: w.home}
	if c.restart() == nil || started != w.opt.Program {
		t.Fatal(started)
	}
	c.opt.Program = update.Program(w.home, "1.0.0")
	if c.restart() == nil || started != update.Starter(w.home) {
		t.Fatal(started)
	}
}

func TestInitAsksAboutUpdates(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fedor(ExitOK, "init", "--config", "minimal", "--autoupdate", "off")
	settings, err := machine.LoadSettings(w.home)
	must(t, err)
	if settings.Update.Auto {
		t.Fatal("it follows the releases")
	}
	w.fedor(ExitUsage, "init", "--config", "minimal", "--autoupdate", "never")
}

func TestInstall(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	has(t, w.fedor(ExitUsage, installEntry, "--config", "everything"), "is one of", "fedor help init")
	if update.Current(w.home) != "" {
		t.Fatal("a wrong flag installed something")
	}
	has(t, w.fedor(ExitOK, installEntry, "--config", "minimal"), "is installed in "+w.home.Root, "export PATH=", "Fedor")
	version := update.Current(w.home)
	if version == "" {
		t.Fatal("nothing is installed")
	}
	has(t, w.fedor(ExitOK, "status"), "example-app", "version "+version)
	var out, errs bytes.Buffer
	if code := RunWith([]string{installEntry, "--json"}, &out, &errs, w.opt); code != ExitOK || json.Unmarshal(out.Bytes(), &struct{}{}) != nil {
		t.Fatal(code, out.String())
	}
	has(t, errs.String(), "was installed already")
}

func TestInstallOutsideAnApplication(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.remote = ""
	has(t, w.fedor(ExitOK, installEntry), "Ready harnesses: cursor-cli", "No repository was connected", "init")
	other := newWorld(t)
	other.remote = ""
	other.missing = map[string]bool{"agent": true, "claude": true, "codex": true, "bb": true}
	has(t, other.fedor(ExitOK, installEntry, "--json"), `"harnesses": []`)
	has(t, other.fedor(ExitOK, installEntry), "No supported harness is ready yet")
}

func TestInstallFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.missing["git"] = true
	has(t, w.fedor(ExitFail, installEntry), "git is not installed")
	w = newWorld(t)
	must(t, os.WriteFile(w.home.Root, nil, 0o644))
	w.fedor(ExitFail, installEntry)
	w = newWorld(t)
	must(t, os.Remove(w.opt.Program))
	w.fedor(ExitFail, installEntry)
	w = newWorld(t)
	must(t, os.MkdirAll(w.home.Machine(), 0o755))
	must(t, os.WriteFile(filepath.Join(w.home.Machine(), "skills.json"), []byte("{"), 0o644))
	has(t, w.fedor(ExitOK, installEntry, "--config", "minimal"), "the skills were not written")
}

func TestInstallPutsTheCommandOnThePath(t *testing.T) {
	w := newWorld(t)
	user := filepath.Dir(w.home.Root)
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("PATH", "/bin")
	text := w.fedor(ExitOK, installEntry, "--config", "minimal")
	has(t, text, "was set up in "+filepath.Join(user, ".zshenv"), "New terminals find the command fedor")
	if strings.Count(text, "export PATH=") != 2 {
		t.Fatal("the hint is not repeated after fedor init", text)
	}
	w = newWorld(t)
	w.remote = ""
	user = filepath.Dir(w.home.Root)
	t.Setenv("PATH", "/bin:"+filepath.Join(user, "bin"))
	must(t, os.Mkdir(filepath.Join(user, ".zshenv"), 0o755))
	text = w.fedor(ExitOK, installEntry)
	has(t, text, "was set up in "+filepath.Join(user, "bin", "fedor"), "setting up the command fedor")
	if strings.Contains(text, "export PATH=") {
		t.Fatal("this terminal finds it already", text)
	}
	t.Setenv("PATH", "/bin")
	has(t, w.fedor(ExitOK, installEntry), "add this to the profile of your shell")
}

func TestOrElse(t *testing.T) {
	t.Parallel()
	if orElse("", "x") != "x" {
		t.Fatal("the other text")
	}
}
