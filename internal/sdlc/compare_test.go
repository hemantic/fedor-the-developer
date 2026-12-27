package sdlc

import (
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

func TestScriptCheckAndParseAgent(t *testing.T) {
	t.Parallel()

	process := config.Process{
		BaseBranch: "main",
		Labels:     config.Labels{Go: "go", PlanRequired: "plan-required", Approved: "approved", Land: "land", Claimed: "1. claimed", Plan: "2. plan", Review: "3. review", NeedsInput: "needs-input", Blocked: "blocked"},
	}
	ok := ScriptCheck("main go plan-required approved land 1. claimed 2. plan 3. review needs-input blocked", process)
	if ok.Status != StatusPending {
		t.Fatalf("script %#v", ok)
	}
	miss := ScriptCheck("no names", process)
	if miss.Status != StatusMismatch || miss.Setting == "" {
		t.Fatalf("mismatch %#v", miss)
	}

	digest := DigestPair("sdlc", "{}")
	got, parsed := ParseAgent(`{"status":"valid","digest":"`+digest+`"}`, digest)
	if !parsed || got.Status != StatusValid {
		t.Fatalf("valid %#v %v", got, parsed)
	}
	if _, parsed = ParseAgent(`{"status":"valid","digest":"other"}`, digest); parsed {
		t.Fatal("late digest")
	}
	if _, parsed = ParseAgent("nope", digest); parsed {
		t.Fatal("bad json")
	}
	if _, parsed = ParseAgent(`{"status":"pending","digest":"`+digest+`"}`, digest); parsed {
		t.Fatal("pending")
	}
	mismatch, parsed := ParseAgent(`{"status":"mismatch","sentence":"branch","setting":"baseBranch"}`, digest)
	if !parsed || mismatch.Setting != "baseBranch" {
		t.Fatalf("mismatch %#v", mismatch)
	}
	if !Current(Check{Digest: digest, Status: StatusValid}, digest) {
		t.Fatal("current")
	}
	if Current(Check{Digest: "old", Status: StatusValid}, digest) {
		t.Fatal("stale")
	}
	if Prompt(digest, "sdlc", "{}") == "" {
		t.Fatal("prompt")
	}
}
