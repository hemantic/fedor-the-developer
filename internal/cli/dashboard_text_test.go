package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/metrics"
)

var sampleNow = time.Date(2026, 12, 28, 10, 5, 0, 0, time.UTC)

// sampleOf reads a file that the tests of the page use too.
func sampleOf[T any](t *testing.T, name string) T {
	t.Helper()
	var out T
	data, err := os.ReadFile(filepath.Join("..", "..", "dashboard", "test", name))
	must(t, err)
	must(t, json.Unmarshal(data, &out))
	return out
}

// The page has the same test, so neither side can leave something out alone.
func TestTheTerminalSaysWhatThePageSays(t *testing.T) {
	t.Parallel()
	text := strings.Join(strings.Fields(boardText(sampleOf[boardState](t, "snapshot.json"), sampleNow, false)), " ")
	has(t, text, sampleOf[[]string](t, "shown.json")...)
	has(t, text, "Tasks", "No tasks.", "stopped", "last heartbeat never", "None at the last heartbeat.", "The log is empty.", "Nothing is being merged.")
	if strings.Contains(text, "\x1b") {
		t.Fatal("colors without a terminal")
	}
}

func TestTextWithoutInstances(t *testing.T) {
	t.Parallel()
	board := boardState{Program: "dev"}
	has(t, boardText(board, sampleNow, false), "0 instances", "fedor init", "Version dev")
	board.Problem = "no access"
	if text := boardText(board, sampleNow, false); strings.Contains(text, "fedor init") || !strings.Contains(text, "! no access") {
		t.Fatal(text)
	}
}

func TestSmallWords(t *testing.T) {
	t.Parallel()
	for value, want := range map[float64]string{0: "0", 7: "7", 999.9: "999.9", 999.96: "1K", 1250000: "1.3M", 2e9: "2B"} {
		if got := compact(value); got != want {
			t.Errorf("%v is %s", value, got)
		}
	}
	for seconds, want := range map[float64]string{5: "5s", 90: "2m", 7200: "2h", 3 * 86400: "3d"} {
		if got := lasting(seconds); got != want {
			t.Errorf("%v is %s", seconds, got)
		}
	}
	item := boardItem{Verdict: "new-word"}
	item.Running = true
	if got := healthOf(item).text; got != "new-word" {
		t.Fatal(got)
	}
	s := &sheet{}
	item.Setup = "unfinished"
	s.banners(item)
	s.numbers([]metrics.Sample{{Name: "dispatch_tokens_total", Value: 3}, {Name: "dispatch_strange", Value: 1}})
	if got := strings.Join(s.render(false), "|"); got != "- Setup unfinished||Numbers|Tokens, unknown 3" {
		t.Fatal(got)
	}
}

func TestLines(t *testing.T) {
	t.Parallel()
	// A title may hold what a terminal would obey: colors, a new window title,
	// a hidden direction change.
	if got := clean("a\x1b[2J\x1b]0;x\x07b\u202ec\u009b1m\n"); strings.ContainsAny(got, "\x1b\x07\u202e\u009b\n") {
		t.Fatalf("%q", got)
	}
	for _, item := range []struct {
		text  string
		width int
		want  string
	}{{"abc", 3, "abc"}, {"abcd", 3, "ab…"}, {"日本語", 5, "日本…"}, {"日本語", 4, "日…"}, {"e\u0301e\u0301", 2, "e\u0301e\u0301"}, {"ab", 0, ""}} {
		if got := cut(item.text, item.width); got != item.want {
			t.Errorf("%v: %q", item, got)
		}
	}
	if got := pad("日", 4) + "|"; got != "日  |" {
		t.Fatal(got)
	}
	one := line{{paint.red, "abc"}, {nil, "def"}}
	if got := one.render(true, 5); got != "\x1b[31mabc\x1b[0md…" {
		t.Fatalf("%q", got)
	}
	if got := one.render(false, 0); got != "abcdef" {
		t.Fatal(got)
	}
	if got := wrap("one two  three", 7); !reflect.DeepEqual(got, []string{"one two", "three"}) {
		t.Fatalf("%q", got)
	}
	s := &sheet{width: 14}
	s.long(nil, "- ", "one two three four")
	if got := s.render(false); !reflect.DeepEqual(got, []string{"- one two", "  three four"}) {
		t.Fatalf("%q", got)
	}
}
