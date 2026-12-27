package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/service"
)

var now = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// rig is one machine with a stand-in for GitHub and for the installed
// programs. A program is a file whose text is its version.
type rig struct {
	t     *testing.T
	paths home.Paths
	u     Updater

	mu    sync.Mutex
	calls []string
	list  []map[string]any
	// about, doubts, and fail change what the programs and gh answer.
	about  map[string]About
	doubts map[string]string
	fail   map[string]bool
	// empty makes the archive hold another file.
	empty bool
}

func newRig(t *testing.T, current string) *rig {
	t.Helper()
	r := &rig{t: t, paths: home.New(filepath.Join(t.TempDir(), ".fedor")), about: map[string]About{}, doubts: map[string]string{}, fail: map[string]bool{}}
	r.u = Updater{
		Home: r.paths, Runner: r, Services: service.Manager{Runner: r, OS: "linux", UserHome: filepath.Dir(r.paths.Root)},
		Now: time.Now, Limits: Limits{Hold: 200 * time.Millisecond, Verify: 200 * time.Millisecond, Poll: time.Millisecond}, OS: "linux", Arch: "arm64",
	}
	if current != "" {
		r.have(current)
		must(t, writeName(currentFile(r.paths), current))
	}
	return r
}

func (r *rig) have(version string) {
	r.t.Helper()
	must(r.t, durable.WriteAtomic(Program(r.paths, version), []byte(version)))
}

func (r *rig) publish(version string, age time.Duration, withdrawn bool) {
	r.list = append(r.list, map[string]any{
		"tag_name": "v" + version, "prerelease": withdrawn, "published_at": time.Now().Add(-age),
		"assets": []map[string]string{{"name": Archive("linux", "arm64")}},
	})
}

func (r *rig) LookPath(name string) (string, error) { return name, nil }

func (r *rig) called(text string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, call := range r.calls {
		if strings.Contains(call, text) {
			n++
		}
	}
	return n
}

func (r *rig) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	line := name + " " + strings.Join(args, " ")
	r.mu.Lock()
	r.calls = append(r.calls, line)
	broken := false
	for text, fails := range r.fail {
		broken = broken || fails && strings.Contains(line, text)
	}
	r.mu.Unlock()
	if broken {
		return proc.Result{}, errors.New("refused: " + line)
	}
	switch {
	case strings.HasSuffix(name, "/fedor"):
		return r.program(name, args[1])
	case strings.HasPrefix(line, "gh api repos/") && strings.Contains(line, "/releases"):
		return encoded(r.list)
	case strings.HasPrefix(line, "gh release download v"):
		inside := "fedor"
		if r.empty {
			inside = "README.md"
		}
		pack(r.t, filepath.Join(args[len(args)-1], Archive("linux", "arm64")), inside, strings.TrimPrefix(args[2], "v"))
	case strings.HasPrefix(line, "gh issue create"):
		return proc.Result{Stdout: "https://github.com/owner/example-app/issues/77\n"}, nil
	}
	return proc.Result{}, nil
}

func (r *rig) program(path, mode string) (proc.Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return proc.Result{}, err
	}
	version := string(data)
	switch mode {
	case ModeAbout:
		about, ok := r.about[version]
		if !ok {
			about = About{Version: version, State: StateFormat}
		}
		return encoded(about)
	case ModeCheck, ModeConvert:
		found := []Doubt{}
		if text := r.doubts[mode+version]; text != "" {
			found = append(found, Doubt{"example-app-aaaaaa", text})
		}
		return encoded(found)
	default:
		return proc.Result{}, nil
	}
}

func encoded(value any) (proc.Result, error) {
	data, err := json.Marshal(value)
	return proc.Result{Stdout: string(data)}, err
}

func pack(t *testing.T, path, name, text string) {
	t.Helper()
	file, err := os.Create(path)
	must(t, err)
	zipped := gzip.NewWriter(file)
	out := tar.NewWriter(zipped)
	must(t, out.WriteHeader(&tar.Header{Name: "./LICENSE", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644}))
	_, err = out.Write([]byte("x"))
	must(t, err)
	must(t, out.WriteHeader(&tar.Header{Name: "./" + name, Typeflag: tar.TypeReg, Size: int64(len(text)), Mode: 0o755}))
	_, err = out.Write([]byte(text))
	must(t, errors.Join(err, out.Close(), zipped.Close(), file.Close()))
}

func (r *rig) instance() instance.Dir {
	r.t.Helper()
	dir, err := instance.Create(r.paths, instance.Record{Name: "example-app-aaaaaa", Repository: "owner/example-app", Checkout: r.t.TempDir()})
	must(r.t, err)
	return dir
}

// serve plays a service of the instance: this process holds its lock, and
// react answers the switch as the loop of a service does.
func (r *rig) serve(unit Unit, react func(txn Txn, answer Answer) Answer) {
	r.t.Helper()
	dir := instance.Dir{Home: r.paths, Name: unit.Instance}
	hold, file := dir.LockHold(), dir.Lock()
	if unit.Collectors {
		hold, file = dir.IngressHold(), dir.IngressLock()
	}
	held, err := lock.Acquire(hold, file)
	must(r.t, err)
	stop := make(chan struct{})
	var done sync.WaitGroup
	done.Add(1)
	go func() {
		defer done.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			state, err := Load(r.paths)
			if err != nil || state.Txn == nil {
				continue
			}
			before := LoadAnswer(r.paths, unit, state.Txn.ID)
			if after := react(*state.Txn, before); after != before {
				after.Txn = state.Txn.ID
				_ = SaveAnswer(r.paths, unit, after)
			}
		}
	}()
	r.t.Cleanup(func() {
		close(stop)
		done.Wait()
		_ = held.Close()
	})
}

// good is a service that does what an update expects.
func good(txn Txn, _ Answer) Answer {
	switch txn.Step {
	case StepVerifying:
		return Answer{Version: txn.New, Stage: StageVerified, Starts: 1}
	case StepBarrier, StepRollingBack:
	}
	return Answer{Version: txn.Old, Stage: StageHeld}
}

func (r *rig) state() State {
	r.t.Helper()
	state, err := Load(r.paths)
	must(r.t, err)
	return state
}

func (r *rig) uses(version string) {
	r.t.Helper()
	if got := Current(r.paths); got != version {
		r.t.Fatalf("uses %q, not %q: %+v", got, version, r.state())
	}
	if _, err := os.Stat(recoverFile(r.paths)); err == nil {
		r.t.Fatal("the recovery mark stayed")
	}
	if r.state().Txn != nil {
		r.t.Fatal("the switch is open")
	}
}

func slotWith(dir instance.Dir, version string) error {
	return registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{"12": {Issue: 12, Sessions: []registry.Session{{Name: "1", Version: version}}}}})
}

// textRunner answers everything with something that is not JSON.
type textRunner struct{ *rig }

func (textRunner) Run(context.Context, string, string, ...string) (proc.Result, error) {
	return proc.Result{Stdout: "no json"}, nil
}
