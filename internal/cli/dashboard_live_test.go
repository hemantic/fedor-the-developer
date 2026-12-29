package cli

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

func TestKeys(t *testing.T) {
	t.Parallel()
	var got []key
	for input := "\x1b[Bk\x1b[1;5C\x1b[5~x\x1b\r\x1b["; input != ""; {
		var one key
		one, input = keyOf(input)
		got = append(got, one)
	}
	if want := []key{keyDown, keyUp, keyNone, keyPageUp, keyNone, keyNone, keyOpen, keyNone}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

// seen is the picture as text. It fails when a line does not fit.
func seen(t *testing.T, page *live, width, height int) string {
	t.Helper()
	picture := page.picture(false, sampleNow, width, height)
	if len(picture) != height {
		t.Fatalf("%d lines in a height of %d", len(picture), height)
	}
	for _, one := range picture {
		if cells(one) > width {
			t.Fatalf("%q is wider than %d", one, width)
		}
	}
	return strings.Join(picture, "\n")
}

func TestLivePage(t *testing.T) {
	t.Parallel()
	page := &live{board: sampleOf[boardState](t, "snapshot.json")}
	text := seen(t, page, 100, 24)
	has(t, text, "[example-app-7f3a2c] 1 needs you", "you   example-site-b41d09", "lines 1–20 of", "q quit")
	if strings.Contains(text, "›") {
		t.Fatal("a task is marked before a key")
	}

	// The task that waits for a person is the first one.
	page.take("\x1b[A\r")
	has(t, seen(t, page, 100, 24), "› #14", "Approve the pull request")
	page.take("j\r")
	has(t, seen(t, page, 100, 24), "› #12", "Process id  4242", "side fix-ci claude-code", "Commit      0123456")
	page.take("\r")
	if strings.Contains(seen(t, page, 100, 24), "Process id") {
		t.Fatal("the details are still open")
	}

	page.take("j\r")
	has(t, seen(t, page, 100, 24), "CI since    5m ago")
	page.take("j\r")
	has(t, seen(t, page, 100, 24), "Next try    in 15m")

	// The marked task stays in view on a small terminal, and the end is the end.
	page.take("jjjjjjjj")
	has(t, seen(t, page, 40, 10), "› #20")
	page.take(strings.Repeat(" ", 40))
	last := seen(t, page, 40, 10)
	has(t, last, "! The last look")
	page.take(" ")
	if seen(t, page, 40, 10) != last {
		t.Fatal("the page goes on after its end")
	}
	page.take(strings.Repeat("b", 40))
	has(t, seen(t, page, 100, 10), "lines 1–6 of")

	page.take("\t")
	text = seen(t, page, 100, 40)
	has(t, text, "[example-site-b41d09]", "No tasks.", "stopped")
	// On a narrow terminal the chosen instance comes first.
	has(t, strings.Split(seen(t, page, 30, 40), "\n")[1], "[example-site-b41d09]")
	page.take("jh")
	if page.marked != 0 || page.board.Instances[page.index()].Name != "example-app-7f3a2c" {
		t.Fatalf("%+v", page)
	}
	for _, height := range []int{1, 2, 3, 5} {
		seen(t, page, 12, height)
	}
	if !page.take("jq") {
		t.Fatal("q does not end the page")
	}
}

func TestLivePageWithoutInstances(t *testing.T) {
	t.Parallel()
	page := &live{}
	page.take("jkhl\r")
	has(t, seen(t, page, 100, 30), "fedor init")
	page.board.Problem = "no access"
	has(t, seen(t, page, 100, 30), "! no access")
}

// watch collects what a person would see.
type watch struct {
	t      *testing.T
	person *os.File
	lock   sync.Mutex
	text   strings.Builder
}

func (w *watch) run() {
	part := make([]byte, 4096)
	for {
		size, err := w.person.Read(part)
		w.lock.Lock()
		w.text.Write(part[:size])
		w.lock.Unlock()
		if err != nil {
			return
		}
	}
}

func (w *watch) all() string {
	w.lock.Lock()
	defer w.lock.Unlock()
	return w.text.String()
}

// next waits for a text after the point that the earlier call reached.
func (w *watch) next(from int, part string) int {
	w.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if text := w.all(); strings.Contains(text[from:], part) {
			return from + strings.Index(text[from:], part) + len(part)
		}
	}
	w.t.Fatalf("no %q in %q", part, w.all()[from:])
	return 0
}

func TestLiveOnATerminal(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	save := func(title string) {
		must(t, registry.SaveSlots(dir.Slots(), registry.File{Slots: map[string]registry.Slot{
			"12": {Issue: 12, Phase: "review", Wait: retry.WaitPerson, Reason: title, Branch: "fedor/12"},
		}}))
	}
	save("first")
	person, program := openTerminal(t)
	defer func() { _ = program.Close() }()
	before, err := term.GetState(int(program.Fd()))
	must(t, err)
	w.opt.Stdin, w.opt.Terminal = program, true
	eyes := &watch{t: t, person: person}
	go eyes.run()
	done := make(chan int, 1)
	run := func(args ...string) {
		go func() { done <- RunWith(append([]string{"dashboard", "--text"}, args...), program, program, w.opt) }()
	}
	ended := func() {
		t.Helper()
		if code := <-done; code != ExitOK {
			t.Fatal(code, eyes.all())
		}
	}

	run("--instance", dir.Name)
	at := eyes.next(0, enterScreen)
	at = eyes.next(at, "first")
	_, err = person.WriteString("j\r")
	must(t, err)
	at = eyes.next(at, "Branch")
	save("second")
	at = eyes.next(at, "second")
	must(t, unix.IoctlSetWinsize(int(person.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 9, Col: 60}))
	must(t, syscall.Kill(os.Getpid(), syscall.SIGWINCH))
	at = eyes.next(at, "–5 of")
	// Ctrl+C is a key here, because the terminal is in raw mode.
	_, err = person.WriteString("\x03")
	must(t, err)
	ended()
	at = eyes.next(at, leaveScreen)
	after, err := term.GetState(int(program.Fd()))
	must(t, err)
	if *before != *after {
		t.Fatal("the terminal is not as it was")
	}

	run()
	eyes.next(at, "lines 1–5")
	must(t, person.Close())
	ended()
}

func TestLiveEndsWithItsContext(t *testing.T) {
	t.Parallel()
	person, program := openTerminal(t)
	defer func() { _, _ = person.Close(), program.Close() }()
	go (&watch{t: t, person: person}).run()
	w, _ := connected(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c := &call{opt: w.opt, paths: w.home}
	must(t, c.runLive(ctx, program, program))
	listen(ctx, strings.NewReader("j"), make(chan string))
}

func TestTextDashboardOnce(t *testing.T) {
	t.Parallel()
	w, dir := connected(t)
	has(t, w.fedor(ExitOK, "dashboard", "--text"), dir.Name, "No tasks.", "This machine")
	has(t, w.fedor(ExitOK, "dashboard", "--text", "--instance", dir.Name, "--json"), `"mergeQueue"`, `"machine"`)
	has(t, w.fedor(ExitFail, "dashboard", "--text", "--instance", "other"), "other")
	has(t, w.fedor(ExitUsage, "dashboard", "--text", "--port", "0"), "do not go together")
	has(t, w.fedor(ExitUsage, "dashboard", "--instance", dir.Name), "only with --text")

	// A person at the terminal, but the input is something else.
	person, program := openTerminal(t)
	defer func() { _, _ = person.Close(), program.Close() }()
	go (&watch{t: t, person: person}).run()
	null, err := os.Open(os.DevNull)
	must(t, err)
	defer func() { _ = null.Close() }()
	w.opt.Stdin, w.opt.Terminal = null, true
	if code := RunWith([]string{"dashboard", "--text"}, program, program, w.opt); code != ExitFail {
		t.Fatal(code)
	}
}
