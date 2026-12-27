package rules

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

type fakeCall struct {
	stdout string
	stderr string
	code   int
	err    error
}

type fakeRunner struct {
	calls map[string]fakeCall
}

func (f fakeRunner) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	path := ""
	if len(args) >= 2 {
		path = args[0] + " " + args[1]
	}
	call, ok := f.calls[name+" "+path]
	if !ok {
		return proc.Result{ExitCode: 1, Stderr: "missing " + path}, ferr.New(ferr.KindProcess, "missing")
	}
	result := proc.Result{Stdout: call.stdout, Stderr: call.stderr, ExitCode: call.code}
	return result, call.err
}

func (f fakeRunner) LookPath(name string) (string, error) {
	return name, nil
}

func TestReadUnprotectedAndAdmin(t *testing.T) {
	t.Parallel()

	runner := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {
			stdout: `{"default_branch":"main","allow_merge_commit":true,"allow_squash_merge":true,"allow_rebase_merge":false,"permissions":{"admin":true,"push":true}}`,
		},
		"gh api repos/owner/example-app/branches/main": {
			stdout: `{"protected":false}`,
		},
		"gh api repos/owner/example-app/rules/branches/main": {
			stdout: `[]`,
		},
		"gh api repos/owner/example-app/branches/main/protection": {
			stderr: "Branch not protected",
			code:   1,
			err:    ferr.New(ferr.KindProcess, "gh failed"),
		},
	}}
	got, err := Read(context.Background(), runner, "gh", "owner", "example-app", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.ProtectedVal {
		t.Fatal("unprotected")
	}
	if got.Rules["nativeMergeQueue"].State != StateAbsent {
		t.Fatalf("queue %#v", got.Rules["nativeMergeQueue"])
	}
	if len(got.MergeMethods) != 2 {
		t.Fatalf("methods %v", got.MergeMethods)
	}
}

func TestReadRulesetWithoutAdmin(t *testing.T) {
	t.Parallel()

	runner := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {
			stdout: `{"default_branch":"main","allow_squash_merge":true,"permissions":{"admin":false,"push":true}}`,
		},
		"gh api repos/owner/example-app/branches/main": {
			stdout: `{"protected":true}`,
		},
		"gh api repos/owner/example-app/rules/branches/main": {
			stdout: `[{"type":"merge_queue"},{"type":"pull_request","parameters":{"required_approving_review_count":1,"require_code_owner_review":true}},{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"check"}]}},{"type":"update"},{"type":"required_linear_history"},{"type":"non_fast_forward"}]`,
		},
	}}
	got, err := Read(context.Background(), runner, "gh", "owner", "example-app", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Rules["nativeMergeQueue"].Value != true {
		t.Fatalf("queue %#v", got.Rules["nativeMergeQueue"])
	}
	if got.Classic != StateUnknown {
		t.Fatalf("classic %s", got.Classic)
	}
	report := Combine(got, config.BaseBranchRules{})
	if names := report.Names("requiredChecks"); len(names) != 1 || names[0] != "check" || report.Number("requiredApprovals") != 1 || !report.On("codeOwnerReview") || !report.On("pushRestricted") {
		t.Fatalf("%+v", report)
	}
}

func TestReadClassicUnknownWithoutAdmin(t *testing.T) {
	t.Parallel()

	runner := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {
			stdout: `{"default_branch":"main","permissions":{"admin":false,"push":true}}`,
		},
		"gh api repos/owner/example-app/branches/main": {
			stdout: `{"protected":true}`,
		},
		"gh api repos/owner/example-app/rules/branches/main": {
			stderr: "HTTP 403",
			code:   1,
			err:    ferr.New(ferr.KindProcess, "gh failed"),
		},
	}}
	got, err := Read(context.Background(), runner, "gh", "owner", "example-app", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Rules["requiredApprovals"].State != StateUnknown {
		t.Fatalf("approvals %#v", got.Rules["requiredApprovals"])
	}
}

func TestReadClassicWithAdminAndFailures(t *testing.T) {
	t.Parallel()

	runner := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {
			stdout: `{"default_branch":"main","allow_rebase_merge":true,"permissions":{"admin":true,"push":true}}`,
		},
		"gh api repos/owner/example-app/branches/main": {
			stdout: `{"protected":true}`,
		},
		"gh api repos/owner/example-app/rules/branches/main": {
			stdout: `[]`,
		},
		"gh api repos/owner/example-app/branches/main/protection": {
			stdout: `{"restrictions":{},"required_status_checks":{"contexts":["ci"]},"required_pull_request_reviews":{"required_approving_review_count":2,"require_code_owner_reviews":false},"required_linear_history":{"enabled":true}}`,
		},
	}}
	got, err := Read(context.Background(), runner, "gh", "owner", "example-app", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Rules["requiredApprovals"].Value != 2 {
		t.Fatalf("approvals %#v", got.Rules["requiredApprovals"])
	}

	if _, err := Read(context.Background(), fakeRunner{calls: map[string]fakeCall{}}, "gh", "owner", "example-app", "main"); !ferr.IsKind(err, ferr.KindProcess) {
		t.Fatalf("repo fail: %v", err)
	}
}

func TestReadUnknownBranchAndBadJSON(t *testing.T) {
	t.Parallel()

	runner := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {
			stdout: `{`,
		},
		"gh api repos/owner/example-app/branches/main": {
			stderr: "HTTP 403",
			code:   1,
			err:    ferr.New(ferr.KindProcess, "gh failed"),
		},
		"gh api repos/owner/example-app/rules/branches/main": {
			stdout: `{`,
		},
	}}
	got, err := Read(context.Background(), runner, "gh", "owner", "example-app", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Protected != StateUnknown {
		t.Fatalf("protected %s", got.Protected)
	}
}

func TestParsersAndUnknownSources(t *testing.T) {
	t.Parallel()

	state, _ := protectedFrom("{", StateKnown)
	if state != StateUnknown {
		t.Fatalf("bad branch %s", state)
	}
	out := GitHub{Rules: map[string]Rule{}}
	fillRuleset(&out, "{")
	fillRuleset(&out, "[]")
	if out.Ruleset != StateAbsent {
		t.Fatalf("empty ruleset %s", out.Ruleset)
	}
	fillClassic(&out, "{")

	unprotected := GitHub{Protected: StateKnown, ProtectedVal: false, Ruleset: StateAbsent, Rules: map[string]Rule{}}
	markUnknownWithoutAdmin(&unprotected)
	if unprotected.Rules["nativeMergeQueue"].State != StateAbsent {
		t.Fatalf("unprotected %#v", unprotected.Rules["nativeMergeQueue"])
	}
	if sourceFor(StateAbsent) != SourceGitHub {
		t.Fatal("absent source")
	}
	if sourceFor(StateUnknown) != SourceUnknown {
		t.Fatal("unknown source")
	}

	empty := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {stdout: ""},
	}}
	if _, err := Read(context.Background(), empty, "gh", "owner", "example-app", "main"); !ferr.IsKind(err, ferr.KindProcess) {
		t.Fatalf("empty repo: %v", err)
	}

	runner := fakeRunner{calls: map[string]fakeCall{
		"gh api repos/owner/example-app": {
			stdout: `{"default_branch":"main","permissions":{"admin":false,"push":true}}`,
		},
		"gh api repos/owner/example-app/branches/main": {
			stdout: `{`,
		},
		"gh api repos/owner/example-app/rules/branches/main": {
			stdout: `[]`,
		},
	}}
	got, err := Read(context.Background(), runner, "gh", "owner", "example-app", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Protected != StateUnknown {
		t.Fatalf("protected %s", got.Protected)
	}
}

func TestCombineSDLCWins(t *testing.T) {
	t.Parallel()

	two := 2
	github := GitHub{
		Admin: true,
		Rules: map[string]Rule{
			"requiredApprovals": {Name: "requiredApprovals", State: StateKnown, Value: 1, Source: SourceGitHub},
			"protected":         {Name: "protected", State: StateKnown, Value: false, Source: SourceGitHub},
			"mergeMethods":      {Name: "mergeMethods", State: StateKnown, Value: []string{"squash"}, Source: SourceGitHub},
		},
	}
	report := Combine(github, config.BaseBranchRules{RequiredApprovals: &two, PushEnvironment: map[string]string{"ALLOW_MAIN_PUSH": "1"}})
	var approvals Rule
	for _, rule := range report.Rules {
		if rule.Name == "requiredApprovals" {
			approvals = rule
		}
	}
	if approvals.Value != 2 || approvals.Source != SourceSDLC || approvals.Mismatch == "" {
		t.Fatalf("approvals %#v", approvals)
	}

	silent := Combine(GitHub{Rules: map[string]Rule{}}, config.BaseBranchRules{})
	if silent.Rules[0].State != StateUnknown {
		t.Fatalf("silent %#v", silent.Rules[0])
	}

	on := true
	checks := Combine(github, config.BaseBranchRules{Protected: &on, RequiredChecks: []string{"lint"}, MergeMethods: []string{"merge"}})
	if checks.Rules[0].Mismatch == "" {
		t.Fatalf("protected mismatch %#v", checks.Rules[0])
	}
}

func TestSavedReport(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "rules.json")
	if report, err := Load(path); err != nil || len(report.Text()) != 0 {
		t.Fatal(report, err)
	}
	report := Report{BaseBranch: "main", Rules: []Rule{
		{Name: "approvals", State: StateKnown, Value: 2, Mismatch: "GitHub asks for 1"},
		{Name: "linearHistory", State: StateAbsent},
		{Name: "checks", State: StateUnknown},
	}}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	report, err = Load(path)
	want := "rules approvals=2|has no rule for linearHistory|rules that GitHub did not show: checks|disagrees with the process: GitHub asks for 1"
	if got := strings.Join(report.Text(), "|"); err != nil || got != want {
		t.Fatal(got, err)
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("a directory is not a report")
	}
}

// A rule against force pushes does not refuse an ordinary push.
func TestWhatRestrictsPushes(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]bool{`[{"type":"non_fast_forward"}]`: false, `[{"type":"update"}]`: true, `[{"type":"pull_request"}]`: true} {
		out := GitHub{Rules: map[string]Rule{}}
		fillRuleset(&out, body)
		if (out.Rules["pushRestricted"].Value == true) != want {
			t.Fatal(body)
		}
	}
	for body, want := range map[string]bool{`{"required_pull_request_reviews":{}}`: false, `{"required_pull_request_reviews":{},"enforce_admins":{"enabled":true}}`: true, `{"restrictions":{}}`: true} {
		out := GitHub{Rules: map[string]Rule{}}
		fillClassic(&out, body)
		if (out.Rules["pushRestricted"].Value == true) != want {
			t.Fatal(body)
		}
	}
}

func TestRequiresQueue(t *testing.T) {
	t.Parallel()
	failed := ferr.New(ferr.KindProcess, "gh failed")
	for want, call := range map[State]fakeCall{
		StateKnown:   {stdout: `[{"type":"update"},{"type":"merge_queue"}]`},
		StateAbsent:  {stdout: `[]`},
		StateUnknown: {stderr: "HTTP 403", err: failed},
	} {
		runner := fakeRunner{calls: map[string]fakeCall{"gh api repos/owner/example-app/rules/branches/main": call}}
		if got := RequiresQueue(context.Background(), runner, "gh", "owner", "example-app", "main"); got != want {
			t.Fatalf("%s, want %s", got, want)
		}
	}
	runner := fakeRunner{calls: map[string]fakeCall{"gh api repos/owner/example-app/rules/branches/main": {stdout: "{"}}}
	if RequiresQueue(context.Background(), runner, "gh", "owner", "example-app", "main") != StateUnknown {
		t.Fatal("an unreadable answer is unknown")
	}
	if (Report{}).Rule("linearHistory").State != StateUnknown {
		t.Fatal("a rule nobody read is unknown")
	}
}

func TestAllRuleSetsApplyTogether(t *testing.T) {
	t.Parallel()
	out := GitHub{Rules: map[string]Rule{}}
	fillRuleset(&out, `[
		{"type":"pull_request","parameters":{"required_approving_review_count":2,"require_code_owner_review":true}},
		{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"check"},{"context":"lint"}]}},
		{"type":"required_linear_history"},
		{"type":"pull_request","parameters":{"required_approving_review_count":0}},
		{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"check"},{"context":"deploy"}]}}]`)
	fillClassic(&out, `{"required_status_checks":{"contexts":["build"]},"required_pull_request_reviews":{"required_approving_review_count":1},"required_linear_history":{"enabled":false}}`)
	report := Combine(out, config.BaseBranchRules{})
	if names := strings.Join(report.Names("requiredChecks"), " "); names != "check lint deploy build" {
		t.Fatal(names)
	}
	if report.Number("requiredApprovals") != 2 || !report.On("codeOwnerReview") || !report.On("linearHistory") {
		t.Fatalf("%+v", report)
	}
}

func TestPlanWithoutRulesHasNone(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]State{
		`{"message":"Upgrade to GitHub Pro or make this repository public to enable this feature.","status":"403"}`: StateAbsent,
		`{"message":"Resource not accessible by integration","status":"403"}`:                                       StateUnknown,
	} {
		call := fakeCall{stdout: text, code: 1, err: ferr.New(ferr.KindProcess, "gh failed")}
		runner := fakeRunner{calls: map[string]fakeCall{"gh api repos/owner/example-app/rules/branches/main": call}}
		if got := RequiresQueue(t.Context(), runner, "gh", "owner", "example-app", "main"); got != want {
			t.Fatalf("%s: %s", text, got)
		}
	}
}
