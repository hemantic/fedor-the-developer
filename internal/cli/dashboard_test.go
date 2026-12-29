package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/dashboard"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// shown is what the page would get now.
func shown(t *testing.T, w *world) boardState {
	t.Helper()
	return (&call{opt: w.opt, paths: home.New(w.opt.Home)}).board()
}

func TestDashboardCommand(t *testing.T) {
	t.Parallel()
	w, _ := connected(t)
	var asked int
	w.opt.Board = func(server *dashboard.Server) func(context.Context, int, func(string)) error {
		return func(_ context.Context, port int, ready func(string)) error {
			asked = port
			ready("http://127.0.0.1:4317/")
			if board, ok := server.Snapshot().(boardState); !ok || len(board.Instances) != 1 {
				t.Errorf("%+v", board)
			}
			return nil
		}
	}
	has(t, w.fedor(ExitOK, "dashboard"), "http://127.0.0.1:4317/", "only reads", "ended")
	if asked != dashboardPort {
		t.Fatal(asked)
	}
	w.fedor(ExitOK, "dashboard", "--port", "0")
	if asked != 0 {
		t.Fatal(asked)
	}
	for _, port := range []string{"x", "-1", "65536"} {
		has(t, w.fedor(ExitUsage, "dashboard", "--port="+port), "0 to 65535")
	}
	w.opt.Board = nil
	busy, err := net.Listen("tcp", dashboard.Host+":0")
	must(t, err)
	defer func() { _ = busy.Close() }()
	address, _ := busy.Addr().(*net.TCPAddr)
	has(t, w.fedor(ExitFail, "dashboard", "--port", strconv.Itoa(address.Port)), "port", "fedor dashboard --port 0")
}

// one is a map with one failure.
func one[T any](kind retry.Kind, value T) map[retry.Kind]T {
	out := make(map[retry.Kind]T)
	out[kind] = value
	return out
}

func TestBoardShowsTheTasks(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	now := time.Now().UTC().Truncate(time.Second)
	slots := registry.File{Slots: map[string]registry.Slot{
		"12": {
			Issue: 12, Attempt: 2, Phase: "implement", Owner: "sdk", Wait: retry.WaitRunning, Stored: safety.StoredText{Title: "Export"},
			Sessions: []registry.Session{{Role: "primary", Kind: "claude-code", Phase: "implement", Started: now}},
		},
		"14": {Issue: 14, Phase: "review", Wait: retry.WaitPerson, PR: 15, Reason: "Comment /land."},
		"16": {Issue: 16, Phase: "awaiting_ci", Wait: retry.WaitCI, PR: 17, CISince: now},
		"18": {Issue: 18, Phase: "provisioning", Wait: retry.WaitRetry, Problem: retry.KindProvision},
		"19": {Issue: 19, Phase: "provisioning", Wait: retry.WaitRetry, Problem: retry.KindCheckFailed},
		"20": {Issue: 20, Phase: "landing", Wait: retry.WaitLanding, Land: true},
	}}
	must(t, registry.SaveSlots(dir.Slots(), slots))
	counts := one(retry.KindCheckFailed, 2)
	counts[retry.KindPrepush] = 0
	must(t, retry.Save(dir.Retries(), retry.File{Tasks: map[string]retry.Task{"19": {Counts: counts, NextAt: one(retry.KindCheckFailed, now)}}}))

	item := shown(t, w).Instances[0]
	sessions := []boardSession{{Role: "primary", Harness: "claude-code", Phase: "implement", Started: now}}
	task := func(issue int, change func(*boardTask)) boardTask {
		out := boardTask{taskState: taskOf(slots.Slots[strconv.Itoa(issue)]), Tries: make(map[retry.Kind]int), Sessions: []boardSession{}}
		change(&out)
		return out
	}
	want := []boardTask{
		task(12, func(b *boardTask) { b.Title, b.Owner, b.Attempt, b.Sessions = "Export", "sdk", 2, sessions }),
		task(14, func(b *boardTask) { b.NeedsPerson = true }),
		task(16, func(b *boardTask) { b.CISince = &now }),
		task(18, func(b *boardTask) { b.Problem = "provision" }),
		task(19, func(b *boardTask) {
			b.Problem, b.NextTry, b.Tries = "check-failed", &now, one(retry.KindCheckFailed, 2)
		}),
		task(20, func(b *boardTask) { b.Land = true }),
	}
	if got := mustJSON(t, item.Tasks); got != mustJSON(t, want) {
		t.Fatalf("%s\n%s", got, mustJSON(t, want))
	}
	if item.Problem != "" {
		t.Fatal(item.Problem)
	}
}

func TestBoardShowsTheRest(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	now := time.Now().UTC().Truncate(time.Second)
	must(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{
		"20": {Issue: 20, Phase: "landing", Wait: retry.WaitLanding, Land: true},
		"23": {Issue: 23, Phase: "landing", Wait: retry.WaitLanding, Land: true},
		"24": {Issue: 24, Phase: "landing", Wait: retry.WaitPerson, Land: true, LandStop: true},
	}}))
	must(t, registry.SaveHalt(dir.Halt(), registry.HaltFile{Halted: true, Missing: []string{"go"}}))
	must(t, registry.SaveHarnessPause(dir.HarnessPause(), retry.HarnessPause{Until: now.Add(time.Hour), Reason: "the login expired"}))
	must(t, landing.Save(dir.Queue(), landing.Queue{
		Batch: &landing.Batch{State: "testing", Members: []landing.Member{{Issue: 20}}, Candidate: "abc", Since: now, Tries: 1},
		Trial: &landing.Trial{Pending: [][]int{{23}}},
	}))
	must(t, os.MkdirAll(filepath.Dir(dir.Metrics()), 0o755))
	must(t, os.WriteFile(dir.Metrics(), []byte("dispatch_claimable{instance=\"x\"} 2\n"), 0o600))

	item := shown(t, w).Instances[0]
	want := boardQueue{State: "testing", Issues: []int{20}, Candidate: "abc", Since: &now, Tries: 1, Waiting: []int{23}, Suspects: [][]int{{23}}}
	if got := mustJSON(t, item.Queue); got != mustJSON(t, want) {
		t.Fatal(got)
	}
	if item.PausedUntil == nil || item.PauseReason != "the login expired" {
		t.Fatalf("%+v", item)
	}
	if got := mustJSON(t, []any{item.MissingLabels, item.Numbers}); got != `[["go"],[{"name":"dispatch_claimable","labels":{},"value":2}]]` {
		t.Fatal(got)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	must(t, err)
	return string(data)
}

func TestBoardNamesDamagedFiles(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	must(t, os.WriteFile(dir.Queue(), []byte("{"), 0o600))
	must(t, os.RemoveAll(dir.Retries()))
	must(t, os.MkdirAll(dir.Retries(), 0o755))
	has(t, shown(t, w).Instances[0].Problem, "the retries: ", "; the file of the merge queue is damaged")

	closed := newWorld(t)
	must(t, os.WriteFile(closed.home.Root, nil, 0o600))
	if board := shown(t, closed); board.Problem == "" || board.Instances == nil {
		t.Fatalf("%+v", board)
	}
}

// files is the content of every file under root.
func files(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	must(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	}))
	return out
}

// An open page reads every two seconds. It must cost nothing outside of this
// machine, and leave no trace on it.
func TestBoardOnlyReads(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	must(t, os.WriteFile(dir.Queue(), []byte("{"), 0o600))
	must(t, os.WriteFile(filepath.Join(dir.Root(), "secrets.env"), []byte("TOKEN=very-secret\n"), 0o600))
	before, calls := files(t, w.home.Root), len(w.log)
	board := shown(t, w)
	if !reflect.DeepEqual(before, files(t, w.home.Root)) {
		t.Fatal("reading changed a file")
	}
	if len(w.log) != calls {
		t.Fatalf("reading started a program: %v", w.log[calls:])
	}
	if strings.Contains(mustJSON(t, board), "very-secret") {
		t.Fatal("a secret is on the page")
	}
}

func TestTail(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "dispatcher.log")
	if got := tail(path); got == nil || len(got) != 0 {
		t.Fatal(got)
	}
	must(t, os.WriteFile(path, []byte("one\n\n"+strings.Repeat("я", boardLogWidth+1)+"\n"), 0o600))
	if got := tail(path); len(got) != 2 || got[0] != "one" || got[1] != strings.Repeat("я", boardLogWidth)+"…" {
		t.Fatal(got)
	}
	must(t, os.WriteFile(path, []byte(strings.Repeat(strings.Repeat("x", 99)+"\n", 1000)+"last\n"), 0o600))
	if got := tail(path); len(got) != boardLogLines || got[len(got)-1] != "last" || len(got[0]) != 99 {
		t.Fatal(got)
	}
}

// The sample of the page holds the program and the page to one contract. The
// page is checked against it by its compiler and its own tests.
func TestSampleOfThePage(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "dashboard", "test", "snapshot.json"))
	must(t, err)
	var board boardState
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	must(t, decoder.Decode(&board))
	var sample, written any
	must(t, json.Unmarshal(data, &sample))
	must(t, json.Unmarshal([]byte(mustJSON(t, board)), &written))
	compare(t, "", sample, written)
}

func compare(t *testing.T, at string, sample, written any) {
	t.Helper()
	switch value := written.(type) {
	case map[string]any:
		other, _ := sample.(map[string]any)
		for name := range value {
			if _, known := other[name]; !known {
				t.Errorf("the sample has no %s.%s", at, name)
			}
			compare(t, at+"."+name, other[name], value[name])
		}
	case []any:
		other, _ := sample.([]any)
		for i := range min(len(value), len(other)) {
			compare(t, at+"["+strconv.Itoa(i)+"]", other[i], value[i])
		}
	default:
		if !reflect.DeepEqual(sample, written) {
			t.Errorf("%s: the sample has %v, the program writes %v", at, sample, written)
		}
	}
}
