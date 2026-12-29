package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/dashboard"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/loop"
	"github.com/hemantic/fedor-the-developer/internal/metrics"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

const (
	dashboardPort  = 4317
	dashboardEvery = 2 * time.Second
	boardLogBytes  = 32 << 10
	boardLogLines  = 60
	boardLogWidth  = 400
)

func runDashboard(c *call) outcome {
	if c.has(flagText) {
		return c.textDashboard()
	}
	if c.has(flagInstance) {
		return usage(flagInstance, "--instance goes only with --text")
	}
	port := dashboardPort
	if text, given := c.values[flagPort]; given {
		number, err := strconv.Atoi(text)
		if err != nil || number < 0 || number > 65535 {
			return usage(flagPort, "--port needs a number from 0 to 65535")
		}
		port = number
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	server := &dashboard.Server{Every: dashboardEvery, Snapshot: func() any { return c.board() }}
	url := ""
	run := server.Run
	if c.opt.Board != nil {
		run = c.opt.Board(server)
	}
	err := run(ctx, port, func(at string) {
		url = at
		writef(c.stderr, "The dashboard is at %s and only reads. Ctrl+C ends it.\n", url)
	})
	if err != nil {
		out := failed(err)
		if ferr.IsKind(err, ferr.KindConflict) {
			out.Next = "fedor dashboard --port 0"
		}
		return out
	}
	return outcome{Result: map[string]any{"url": url}, Text: "The dashboard ended.\n"}
}

// textDashboard draws on a terminal that a person can use. Everywhere else it
// prints the same content once.
func (c *call) textDashboard() outcome {
	if c.has(flagPort) {
		return usage(flagPort, "--port and --text do not go together")
	}
	name := c.values[flagInstance]
	if name != "" {
		if _, _, err := instance.Select(c.paths, name, c.opt.Cwd); err != nil {
			return failed(err)
		}
	}
	in, fromFile := c.opt.Stdin.(*os.File)
	out, toFile := c.stdout.(*os.File)
	if c.asks() && bool(c.shade) && fromFile && toFile {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer cancel()
		if err := c.runLive(ctx, in, out); err != nil {
			return failed(err)
		}
		return outcome{}
	}
	board := c.board()
	if name != "" {
		board.Instances = slices.DeleteFunc(board.Instances, func(item boardItem) bool { return item.Name != name })
	}
	return outcome{Result: board, Text: boardText(board, time.Now(), c.shade)}
}

// boardState is what the dashboard shows. It comes from files of this machine
// only, so an open page costs no request to GitHub.
type boardState struct {
	Program   string       `json:"program"`
	Machine   machineState `json:"machine"`
	Instances []boardItem  `json:"instances"`
	Problem   string       `json:"problem,omitempty"`
}

// boardItem is one instance: the local part of fedor status, and the details
// that a page has room for.
type boardItem struct {
	localState
	// Tasks take the place of the shorter ones of fedor status.
	Tasks   []boardTask `json:"tasks"`
	Verdict string      `json:"verdict"`
	// PausedUntil is when sessions of the harness start again.
	PausedUntil   *time.Time       `json:"harnessPausedUntil"`
	PauseReason   string           `json:"harnessPauseReason,omitempty"`
	MissingLabels []string         `json:"missingLabels"`
	Queue         boardQueue       `json:"mergeQueue"`
	Numbers       []metrics.Sample `json:"numbers"`
	Log           []string         `json:"log"`
}

type boardTask struct {
	taskState
	Title       string             `json:"title"`
	Owner       string             `json:"owner"`
	NeedsPerson bool               `json:"needsPerson"`
	Attempt     int                `json:"attempt"`
	Worktree    string             `json:"worktree"`
	Head        string             `json:"head,omitempty"`
	Problem     string             `json:"problem,omitempty"`
	Tries       map[retry.Kind]int `json:"tries"`
	NextTry     *time.Time         `json:"nextTry"`
	CISince     *time.Time         `json:"ciSince"`
	Land        bool               `json:"landRequested"`
	Sessions    []boardSession     `json:"sessions"`
}

type boardSession struct {
	Role    string    `json:"role"`
	For     string    `json:"for,omitempty"`
	Harness string    `json:"harness"`
	Model   string    `json:"model,omitempty"`
	Phase   string    `json:"phase"`
	Started time.Time `json:"started"`
	Cut     bool      `json:"cut"`
}

type boardQueue struct {
	State     string     `json:"state"`
	Issues    []int      `json:"issues"`
	Candidate string     `json:"candidate,omitempty"`
	Since     *time.Time `json:"since"`
	Tries     int        `json:"tries"`
	// Waiting are the tasks that ask for the merge and are in no batch.
	Waiting []int `json:"waiting"`
	// Suspects are the parts of a failed batch that are tested one by one.
	Suspects [][]int `json:"suspects"`
}

func (c *call) board() boardState {
	board := boardState{Program: Version, Machine: c.fleetState(), Instances: []boardItem{}}
	list, err := instance.List(c.paths)
	if err != nil {
		board.Problem = err.Error()
	}
	for _, rec := range list {
		board.Instances = append(board.Instances, c.boardItem(target{rec, instance.Dir{Home: c.paths, Name: rec.Name}}))
	}
	return board
}

func (c *call) boardItem(item target) boardItem {
	out := boardItem{localState: c.local(item), Verdict: loop.Verdict(item.dir, nil), Tasks: []boardTask{}, MissingLabels: []string{}}
	note := func(what string, err error) {
		if err != nil {
			out.Problem = strings.TrimPrefix(out.Problem+"; "+what+": "+err.Error(), "; ")
		}
	}
	// The local state has already named a slot file that cannot be read.
	slots, _ := registry.LoadSlots(item.dir.Slots())
	tries, err := retry.Load(item.dir.Retries())
	note("the retries", err)
	for key, slot := range slots.Slots {
		out.Tasks = append(out.Tasks, boardTaskOf(slot, tries.Tasks[key]))
	}
	slices.SortFunc(out.Tasks, func(a, b boardTask) int { return a.Issue - b.Issue })
	halt, err := registry.LoadHalt(item.dir.Halt())
	note("the missing labels", err)
	if halt.Halted {
		out.MissingLabels = append(out.MissingLabels, halt.Missing...)
	}
	pause, err := registry.LoadHarnessPause(item.dir.HarnessPause())
	note("the pause of the harness", err)
	if retry.HarnessBlocked(pause, time.Now()) {
		out.PausedUntil, out.PauseReason = moment(pause.Until), pause.Reason
	}
	queue, damaged, err := landing.Read(item.dir.Queue())
	note("the merge queue", err)
	if damaged {
		out.Problem = strings.TrimPrefix(out.Problem+"; the file of the merge queue is damaged", "; ")
	}
	out.Queue = boardQueueOf(queue, slots)
	numbers, _ := os.ReadFile(item.dir.Metrics())
	out.Numbers = metrics.Parse(string(numbers))
	out.Log = tail(filepath.Join(item.dir.Logs(), "dispatcher.log"))
	return out
}

func boardTaskOf(slot registry.Slot, tries retry.Task) boardTask {
	task := boardTask{
		taskState: taskOf(slot), Title: slot.Stored.Title, Owner: string(slot.Owner), NeedsPerson: slot.Wait == retry.WaitPerson,
		Attempt: slot.Attempt, Worktree: slot.Worktree, Head: slot.HeadSHA, Problem: string(slot.Problem), Tries: make(map[retry.Kind]int),
		Land: slot.Land, Sessions: []boardSession{},
	}
	for kind, count := range tries.Counts {
		if count > 0 {
			task.Tries[kind] = count
		}
	}
	switch slot.Wait {
	case retry.WaitRetry:
		task.NextTry = moment(tries.NextAt[slot.Problem])
	case retry.WaitCI:
		task.CISince = moment(slot.CISince)
	case retry.WaitRunning, retry.WaitPerson, retry.WaitBaseBroken, retry.WaitLanding, retry.WaitChat:
	}
	for _, session := range slot.Sessions {
		task.Sessions = append(task.Sessions, boardSession{
			Role: session.Role, For: session.For, Harness: session.Kind, Model: session.Model, Phase: session.Phase, Started: session.Started, Cut: session.Cut,
		})
	}
	return task
}

func boardQueueOf(queue landing.Queue, slots registry.File) boardQueue {
	out := boardQueue{State: "idle", Issues: []int{}, Waiting: []int{}, Suspects: [][]int{}}
	if batch := queue.Batch; batch != nil {
		out.State, out.Candidate, out.Since, out.Tries = string(batch.State), batch.Candidate, moment(batch.Since), batch.Tries
		out.Issues = append(out.Issues, batch.Issues()...)
	}
	if queue.Trial != nil {
		out.Suspects = append(out.Suspects, queue.Trial.Pending...)
	}
	for _, slot := range slots.Slots {
		if slot.Land && !slot.LandStop && !slices.Contains(out.Issues, slot.Issue) {
			out.Waiting = append(out.Waiting, slot.Issue)
		}
	}
	slices.Sort(out.Waiting)
	return out
}

// moment leaves out a time that was never set.
func moment(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// tail is the end of a log. A missing log is empty.
func tail(path string) []string {
	out := []string{}
	file, err := os.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = file.Close() }()
	info, _ := file.Stat()
	from := max(0, info.Size()-boardLogBytes)
	data := make([]byte, info.Size()-from)
	read, _ := file.ReadAt(data, from)
	text := string(data[:read])
	if from > 0 {
		_, text, _ = strings.Cut(text, "\n")
	}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > boardLogWidth {
			line = fmt.Sprintf("%s…", string(runes[:boardLogWidth]))
		}
		out = append(out, line)
	}
	return out[max(0, len(out)-boardLogLines):]
}
