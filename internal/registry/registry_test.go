package registry

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

func TestSlotsRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "slots.json")
	file, err := LoadSlots(path)
	if err != nil || len(file.Slots) != 0 {
		t.Fatalf("missing %#v %v", file, err)
	}
	file.Slots[Key(12)] = Slot{Issue: 12, Attempt: 1, Phase: "implement"}
	if err := SaveSlots(path, file); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSlots(path)
	if err != nil || loaded.Slots["12"].Issue != 12 {
		t.Fatalf("loaded %#v %v", loaded, err)
	}
	if err := SaveSlots(path, File{}); err != nil {
		t.Fatal(err)
	}
}

func TestPolicyHaltClaimingPublishPause(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	policyPath := filepath.Join(dir, "policy.json")
	policy, err := LoadPolicy(policyPath)
	if err != nil || policy.Snapshots == nil {
		t.Fatalf("policy %#v %v", policy, err)
	}
	policy.Active = sdlc.Version{ID: "v1"}
	if err := SavePolicy(policyPath, policy); err != nil {
		t.Fatal(err)
	}
	if err := SavePolicy(policyPath, PolicyFile{}); err != nil {
		t.Fatal(err)
	}
	haltPath := filepath.Join(dir, "halt.json")
	if _, err := LoadHalt(haltPath); err != nil {
		t.Fatal(err)
	}
	if err := SaveHalt(haltPath, HaltFile{Halted: true, Missing: []string{"go"}}); err != nil {
		t.Fatal(err)
	}
	halt, err := LoadHalt(haltPath)
	if err != nil || !halt.Halted {
		t.Fatalf("halt %#v %v", halt, err)
	}
	claimPath := filepath.Join(dir, "claiming.json")
	if _, err := LoadClaiming(claimPath); err != nil {
		t.Fatal(err)
	}
	if err := SaveClaiming(claimPath, Claiming{Paused: true}); err != nil {
		t.Fatal(err)
	}
	if err := SaveHeartbeat(filepath.Join(dir, "heartbeat.json"), Heartbeat{At: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func TestLoadJSONErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSlots(bad); err == nil {
		t.Fatal("slots")
	}
	if _, err := LoadPolicy(bad); err == nil {
		t.Fatal("policy")
	}
	if _, err := LoadHalt(bad); err == nil {
		t.Fatal("halt")
	}
	if _, err := LoadClaiming(bad); err == nil {
		t.Fatal("claiming")
	}
	if _, err := LoadSetup(bad); err == nil {
		t.Fatal("setup")
	}
	if _, err := LoadService(bad); err == nil {
		t.Fatal("service")
	}
	if _, err := LoadHeartbeat(bad); err == nil {
		t.Fatal("heartbeat")
	}
	if _, err := LoadHarnessPause(bad); err == nil {
		t.Fatal("pause")
	}
	blocked := filepath.Join(dir, "dir.json")
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSlots(blocked); err == nil {
		t.Fatal("dir")
	}
}

func TestSetupServiceAndPauseFiles(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "file.json")
	if err := SaveSetup(path, Setup{Config: "base", PR: 7}); err != nil {
		t.Fatal(err)
	}
	if setup, err := LoadSetup(path); err != nil || setup.PR != 7 {
		t.Fatalf("setup %#v %v", setup, err)
	}
	if err := SaveService(path, Service{Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if service, err := LoadService(path); err != nil || !service.Disabled {
		t.Fatalf("service %#v %v", service, err)
	}
	if err := SaveHarnessPause(path, retry.HarnessPause{Step: 1}); err != nil {
		t.Fatal(err)
	}
	if pause, err := LoadHarnessPause(path); err != nil || pause.Step != 1 {
		t.Fatalf("pause %#v %v", pause, err)
	}
	if SetupBranch("a-1") != "fedor-setup-a-1" {
		t.Fatal(SetupBranch("a-1"))
	}
}

func TestHealFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "self-heal.json")
	if err := SaveHeal(path, HealFile{Seen: []string{"a"}, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if file, err := LoadHeal(path); err != nil || file.Result != "done" || len(file.Seen) != 1 {
		t.Fatalf("%+v %v", file, err)
	}
}

func TestSkippedAndRuns(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "file.json")
	if err := SaveSkipped(path, Skipped{Reason: "paused", Tickets: []Skip{{Issue: 12, Reason: "paused"}}}); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadSkipped(path); err != nil || got.Reason != "paused" || got.Tickets[0].Issue != 12 {
		t.Fatal(got, err)
	}
	if err := SaveRun(path, Run{PID: 7}); err != nil {
		t.Fatal(err)
	}
	if LoadRun(path).PID != 7 || LoadRun(path+"x").PID != 0 {
		t.Fatal("run")
	}
}
