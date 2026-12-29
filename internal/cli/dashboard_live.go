package cli

import (
	"context"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

// The page has a screen of its own, so what was in the terminal comes back.
const (
	enterScreen = "\x1b[?1049h\x1b[?25l\x1b[?7l"
	leaveScreen = "\x1b[?7h\x1b[?25h\x1b[?1049l"
	keysHelp    = "←→ instance  ↑↓ task  Enter details  Space/b page  q quit"
)

// key is what a person pressed.
type key int

const (
	keyNone key = iota
	keyQuit
	keyUp
	keyDown
	keyLeft
	keyRight
	keyOpen
	keyPageUp
	keyPageDown
)

var keys = []struct {
	bytes string
	key   key
}{
	{"\x1b[A", keyUp},
	{"\x1bOA", keyUp},
	{"k", keyUp},
	{"\x1b[B", keyDown},
	{"\x1bOB", keyDown},
	{"j", keyDown},
	{"\x1b[C", keyRight},
	{"\x1bOC", keyRight},
	{"l", keyRight},
	{"\t", keyRight},
	{"\x1b[D", keyLeft},
	{"\x1bOD", keyLeft},
	{"h", keyLeft},
	{"\x1b[Z", keyLeft},
	{"\x1b[5~", keyPageUp},
	{"b", keyPageUp},
	{"\x1b[6~", keyPageDown},
	{" ", keyPageDown},
	{"\r", keyOpen},
	{"\n", keyOpen},
	{"q", keyQuit},
	{"\x03", keyQuit},
	{"\x04", keyQuit},
}

// keyOf takes the first key off the input. Unknown input is skipped.
func keyOf(input string) (key, string) {
	for _, known := range keys {
		if rest, ok := strings.CutPrefix(input, known.bytes); ok {
			return known.key, rest
		}
	}
	if rest, ok := strings.CutPrefix(input, "\x1b["); ok {
		// The rest of an unknown sequence would otherwise act as letters.
		end := strings.IndexFunc(rest, func(char rune) bool { return char >= '@' && char <= '~' })
		return keyNone, rest[end+1:]
	}
	return keyNone, input[1:]
}

// live is the dashboard on a terminal. It holds what the person chose.
type live struct {
	board    boardState
	read     time.Time
	instance string
	marked   int
	open     int
	top      int
	// jump asks to bring the marked task into view.
	jump bool
	// page and rows are the sizes of the last picture.
	page, rows int
}

func (l *live) index() int {
	return max(0, slices.IndexFunc(l.board.Instances, func(item boardItem) bool { return item.Name == l.instance }))
}

// issues are the tasks in the order of the page.
func (l *live) issues() []int {
	if len(l.board.Instances) == 0 {
		return nil
	}
	people, rest := ordered(l.board.Instances[l.index()].Tasks)
	var out []int
	for _, task := range append(people, rest...) {
		out = append(out, task.Issue)
	}
	return out
}

func (l *live) press(pressed key) {
	switch pressed {
	case keyLeft:
		l.turn(-1)
	case keyRight:
		l.turn(1)
	case keyUp:
		l.move(-1)
	case keyDown:
		l.move(1)
	case keyOpen:
		l.toggle()
	case keyPageUp:
		l.top = max(0, l.top-l.page)
	case keyPageDown:
		l.top = min(l.top+l.page, max(0, l.rows-l.page))
	case keyNone, keyQuit:
	}
}

func (l *live) turn(by int) {
	if size := len(l.board.Instances); size > 0 {
		l.instance = l.board.Instances[(l.index()+by+size)%size].Name
		l.marked, l.open, l.top = 0, 0, 0
	}
}

func (l *live) move(by int) {
	list := l.issues()
	if len(list) == 0 {
		return
	}
	at := slices.Index(list, l.marked)
	if at < 0 && by < 0 {
		at = 0
	}
	l.marked, l.jump = list[min(max(at+by, 0), len(list)-1)], true
}

func (l *live) toggle() {
	if l.open == l.marked {
		l.open = 0
	} else {
		l.open = l.marked
	}
	l.jump = true
}

// picture is the screen as lines, at most height of them.
func (l *live) picture(p paint, now time.Time, width, height int) []string {
	head := &sheet{width: width}
	head.add(part{paint.bold, "Fedor"}, part{nil, "  " + summaryOf(l.board) + "  "}, part{paint.dim, "read at " + l.read.Format(time.TimeOnly)})
	head.add(l.tabs(width)...)
	head.add(part{paint.dim, strings.Repeat("─", width)})

	body := &sheet{now: now, width: width, marked: l.marked, open: l.open, logs: liveLogLines}
	if len(l.board.Instances) > 0 {
		body.instance(l.board.Instances[l.index()])
	} else if l.board.Problem == "" {
		body.nothing()
	}
	body.machine(l.board)

	l.page, l.rows = max(1, height-len(head.lines)-1), len(body.lines)
	if l.jump && body.to > 0 {
		l.top = max(min(l.top, body.from), body.to-l.page)
		l.top = min(l.top, body.from)
	}
	l.jump = false
	l.top = min(l.top, max(0, l.rows-l.page))
	shown := body.render(p)[l.top:min(l.top+l.page, l.rows)]

	foot := keysHelp
	if l.rows > l.page {
		foot = amountShown(l.top, len(shown), l.rows) + "  " + foot
	}
	out := append(head.render(p), shown...)
	for len(out) < height-1 {
		out = append(out, "")
	}
	out = append(out, line{{paint.dim, foot}}.render(p, width))
	return out[:min(len(out), height)]
}

func amountShown(top, shown, rows int) string {
	return "lines " + hash(top + 1)[1:] + "–" + hash(top + shown)[1:] + " of " + hash(rows)[1:]
}

// tabs are the instances. The chosen one stands in brackets and comes first
// when not all of them fit.
func (l *live) tabs(width int) line {
	var out line
	size := 0
	for i, item := range l.board.Instances {
		name, look := " "+item.Name+" ", style(nil)
		if i == l.index() {
			name, look = "["+item.Name+"]", paint.bold
		}
		if people := waiting(item); people > 0 {
			name += " " + amount(people, "needs you", "need you")
		}
		out = append(out, part{look, name + "  "})
		size += cells(name) + 2
	}
	if first := l.index(); size > width && first > 0 {
		out = append(slices.Clone(out[first:]), out[:first]...)
	}
	return out
}

// runLive draws until the person quits, the input ends, or ctx ends.
func (c *call) runLive(ctx context.Context, in, out *os.File) error {
	before, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return err
	}
	writef(out, "%s", enterScreen)
	defer func() {
		writef(out, "%s", leaveScreen)
		_ = term.Restore(int(in.Fd()), before)
	}()
	pressed := make(chan string)
	go listen(ctx, in, pressed)
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	tick := time.NewTicker(dashboardEvery)
	defer tick.Stop()

	page := &live{board: c.board(), read: time.Now(), instance: c.values[flagInstance]}
	last := ""
	for {
		width, height, err := term.GetSize(int(out.Fd()))
		if err != nil || width < 1 || height < 1 {
			width, height = 80, 24
		}
		picture := strings.Join(page.picture(c.shade, time.Now(), width, height), "\x1b[K\r\n")
		if picture != last {
			writef(out, "\x1b[H%s\x1b[K\x1b[J", picture)
			last = picture
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			page.board, page.read = c.board(), time.Now()
		case <-resized:
			last = ""
		case input, open := <-pressed:
			if !open || page.take(input) {
				return nil
			}
		}
	}
}

// take handles all keys of one read. True ends the page.
func (l *live) take(input string) bool {
	for input != "" {
		var pressed key
		if pressed, input = keyOf(input); pressed == keyQuit {
			return true
		}
		l.press(pressed)
	}
	return false
}

// listen passes the input on until it ends.
func listen(ctx context.Context, in io.Reader, pressed chan<- string) {
	defer close(pressed)
	buffer := make([]byte, 256)
	for {
		size, err := in.Read(buffer)
		if err != nil {
			return
		}
		select {
		case pressed <- string(buffer[:size]):
		case <-ctx.Done():
			return
		}
	}
}
