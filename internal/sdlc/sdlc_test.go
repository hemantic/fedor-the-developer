package sdlc

import (
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

func TestEvaluateHalt(t *testing.T) {
	t.Parallel()

	configured := []string{"go", "blocked"}
	unknown := EvaluateHalt(configured, nil, LabelsUnknown)
	if unknown.Halted || unknown.Read != LabelsUnknown {
		t.Fatalf("unknown %#v", unknown)
	}
	ok := EvaluateHalt(configured, []string{"go", "blocked", "other"}, LabelsKnown)
	if ok.Halted {
		t.Fatalf("present %#v", ok)
	}
	missing := EvaluateHalt(configured, []string{"go"}, LabelsKnown)
	if !missing.Halted || len(missing.Missing) != 1 || missing.Missing[0] != "blocked" {
		t.Fatalf("missing %#v", missing)
	}
	empty := EvaluateHalt([]string{""}, nil, LabelsKnown)
	if empty.Halted {
		t.Fatal("empty name")
	}
}

func TestConfiguredLabelsAndCI(t *testing.T) {
	t.Parallel()

	labels := config.Labels{Go: "go", PlanRequired: "plan-required", Approved: "approved", Land: "land", Claimed: "1. claimed", Plan: "2. plan", Review: "3. review", NeedsInput: "needs-input", Blocked: "blocked"}
	got := ConfiguredLabels(labels)
	if len(got) != 9 || got[0] != "go" || got[8] != "blocked" {
		t.Fatalf("labels %v", got)
	}
	if CIEnabled(config.CI{}) {
		t.Fatal("ci default")
	}
	if !CIEnabled(config.CI{Enabled: true}) {
		t.Fatal("ci on")
	}
}

func TestMinimalAuthorization(t *testing.T) {
	t.Parallel()

	if RecordMinimal(AuthAbsent, false) != AuthAbsent {
		t.Fatal("absent files must not record")
	}
	if RecordMinimal(AuthAbsent, true) != AuthRecorded {
		t.Fatal("explicit choice")
	}
	if RecordMinimal(AuthRecorded, true) != AuthRecorded {
		t.Fatal("rerun keeps recorded")
	}
	if RecordMinimal(AuthConsumed, true) != AuthConsumed {
		t.Fatal("consumed stays consumed")
	}
}

func TestPolicyVersionAndBundle(t *testing.T) {
	t.Parallel()

	digest := DigestPair("sdlc", "{}")
	if digest == "" || DigestPair("sdlc", "{}") != digest {
		t.Fatal("digest")
	}
	active := Version{ID: "v2"}
	saved := Snapshot{Task: "12", Phase: "implement", Version: "v1"}
	kept := SelectForPhase(saved, active, false)
	if kept.Version != "v1" {
		t.Fatalf("retry %#v", kept)
	}
	entered := SelectForPhase(saved, active, true)
	if entered.Version != "v2" {
		t.Fatalf("enter %#v", entered)
	}
	fresh := SelectForPhase(Snapshot{Task: "13"}, active, false)
	if fresh.Version != "v2" {
		t.Fatalf("new %#v", fresh)
	}

	text := Bundle(Instructions{SDLC: "process", Repository: "repo", Instance: "", Notes: "note"})
	if text != "process\n\nrepo\n\nnote" {
		t.Fatalf("bundle %q", text)
	}
}
