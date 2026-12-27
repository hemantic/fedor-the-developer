package recovery

import (
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

var now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func TestStopsKeepOtherWaits(t *testing.T) {
	t.Parallel()
	person := func(issue int, label string) registry.Slot {
		return registry.Slot{Issue: issue, Wait: retry.WaitPerson, WantLabel: label, Reason: "why"}
	}
	chat, closed, landing, failing := person(4, "blocked"), person(5, "blocked"), person(6, "blocked"), person(1, "blocked")
	chat.Holder, closed.Closed, landing.Wait, failing.Problem = "chat", true, retry.WaitLanding, retry.KindAgentRun
	slots := registry.File{Slots: map[string]registry.Slot{
		"1": failing, "2": person(2, "needs-input"), "3": person(3, "2. plan"), "4": chat, "5": closed, "6": landing,
	}}
	task := retry.NewTask()
	task.LastFailure[retry.KindAgentRun] = "print"
	got := Stops(slots, retry.File{Tasks: map[string]retry.Task{"1": task}}, "blocked", "needs-input", []string{"1/0/agent-run/print"})
	if len(got) != 2 || got[0].Key != "1/0/agent-run/print" || !got[0].Blocked || !got[0].Tried ||
		got[1].Key != "2/0/needs-input/why" || got[1].Blocked || got[1].Tried {
		t.Fatalf("%+v", got)
	}
}

func TestDue(t *testing.T) {
	t.Parallel()
	blocked := Stop{Key: "1", Blocked: true}
	asks := []Stop{{Key: "2"}, {Key: "3"}, {Key: "4"}}
	state := File{Looks: map[string]Look{"old": {}}}
	if got := state.Due(append([]Stop{blocked}, asks...), now); len(got) != 1 || got[0].Key != "1" || len(state.Looks) != 4 {
		t.Fatalf("%+v %+v", got, state)
	}
	state.Saw([]Stop{blocked}, StatusRepository, now)
	if got := state.Due(append([]Stop{blocked}, asks[:2]...), now.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("two questions are not a pile: %+v", got)
	}
	state = File{}
	state.Due(asks, now)
	if got := state.Due(asks, now.Add(Unanswered)); len(got) != Pile {
		t.Fatalf("%+v", got)
	}
	state.Saw(asks[:1], StatusQuestion, now)
	state.Saw(asks[1:2], StatusWait, now)
	state.Saw(asks[2:], StatusPerson, now)
	late := now.Add(Again)
	if state.Looks["2"].again(asks[0], late) || state.Looks["3"].again(asks[1], late) || !state.Looks["4"].again(asks[2], late) ||
		state.Looks["4"].again(Stop{Tried: true}, late) || state.Looks["4"].again(asks[2], now) {
		t.Fatalf("%+v", state.Looks)
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	stops := []Stop{{Issue: 1}, {Issue: 2, Tried: true}}
	for _, text := range []string{
		`{"status":"gone","tasks":[1],"summary":"x","evidence":"run 5 is green"}`,
		`{"status":"change","tasks":[1],"summary":"x","evidence":"log","runTimeoutMin":240}`,
		`{"status":"repository","tasks":[1,2],"summary":"x","fix":"Pin it"}`,
		`{"status":"dispatcher","tasks":[2],"summary":"x"}`,
		`{"status":"wait","tasks":[1],"summary":"x"}`,
		`{"status":"question","tasks":[1],"summary":"x"}`,
		`{"status":"person","tasks":[2,9],"summary":"x"}`,
	} {
		if _, about, err := Parse([]byte(text), stops); err != nil || len(about) == 0 {
			t.Fatalf("%s: %v", text, err)
		}
	}
	for text, want := range map[string]string{
		`{`: "EOF", `{"label":"go"}`: "unknown field",
		`{"status":"gone","tasks":[1],"evidence":"x"}`:                 "no summary",
		`{"status":"gone","tasks":[9],"summary":"x","evidence":"x"}`:   "no stopped task",
		`{"status":"gone","tasks":[1],"summary":"x"}`:                  "no evidence",
		`{"status":"gone","tasks":[1,2],"summary":"x","evidence":"x"}`: "came back",
		`{"status":"wait","tasks":[1],"summary":"x","model":"m"}`:      "only the status change",
		`{"status":"change","tasks":[1],"summary":"x","evidence":"x"}`: "changes nothing",
		`{"status":"maybe","tasks":[1],"summary":"x"}`:                 "unknown status",
	} {
		if _, _, err := Parse([]byte(text), stops); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", text, err)
		}
	}
}

func TestPrompts(t *testing.T) {
	t.Parallel()
	in := Context{Stops: []Stop{{Issue: 1, Blocked: true, Reason: "a\nb"}, {Issue: 2, Tried: true, Reason: "c"}}, Proposal: "/x/recovery.json"}
	text := Prompt("---\nname: x\n---\n\n# Skill\n", in)
	for _, want := range []string{Marker, "# Skill", "- #1, blocked: a\n  b\n", "- #2, needs-input: c It was already continued once", "earlier:\nnone", "/x/recovery.json"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in %s", want, text)
		}
	}
	if strings.Contains(text, "name: x") {
		t.Fatal("the front matter reached the session")
	}
	in.Issues = map[string]string{"30": "Pin the tool"}
	if text := Prompt("# Skill", in); !strings.Contains(text, "- #30: Pin the tool") {
		t.Fatal(text)
	}
	if text := FixPrompt(Fix{Issue: 30, Text: "Pin the tool"}); !strings.Contains(text, "issue #30") || !strings.Contains(text, "Pin the tool") {
		t.Fatal(text)
	}
}
