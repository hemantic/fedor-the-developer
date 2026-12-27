package heal

import (
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

func TestFindSkipsHealthyWaits(t *testing.T) {
	t.Parallel()
	slot := func(issue int, kind retry.Kind, wait retry.Wait) registry.Slot {
		return registry.Slot{Issue: issue, Problem: kind, Wait: wait, Reason: "why"}
	}
	task := func(kind retry.Kind, tries int) retry.Task {
		out := retry.NewTask()
		out.Counts[kind], out.LastFailure[kind] = tries, "print"
		return out
	}
	slots := registry.File{Slots: map[string]registry.Slot{
		"1": slot(1, retry.KindAgentRun, retry.WaitRetry),
		"2": slot(2, retry.KindProvision, retry.WaitPerson),
		"3": slot(3, retry.KindCheckFailed, retry.WaitRetry),
		"4": slot(4, retry.KindAgentRun, retry.WaitRunning),
		"5": slot(5, retry.KindPlanning, retry.WaitRetry),
		"6": slot(6, "", retry.WaitPerson),
	}}
	retries := retry.File{Tasks: map[string]retry.Task{
		"1": task(retry.KindAgentRun, 2), "2": task(retry.KindProvision, 10), "3": task(retry.KindCheckFailed, 5),
		"4": task(retry.KindAgentRun, 5), "5": task(retry.KindPlanning, 1),
	}}
	found := Find(slots, retries, 2)
	if len(found) != 2 || found[0].Key != "1/0/agent-run/print" || found[1].Issue != 2 || found[1].Tries != 10 || found[1].Text != "why" {
		t.Fatalf("%+v", found)
	}
	if len(Find(slots, retries, 0)) != 3 {
		t.Fatal("zero strikes means one")
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	good, err := Parse([]byte(`{"status":"change","summary":"Slow tests","runTimeoutMin":240,"formatTimeoutMs":5000,"retries":{"agent-run":{"count":3}},"model":"m","note":" Use the cache. "}`))
	if err != nil || strings.Join(good.Changed(), " ") != "formatTimeoutMs retries runTimeoutMin model notes" || good.Note != "Use the cache." {
		t.Fatalf("%+v %v", good, err)
	}
	if got := good.Service()["retries"].(map[string]any)["agent-run"].(map[string]any); len(got) != 1 || got["count"] != 3.0 {
		t.Fatal(got)
	}
	for _, status := range []string{StatusRepository, StatusDispatcher, StatusNothing} {
		if _, err := Parse([]byte(`{"status":"` + status + `","summary":"x"}`)); err != nil {
			t.Fatal(err)
		}
	}
	for text, want := range map[string]string{
		`{`: "EOF", `{"status":"nothing","summary":"x"} {}`: "trailing", `{"status":"nothing"}`: "no summary",
		`{"status":"maybe","summary":"x"}`: "unknown status", `{"status":"change","summary":"x"}`: "changes nothing",
		`{"status":"change","summary":"x","maxSlots":50}`:                                   "unknown field",
		`{"status":"change","summary":"x","permissions":"full"}`:                            "unknown field",
		`{"status":"change","summary":"x","runTimeoutMin":4000}`:                            "one day",
		`{"status":"change","summary":"x","formatTimeoutMs":1}`:                             "one hour",
		`{"status":"change","summary":"x","note":"` + strings.Repeat("a", maxNote+1) + `"}`: "longer than",
	} {
		if _, err := Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", text, err)
		}
	}
}

func TestPromptNamesUndoneChanges(t *testing.T) {
	t.Parallel()
	if text := Prompt(Context{Proposal: "/x/heal.json"}); !strings.Contains(text, "took back:\nnone") || !strings.Contains(text, "/x/heal.json") {
		t.Fatal(text)
	}
	if text := Prompt(Context{Undone: []string{"model: slow"}}); !strings.Contains(text, "- model: slow") {
		t.Fatal(text)
	}
}
