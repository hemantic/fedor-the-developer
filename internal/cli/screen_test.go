package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestProgress(t *testing.T) {
	t.Parallel()
	var none *progress
	none.start("x")
	none.end(true)

	var plain bytes.Buffer
	p := &progress{w: &plain}
	p.start("one")
	p.start("two")
	p.end(false)
	if plain.String() != "one\ntwo\n" {
		t.Fatalf("%q", plain.String())
	}

	var live bytes.Buffer
	p = &progress{w: &live, paint: true}
	p.start("one")
	time.Sleep(3 * frameTime)
	p.start("two")
	p.end(false)
	p.end(true)
	text := live.String()
	has(t, text, "one", frames[1], "\x1b[32m✔\x1b[0m one", "\x1b[31m✖\x1b[0m two")
	if strings.Count(text, "\n") != 2 {
		t.Fatalf("%q", text)
	}
}

func TestPaint(t *testing.T) {
	t.Parallel()
	if painted(&bytes.Buffer{}) {
		t.Fatal("not a terminal")
	}
	if got := paint(true).yellow("x"); got != "\x1b[33mx\x1b[0m" || paint(true).dim("") != "" || paint(false).bold("x") != "x" {
		t.Fatalf("%q", got)
	}
}
