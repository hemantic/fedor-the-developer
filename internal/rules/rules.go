package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// State is how a GitHub rule was read.
type State string

const (
	// StateKnown means GitHub returned the value.
	StateKnown State = "known"
	// StateAbsent means GitHub said the rule is not there.
	StateAbsent State = "absent"
	// StateUnknown means GitHub refused or failed. Unknown is never absent.
	StateUnknown State = "unknown"
)

// Source names who supplied the effective value.
type Source string

const (
	// SourceSDLC means SDLC.md named the rule.
	SourceSDLC Source = "sdlc"
	// SourceGitHub means GitHub supplied the value.
	SourceGitHub Source = "github"
	// SourceUnknown means neither side gave a usable value.
	SourceUnknown Source = "unknown"
)

// Rule is one combined base-branch rule.
type Rule struct {
	Name     string `json:"name"`
	State    State  `json:"state"`
	Value    any    `json:"value,omitempty"`
	Source   Source `json:"source"`
	Mismatch string `json:"mismatch,omitempty"`
}

// Report is the saved result of one configuration read.
type Report struct {
	BaseBranch string `json:"baseBranch"`
	Digest     string `json:"digest,omitempty"`
	// ReadAt is when the service read GitHub.
	ReadAt      time.Time `json:"readAt,omitzero"`
	Admin       bool      `json:"admin"`
	Permissions string    `json:"permissions"`
	Rules       []Rule    `json:"rules"`
}

// GitHub is the recorded read of repository rules.
type GitHub struct {
	DefaultBranch string
	Admin         bool
	Push          bool
	MergeMethods  []string
	Protected     State
	ProtectedVal  bool
	Ruleset       State
	Classic       State
	Rules         map[string]Rule
}

// Read asks GitHub in the order the setup plan names. Each request keeps
// earlier results when a later one fails.
func Read(ctx context.Context, runner proc.Runner, gh, owner, repo, base string) (GitHub, error) {
	out := GitHub{Rules: map[string]Rule{}}
	repoBody, repoState := api(ctx, runner, gh, fmt.Sprintf("repos/%s/%s", owner, repo))
	if repoState != StateKnown {
		return out, ferr.New(ferr.KindProcess, "cannot read repository")
	}
	fillRepo(&out, repoBody)
	if base == "" {
		base = out.DefaultBranch
	}

	branchBody, branchState := api(ctx, runner, gh, fmt.Sprintf("repos/%s/%s/branches/%s", owner, repo, base))
	out.Protected, out.ProtectedVal = protectedFrom(branchBody, branchState)

	rulesBody, rulesState := api(ctx, runner, gh, fmt.Sprintf("repos/%s/%s/rules/branches/%s", owner, repo, base))
	out.Ruleset = rulesState
	if rulesState == StateKnown {
		fillRuleset(&out, rulesBody)
	}

	if out.Admin {
		classicBody, classicState := api(ctx, runner, gh, fmt.Sprintf("repos/%s/%s/branches/%s/protection", owner, repo, base))
		out.Classic = classicState
		if classicState == StateKnown {
			fillClassic(&out, classicBody)
		}
		if classicState == StateAbsent {
			markAbsentIfEmpty(&out)
		}
	} else {
		out.Classic = StateUnknown
		markUnknownWithoutAdmin(&out)
	}
	fillMergeMethods(&out)
	return out, nil
}

func api(ctx context.Context, runner proc.Runner, gh, path string) (string, State) {
	result, err := runner.Run(ctx, "", gh, "api", path)
	if err == nil {
		if strings.TrimSpace(result.Stdout) == "" {
			return result.Stdout, StateAbsent
		}
		return result.Stdout, StateKnown
	}
	text := proc.Combined(result)
	if strings.Contains(text, "404") || strings.Contains(text, "Not Found") || strings.Contains(text, "Branch not protected") {
		return text, StateAbsent
	}
	// The plan of this account has no rules for a private repository, so none
	// is in force.
	if strings.Contains(text, "Upgrade to GitHub") && strings.Contains(text, "to enable this feature") {
		return text, StateAbsent
	}
	return text, StateUnknown
}

type repoJSON struct {
	DefaultBranch    string `json:"default_branch"`
	AllowMergeCommit bool   `json:"allow_merge_commit"`
	AllowSquashMerge bool   `json:"allow_squash_merge"`
	AllowRebaseMerge bool   `json:"allow_rebase_merge"`
	Permissions      struct {
		Admin bool `json:"admin"`
		Push  bool `json:"push"`
	} `json:"permissions"`
}

func fillRepo(out *GitHub, body string) {
	var repo repoJSON
	if err := json.Unmarshal([]byte(body), &repo); err != nil {
		return
	}
	out.DefaultBranch = repo.DefaultBranch
	out.Admin = repo.Permissions.Admin
	out.Push = repo.Permissions.Push
	if repo.AllowMergeCommit {
		out.MergeMethods = append(out.MergeMethods, "merge")
	}
	if repo.AllowSquashMerge {
		out.MergeMethods = append(out.MergeMethods, "squash")
	}
	if repo.AllowRebaseMerge {
		out.MergeMethods = append(out.MergeMethods, "rebase")
	}
}

type branchJSON struct {
	Protected bool `json:"protected"`
}

func protectedFrom(body string, state State) (State, bool) {
	if state != StateKnown {
		return state, false
	}
	var branch branchJSON
	if err := json.Unmarshal([]byte(body), &branch); err != nil {
		return StateUnknown, false
	}
	return StateKnown, branch.Protected
}

type rulesetRule struct {
	Type       string `json:"type"`
	Parameters struct {
		RequiredApprovingReviewCount int  `json:"required_approving_review_count"`
		RequireCodeOwnerReview       bool `json:"require_code_owner_review"`
		RequiredStatusChecks         []struct {
			Context string `json:"context"`
		} `json:"required_status_checks"`
	} `json:"parameters"`
}

func fillRuleset(out *GitHub, body string) {
	var rules []rulesetRule
	if err := json.Unmarshal([]byte(body), &rules); err != nil {
		return
	}
	if len(rules) == 0 {
		out.Ruleset = StateAbsent
		return
	}
	for _, rule := range rules {
		applyRuleset(out, rule)
	}
}

func applyRuleset(out *GitHub, rule rulesetRule) {
	switch rule.Type {
	case "update":
		out.Rules["pushRestricted"] = known("pushRestricted", true, SourceGitHub)
	case "required_status_checks":
		names := []string{}
		for _, check := range rule.Parameters.RequiredStatusChecks {
			names = append(names, check.Context)
		}
		out.requireChecks(names)
	case "pull_request":
		// Changes must come through a pull request, so a push is refused.
		out.Rules["pushRestricted"] = known("pushRestricted", true, SourceGitHub)
		out.requireReview(rule.Parameters.RequiredApprovingReviewCount, rule.Parameters.RequireCodeOwnerReview)
	case "merge_queue":
		out.Rules["nativeMergeQueue"] = known("nativeMergeQueue", true, SourceGitHub)
	case "required_linear_history":
		out.Rules["linearHistory"] = known("linearHistory", true, SourceGitHub)
	}
}

// requireChecks adds checks to those of the other rule sets. GitHub applies all
// of them together.
func (g *GitHub) requireChecks(names []string) {
	all, _ := g.Rules["requiredChecks"].Value.([]string)
	all = append([]string{}, all...)
	for _, name := range names {
		if !slices.Contains(all, name) {
			all = append(all, name)
		}
	}
	g.Rules["requiredChecks"] = known("requiredChecks", all, SourceGitHub)
}

// requireReview keeps the strictest review rule.
func (g *GitHub) requireReview(approvals int, codeOwners bool) {
	before, _ := g.Rules["requiredApprovals"].Value.(int)
	g.Rules["requiredApprovals"] = known("requiredApprovals", max(before, approvals), SourceGitHub)
	g.Rules["codeOwnerReview"] = known("codeOwnerReview", codeOwners || g.Rules["codeOwnerReview"].Value == true, SourceGitHub)
}

type classicJSON struct {
	RequiredStatusChecks *struct {
		Contexts []string `json:"contexts"`
	} `json:"required_status_checks"`
	RequiredPullRequestReviews *struct {
		RequiredApprovingReviewCount int  `json:"required_approving_review_count"`
		RequireCodeOwnerReviews      bool `json:"require_code_owner_reviews"`
	} `json:"required_pull_request_reviews"`
	RequiredLinearHistory *struct {
		Enabled bool `json:"enabled"`
	} `json:"required_linear_history"`
	EnforceAdmins struct {
		Enabled bool `json:"enabled"`
	} `json:"enforce_admins"`
	Restrictions any `json:"restrictions"`
}

func fillClassic(out *GitHub, body string) {
	var classic classicJSON
	if err := json.Unmarshal([]byte(body), &classic); err != nil {
		return
	}
	// Classic protection is readable only for an administrator, who may push
	// past required reviews unless the rules bind administrators too.
	if classic.Restrictions != nil || classic.RequiredPullRequestReviews != nil && classic.EnforceAdmins.Enabled {
		out.Rules["pushRestricted"] = known("pushRestricted", true, SourceGitHub)
	}
	if classic.RequiredStatusChecks != nil {
		out.requireChecks(classic.RequiredStatusChecks.Contexts)
	}
	if classic.RequiredPullRequestReviews != nil {
		out.requireReview(classic.RequiredPullRequestReviews.RequiredApprovingReviewCount, classic.RequiredPullRequestReviews.RequireCodeOwnerReviews)
	}
	if classic.RequiredLinearHistory != nil {
		out.Rules["linearHistory"] = known("linearHistory", classic.RequiredLinearHistory.Enabled || out.Rules["linearHistory"].Value == true, SourceGitHub)
	}
}

func markAbsentIfEmpty(out *GitHub) {
	for _, name := range ruleNames() {
		if _, ok := out.Rules[name]; !ok {
			out.Rules[name] = Rule{Name: name, State: StateAbsent, Source: SourceGitHub}
		}
	}
}

func markUnknownWithoutAdmin(out *GitHub) {
	if out.ProtectedVal && out.Ruleset != StateKnown {
		for _, name := range ruleNames() {
			if _, ok := out.Rules[name]; !ok {
				out.Rules[name] = Rule{Name: name, State: StateUnknown, Source: SourceUnknown}
			}
		}
		return
	}
	if out.Ruleset == StateAbsent || (out.Protected == StateKnown && !out.ProtectedVal) {
		markAbsentIfEmpty(out)
	}
}

func fillMergeMethods(out *GitHub) {
	out.Rules["protected"] = Rule{Name: "protected", State: out.Protected, Value: out.ProtectedVal, Source: SourceGitHub}
	if out.Protected != StateKnown {
		out.Rules["protected"] = Rule{Name: "protected", State: out.Protected, Source: sourceFor(out.Protected)}
	}
	out.Rules["mergeMethods"] = known("mergeMethods", out.MergeMethods, SourceGitHub)
}

func known(name string, value any, source Source) Rule {
	return Rule{Name: name, State: StateKnown, Value: value, Source: source}
}

func sourceFor(state State) Source {
	if state == StateUnknown {
		return SourceUnknown
	}
	return SourceGitHub
}

func ruleNames() []string {
	return []string{"pushRestricted", "requiredChecks", "requiredApprovals", "codeOwnerReview", "nativeMergeQueue", "linearHistory"}
}

// Combine applies SDLC.md over GitHub. SDLC.md wins. Unknown stays unknown
// unless SDLC.md names the rule.
func Combine(github GitHub, sdlc config.BaseBranchRules) Report {
	report := Report{Admin: github.Admin, Rules: make([]Rule, 0, 9)}
	report.Rules = append(report.Rules, combineBool("protected", github.Rules["protected"], sdlc.Protected))
	report.Rules = append(report.Rules, combineBool("pushRestricted", github.Rules["pushRestricted"], sdlc.PushRestricted))
	report.Rules = append(report.Rules, combineList("requiredChecks", github.Rules["requiredChecks"], sdlc.RequiredChecks))
	report.Rules = append(report.Rules, combineInt("requiredApprovals", github.Rules["requiredApprovals"], sdlc.RequiredApprovals))
	report.Rules = append(report.Rules, combineBool("codeOwnerReview", github.Rules["codeOwnerReview"], sdlc.CodeOwnerReview))
	report.Rules = append(report.Rules, combineBool("nativeMergeQueue", github.Rules["nativeMergeQueue"], sdlc.NativeMergeQueue))
	report.Rules = append(report.Rules, combineBool("linearHistory", github.Rules["linearHistory"], sdlc.LinearHistory))
	report.Rules = append(report.Rules, combineList("mergeMethods", github.Rules["mergeMethods"], sdlc.MergeMethods))
	if len(sdlc.PushEnvironment) > 0 {
		report.Rules = append(report.Rules, Rule{Name: "pushEnvironment", State: StateKnown, Value: sdlc.PushEnvironment, Source: SourceSDLC})
	} else {
		report.Rules = append(report.Rules, Rule{Name: "pushEnvironment", State: StateAbsent, Source: SourceSDLC})
	}
	return report
}

func combineBool(name string, github Rule, sdlc *bool) Rule {
	if sdlc != nil {
		rule := Rule{Name: name, State: StateKnown, Value: *sdlc, Source: SourceSDLC}
		if github.State == StateKnown && github.Value != *sdlc {
			rule.Mismatch = fmt.Sprintf("GitHub has %v", github.Value)
		}
		return rule
	}
	return fromGitHub(name, github)
}

func combineInt(name string, github Rule, sdlc *int) Rule {
	if sdlc != nil {
		rule := Rule{Name: name, State: StateKnown, Value: *sdlc, Source: SourceSDLC}
		if github.State == StateKnown && github.Value != *sdlc {
			rule.Mismatch = fmt.Sprintf("GitHub has %v", github.Value)
		}
		return rule
	}
	return fromGitHub(name, github)
}

func combineList(name string, github Rule, sdlc []string) Rule {
	if len(sdlc) > 0 {
		rule := Rule{Name: name, State: StateKnown, Value: sdlc, Source: SourceSDLC}
		if github.State == StateKnown && fmt.Sprint(github.Value) != fmt.Sprint(sdlc) {
			rule.Mismatch = fmt.Sprintf("GitHub has %v", github.Value)
		}
		return rule
	}
	return fromGitHub(name, github)
}

func fromGitHub(name string, github Rule) Rule {
	if github.Name == "" {
		return Rule{Name: name, State: StateUnknown, Source: SourceUnknown}
	}
	github.Name = name
	return github
}

// RequiresQueue asks GitHub now whether the branch needs its native merge
// queue. This is the one rule that is read again before every write.
func RequiresQueue(ctx context.Context, runner proc.Runner, gh, owner, repo, base string) State {
	body, state := api(ctx, runner, gh, fmt.Sprintf("repos/%s/%s/rules/branches/%s", owner, repo, base))
	if state != StateKnown {
		return state
	}
	var list []rulesetRule
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		return StateUnknown
	}
	for _, rule := range list {
		if rule.Type == "merge_queue" {
			return StateKnown
		}
	}
	return StateAbsent
}

// Rule returns one rule of the report. A rule nobody read is unknown.
func (r Report) Rule(name string) Rule {
	for _, rule := range r.Rules {
		if rule.Name == name {
			return rule
		}
	}
	return Rule{Name: name, State: StateUnknown, Source: SourceUnknown}
}

// On reports whether a rule is known to be in force.
func (r Report) On(name string) bool { return r.Rule(name).Value == true }

// Number is the value of a counting rule, or 0.
func (r Report) Number(name string) int {
	var out int
	r.into(name, &out)
	return out
}

// Names is the value of a list rule.
func (r Report) Names(name string) []string {
	var out []string
	r.into(name, &out)
	return out
}

// into reads a value alike from GitHub's answer and from the saved file.
func (r Report) into(name string, dest any) {
	data, _ := json.Marshal(r.Rule(name).Value)
	_ = json.Unmarshal(data, dest)
}

// Load reads the saved report. A missing file is an empty report.
func Load(path string) (Report, error) {
	var report Report
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return report, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &report)
	}
	return report, err
}

// Text names the rules by their state, and then every disagreement between
// GitHub and the process.
func (r Report) Text() []string {
	var set, absent, unknown, out []string
	for _, rule := range r.Rules {
		switch rule.State {
		case StateKnown:
			set = append(set, fmt.Sprintf("%s=%v", rule.Name, rule.Value))
		case StateAbsent:
			absent = append(absent, rule.Name)
		case StateUnknown:
			unknown = append(unknown, rule.Name)
		}
	}
	for _, group := range []struct {
		title string
		names []string
	}{{"rules", set}, {"has no rule for", absent}, {"rules that GitHub did not show:", unknown}} {
		if len(group.names) > 0 {
			out = append(out, group.title+" "+strings.Join(group.names, ", "))
		}
	}
	for _, rule := range r.Rules {
		if rule.Mismatch != "" {
			out = append(out, "disagrees with the process: "+rule.Mismatch)
		}
	}
	return out
}
