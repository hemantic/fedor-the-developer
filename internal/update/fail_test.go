package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// block puts a directory where a file has to be written.
func block(t *testing.T, path string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Join(path+".tmp", "x"), 0o755))
}

func TestFetchRefuses(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*rig){
		"was not built by the release workflow": func(r *rig) { r.fail["attestation verify"] = true },
		"refused: gh release download":          func(r *rig) { r.fail["release download"] = true },
		"refused: gh api":                       func(r *rig) { r.fail["gh api"] = true },
		"contains the version 9.9.9":            func(r *rig) { r.about["1.1.0"] = About{Version: "9.9.9"} },
		"about":                                 func(r *rig) { r.fail[Entry+" "+ModeAbout] = true },
		"the archive has no program":            func(r *rig) { r.empty = true },
		"download directory": func(r *rig) {
			must(r.t, os.Chmod(r.paths.App(), 0o555))
			r.t.Cleanup(func() { _ = os.Chmod(r.paths.App(), 0o755) })
		},
		"app directory": func(r *rig) { r.u.Home = home.New(filepath.Join(r.t.TempDir(), "none")); r.fileAsApp() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "1.0.0")
			r.publish("1.1.0", time.Hour, false)
			change(r)
			_, err := r.u.Update(background)
			if name == "app directory" {
				err = r.u.fetch(background, "1.1.0")
			}
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatal(err)
			}
			r.uses("1.0.0")
			if _, err := os.Stat(Program(r.paths, "1.1.0")); err == nil {
				t.Fatal("the archive was installed")
			}
		})
	}
}

func (r *rig) fileAsApp() {
	must(r.t, os.MkdirAll(r.u.Home.Root, 0o755))
	must(r.t, os.WriteFile(r.u.Home.App(), nil, 0o644))
}

func TestUnpack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "out")
	other, plain := filepath.Join(dir, "other.tar.gz"), filepath.Join(dir, "plain.tar.gz")
	pack(t, other, "elsewhere/fedor", "x")
	must(t, os.WriteFile(plain, []byte("no archive"), 0o644))
	good := filepath.Join(dir, "good.tar.gz")
	pack(t, good, "fedor", strings.Repeat("x", 5000))
	data, err := os.ReadFile(good)
	must(t, err)
	cut := filepath.Join(dir, "cut.tar.gz")
	must(t, os.WriteFile(cut, data[:len(data)/2], 0o644))
	for _, archive := range []string{dir + "/none", other, plain, cut} {
		if unpack(archive, target) == nil {
			t.Fatal(archive)
		}
	}
	if unpack(good, dir) == nil {
		t.Fatal("a directory is no target")
	}
	if writeProgram(target, failing{}) == nil {
		t.Fatal("the archive broke off")
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, errors.New("broken") }

func TestAnswersThatCannotBeRead(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	r.list = nil
	broken := Updater{Runner: textRunner{r}}
	if _, err := broken.releases(background); err == nil {
		t.Fatal("releases")
	}
	if _, err := askAbout(background, textRunner{r}, "x"); err == nil {
		t.Fatal("about")
	}
	if _, err := doubts(background, textRunner{r}, "x", ModeCheck); err == nil {
		t.Fatal("doubts")
	}
	if _, err := doubts(background, r, r.paths.Root+"/none/fedor", ModeCheck); err == nil {
		t.Fatal("no program")
	}
}

// Every write of a switch may fail. The machine keeps the version that it has.
func TestSwitchFails(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*rig, instance.Dir){
		"recovery mark": func(r *rig, _ instance.Dir) { block(r.t, recoverFile(r.paths)) },
		"state":         func(r *rig, _ instance.Dir) { block(r.t, statePath(r.paths)) },
		"previous":      func(r *rig, _ instance.Dir) { block(r.t, previousFile(r.paths)) },
		"convert":       func(r *rig, _ instance.Dir) { r.fail[Entry+" "+ModeConvert] = true },
		"doubt":         func(r *rig, _ instance.Dir) { r.doubts[ModeConvert+"1.1.0"] = "a key" },
		"snapshot": func(r *rig, _ instance.Dir) {
			must(r.t, os.WriteFile(filepath.Join(r.paths.Machine(), "updates"), nil, 0o644))
		},
		"unreadable": func(r *rig, dir instance.Dir) { must(r.t, os.Chmod(dir.ServiceJSON(), 0)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "1.0.0")
			r.have("1.1.0")
			dir := r.instance()
			must(t, os.MkdirAll(r.paths.Machine(), 0o755))
			must(t, os.WriteFile(dir.ServiceJSON(), []byte("{}"), 0o644))
			change(r, dir)
			if _, err := r.u.To(background, "1.1.0"); err == nil {
				t.Fatal("it went through")
			}
			if Current(r.paths) != "1.0.0" || r.state().Txn != nil {
				t.Fatal(Current(r.paths), r.state())
			}
		})
	}
}

// A switch that cannot be finished now stays open for the next process.
func TestRestoreFails(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]func(*rig) string{
		"state":    func(r *rig) string { return statePath(r.paths) },
		"current":  func(r *rig) string { return currentFile(r.paths) },
		"previous": func(r *rig) string { return previousFile(r.paths) },
		"slots":    func(r *rig) string { return filepath.Join(r.paths.Root, "gone", "slots.json") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, "1.1.0")
			txn := Txn{ID: "x", Old: "1.0.0", New: "1.1.0", Previous: "0.9.0", Step: StepRollingBack, Kept: true}
			state := State{Txn: &txn, Failure: &Failure{Reason: "it hung"}}
			must(t, save(r.paths, state))
			must(t, os.MkdirAll(filepath.Join(snapshotDir(r.paths, txn), "gone"), 0o755))
			must(t, os.WriteFile(filepath.Join(snapshotDir(r.paths, txn), "gone", "slots.json"), []byte("{}"), 0o644))
			block(t, path(r))
			if r.u.Resume(background) == nil || r.state().Txn == nil {
				t.Fatal("it is not finished", r.state())
			}
			if name == "state" {
				state.Txn = &txn
				if r.u.restore(&state, errors.New("x")) == nil || state.Txn == nil || r.u.commit(&state) == nil {
					t.Fatal("the state was not written")
				}
			}
		})
	}
	r := newRig(t, "1.1.0")
	txn := Txn{ID: "x"}
	path := filepath.Join(snapshotDir(r.paths, txn), "slots.json")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, nil, 0))
	if r.u.bringBack(txn) == nil {
		t.Fatal("the kept file cannot be read")
	}
	must(t, os.Chmod(filepath.Dir(path), 0))
	defer func() { _ = os.Chmod(filepath.Dir(path), 0o755) }()
	if r.u.bringBack(txn) == nil {
		t.Fatal("the kept files cannot be listed")
	}
}

func TestDamagedFiles(t *testing.T) {
	t.Parallel()
	r := newRig(t, "")
	if _, err := r.u.Update(background); err == nil || !strings.Contains(err.Error(), "no version is installed") {
		t.Fatal(err)
	}
	must(t, writeName(currentFile(r.paths), "1.0.0"))
	must(t, writeName(previousFile(r.paths), "0.9.0"))
	must(t, os.WriteFile(statePath(r.paths), []byte("{"), 0o644))
	_, look := r.u.Look(background)
	if look == nil || r.u.Resume(background) == nil || r.u.Auto(background) == nil {
		t.Fatal("the state is damaged")
	}
	must(t, os.Remove(statePath(r.paths)))
	settings := filepath.Join(r.paths.Machine(), "settings.json")
	must(t, os.WriteFile(settings, []byte("{"), 0o644))
	if _, err := r.u.Look(background); err == nil {
		t.Fatal("look")
	}
	if _, err := r.u.Update(background); err == nil {
		t.Fatal("update")
	}
	must(t, os.Remove(settings))
	r.fail["gh api"] = true
	if _, err := r.u.Look(background); err == nil {
		t.Fatal("GitHub is away")
	}
	if err := r.u.Auto(background); err == nil || r.state().Problem == "" {
		t.Fatal("GitHub is away", err)
	}
}

func TestDamagedVersions(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	must(t, writeName(previousFile(r.paths), "0.9.0"))
	r.have("0.9.0")
	r.fail[ModeAbout] = true
	if _, err := r.u.Back(background); err == nil {
		t.Fatal("it says nothing")
	}
	r.fail[ModeAbout], r.fail[ModeCheck] = false, true
	if _, err := r.u.Back(background); err == nil {
		t.Fatal("it does not check")
	}
	must(t, os.RemoveAll(lockPath(r.paths)))
	must(t, os.MkdirAll(filepath.Join(lockPath(r.paths), "x"), 0o755))
	if _, err := r.u.Update(background); err == nil || r.u.Resume(background) == nil || Orphaned(r.paths) {
		t.Fatal("no lock")
	}
}

// A process that is stopped while the new version verifies leaves the switch
// open.
func TestAutoIsStopped(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	stopped, stop := context.WithCancel(background)
	r.serve(Unit{Instance: dir.Name}, func(txn Txn, answer Answer) Answer {
		if txn.Step == StepVerifying {
			stop()
			return Answer{Version: txn.New, Stage: StageStarting}
		}
		return good(txn, answer)
	})
	r.publish("1.1.0", 2*day, false)
	if err := r.u.Auto(stopped); err == nil || r.state().Txn == nil {
		t.Fatal(err)
	}
	must(t, os.Remove(statePath(r.paths)))
	must(t, os.MkdirAll(statePath(r.paths), 0o755))
	if _, err := Load(r.paths); err == nil || !strings.HasSuffix(Log(r.paths), "update.log") {
		t.Fatal("a directory is no state")
	}
}

func TestReadable(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	dir := r.instance()
	if found := Readable(r.paths, true); len(found) != 0 {
		t.Fatal(found)
	}
	must(t, os.WriteFile(filepath.Join(dir.State(), "queue.json"), []byte("{"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir.State(), "heartbeat.json"), []byte("{"), 0o644))
	must(t, os.WriteFile(dir.HarnessJSON(), []byte(`{"unknown":1}`), 0o644))
	found := Readable(r.paths, false)
	if len(found) != 1 || !strings.Contains(found[0].Text, "queue.json is damaged") || !strings.Contains(found[0].Text, "unknown") || strings.Contains(found[0].Text, "heartbeat") {
		t.Fatal(found)
	}
	must(t, os.Chmod(filepath.Join(dir.State(), "queue.json"), 0))
	if err := ReadState(dir); err == nil {
		t.Fatal("unreadable")
	}
	must(t, os.RemoveAll(dir.State()))
	_ = registry.File{}
}

func TestSkills(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	user := filepath.Dir(r.paths.Root)
	if state, err := PutSkills(r.paths, "1.0.0", false); err != nil || len(state.Files) != 0 {
		t.Fatal("nobody installed skills", state, err)
	}
	must(t, os.MkdirAll(filepath.Join(user, ".claude"), 0o755))
	theirs := filepath.Join(user, ".agents", "skills", "issue-worker", "SKILL.md")
	must(t, os.MkdirAll(filepath.Dir(theirs), 0o755))
	must(t, os.WriteFile(theirs, []byte("mine"), 0o644))
	state, err := PutSkills(r.paths, "1.0.0", true)
	must(t, err)
	if len(state.Dirs) != 2 || len(state.Kept) != 1 || state.Kept[0] != theirs || readName(theirs) != "mine" {
		t.Fatalf("%+v", state)
	}
	setup := filepath.Join(user, ".claude", "skills", "dispatch-loop", "SKILL.md")
	if text := readName(setup); !strings.Contains(text, "/blob/v1.0.0/docs/architecture.md") || strings.Contains(text, "](../") {
		t.Fatal(text)
	}
}

func TestSkillsFollowTheVersion(t *testing.T) {
	t.Parallel()
	r := newRig(t, "1.0.0")
	user := filepath.Dir(r.paths.Root)
	must(t, os.MkdirAll(filepath.Join(user, ".claude"), 0o755))
	state, err := PutSkills(r.paths, "1.0.0", true)
	must(t, err)
	setup := filepath.Join(user, ".claude", "skills", "dispatch-loop", "SKILL.md")
	must(t, os.WriteFile(setup, []byte("changed"), 0o644))
	old := filepath.Join(user, ".claude", "skills", "old-one", "SKILL.md")
	must(t, os.MkdirAll(filepath.Dir(old), 0o755))
	must(t, os.WriteFile(old, []byte("old"), 0o644))
	state.Files[old] = hashOf([]byte("old"))
	writeSkills(t, r, state)
	next, err := PutSkills(r.paths, "dev", false)
	must(t, err)
	if len(next.Kept) != 1 || readName(setup) != "changed" || readName(old) != "" || next.Files[old] != "" {
		t.Fatalf("%+v", next)
	}
	if again, err := PutSkills(r.paths, "dev", false); err != nil || len(again.Kept) != 1 {
		t.Fatal(again, err)
	}
	must(t, os.WriteFile(skillsPath(r.paths), []byte("{"), 0o644))
	if _, err := PutSkills(r.paths, "dev", false); err == nil {
		t.Fatal("damaged")
	}
}

func writeSkills(t *testing.T, r *rig, state Skills) {
	t.Helper()
	data, err := encoded(state)
	must(t, err)
	must(t, os.WriteFile(skillsPath(r.paths), []byte(data.Stdout), 0o644))
}
