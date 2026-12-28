package cli

import (
	"io"
	"os"
	"time"
)

// paint colors text for a terminal. False leaves the text as it is.
type paint bool

func (p paint) code(code, text string) string {
	if !p || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (p paint) bold(text string) string   { return p.code("1", text) }
func (p paint) dim(text string) string    { return p.code("2", text) }
func (p paint) red(text string) string    { return p.code("31", text) }
func (p paint) green(text string) string  { return p.code("32", text) }
func (p paint) yellow(text string) string { return p.code("33", text) }
func (p paint) cyan(text string) string   { return p.code("36", text) }

// painted reports whether w is a terminal and can show colors.
func painted(w io.Writer) paint {
	file, ok := w.(*os.File)
	return paint(ok && isTerminal(file))
}

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const frameTime = 100 * time.Millisecond

// progress shows the step that runs now. A nil progress shows nothing. Without
// a terminal, each step is one plain line.
type progress struct {
	w     io.Writer
	paint paint
	text  string
	quit  chan struct{}
	idle  chan struct{}
}

// start ends the step before and begins the next one.
func (p *progress) start(text string) {
	if p == nil {
		return
	}
	p.end(true)
	if !p.paint {
		writef(p.w, "%s\n", text)
		return
	}
	p.text, p.quit, p.idle = text, make(chan struct{}), make(chan struct{})
	writef(p.w, "%s %s ", p.paint.cyan(frames[0]), text)
	go p.spin()
}

// spin redraws only the first character and puts the cursor back, so that a
// question of git or ssh on the same terminal stays readable.
func (p *progress) spin() {
	defer close(p.idle)
	ticker := time.NewTicker(frameTime)
	defer ticker.Stop()
	for i := 1; ; i++ {
		select {
		case <-p.quit:
			return
		case <-ticker.C:
			writef(p.w, "\x1b7\r%s\x1b8", p.paint.cyan(frames[i%len(frames)]))
		}
	}
}

// end marks the running step as done or failed. Nothing else may write to the
// terminal before it.
func (p *progress) end(ok bool) {
	if p == nil || p.text == "" {
		return
	}
	close(p.quit)
	<-p.idle
	mark := p.paint.green("✔")
	if !ok {
		mark = p.paint.red("✖")
	}
	writef(p.w, "\r%s %s\x1b[K\n", mark, p.text)
	p.text = ""
}

// option is one allowed answer and what it means.
type option struct{ value, about string }

func options(values []string) []option {
	var out []option
	for _, value := range values {
		out = append(out, option{value: value})
	}
	return out
}

func warn(w io.Writer, p paint, warnings []string) {
	for _, warning := range warnings {
		writef(w, "%s %s\n", p.yellow("warning:"), warning)
	}
}

// onlyIf puts prefix before a text that is not empty.
func onlyIf(prefix, text string) string {
	if text == "" {
		return ""
	}
	return prefix + text
}
