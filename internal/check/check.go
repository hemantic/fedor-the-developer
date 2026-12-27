package check

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/rules"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/setup"
)

// Level is how badly a missing item blocks setup.
type Level string

const (
	// LevelRequired stops setup.
	LevelRequired Level = "required"
	// LevelDesirable can be declined.
	LevelDesirable Level = "desirable"
	// LevelConsistency is a mismatch with an offered fix.
	LevelConsistency Level = "consistency"
)

// Item is one readiness finding.
type Item struct {
	Name   string `json:"name"`
	Level  Level  `json:"level"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// Report is the tune check result.
type Report struct {
	OK           bool         `json:"ok"`
	Instance     string       `json:"instance,omitempty"`
	Items        []Item       `json:"items"`
	Rules        []rules.Rule `json:"rules,omitempty"`
	SDLCCompared bool         `json:"sdlcCompared"`
}

// Input is everything tune check needs. Tests pass these values directly.
type Input struct {
	Home     home.Paths
	Cwd      string
	Instance string
	Runner   proc.Runner
}

// Run performs the readiness checks without starting an agent.
func Run(ctx context.Context, in Input) Report {
	report := Report{OK: true}
	report.Items = append(report.Items, checkGit(in.Runner))
	report.Items = append(report.Items, checkHome(in.Home))
	ghItem, ghReady := checkGH(ctx, in.Runner)
	report.Items = append(report.Items, ghItem)
	rec, dir, layers, repoItem := loadTarget(in)
	report.Items = append(report.Items, checkHarness(ctx, in.Runner, rec, layers, repoItem.OK))
	report.Items = append(report.Items, repoItem)
	if rec.Name != "" {
		report.Instance = rec.Name
	}
	report.Items = append(report.Items, checkSDLC(layers, repoItem.OK))
	report.Items = append(report.Items, checkFedor(in.Cwd, layers, repoItem.OK))
	live := liveLayers(ctx, in, rec, layers, repoItem.OK)
	report.Items = append(report.Items, checkLabels(live, repoItem.OK))
	report.Items = append(report.Items, checkCI(live, repoItem.OK))
	report.Items = append(report.Items, checkSources(dir, live, repoItem.OK)...)
	agree, compared := checkAgree(ctx, in, rec, dir, live, repoItem.OK)
	report.Items = append(report.Items, agree)
	report.SDLCCompared = compared

	if ghReady && repoItem.OK {
		report.Items = append(report.Items, checkGitHubWrite(ctx, in, live))
		report.Items = append(report.Items, checkGitHubLabels(ctx, in, live))
		report.Items = append(report.Items, checkInstances(ctx, in, rec, live)...)
		report.Items = append(report.Items, checkBaseBranch(ctx, in, live))
		report.Items = append(report.Items, checkGitHubCI(ctx, in, live))
		ruleItems, ruleList := checkRules(ctx, in, live)
		report.Items = append(report.Items, ruleItems...)
		report.Rules = ruleList
		report.Items = append(report.Items, checkLanding(ctx, in, rec, live, ruleList)...)
		saveRules(dir, live.Process.BaseBranch, pairDigest(ctx, in, rec, live), ruleList)
	}

	for _, item := range report.Items {
		if !item.OK && item.Level == LevelRequired {
			report.OK = false
		}
	}
	return report
}

func checkGit(runner proc.Runner) Item {
	if proc.Available(runner, "git") {
		return Item{Name: "git", Level: LevelRequired, OK: true, Detail: "git is installed"}
	}
	return Item{Name: "git", Level: LevelRequired, Detail: "git is not installed", Fix: "Install git and run the check again"}
}

func checkHome(paths home.Paths) Item {
	if err := paths.Writable(); err != nil {
		return Item{Name: "fedor-home", Level: LevelRequired, Detail: err.Error(), Fix: "Make ~/.fedor writable"}
	}
	return Item{Name: "fedor-home", Level: LevelRequired, OK: true, Detail: paths.Root + " is writable"}
}

func checkGH(ctx context.Context, runner proc.Runner) (Item, bool) {
	if !proc.Available(runner, "gh") {
		return Item{Name: "gh", Level: LevelRequired, Detail: "gh is not installed", Fix: "Install gh and log in first"}, false
	}
	result, err := runner.Run(ctx, "", "gh", "auth", "status")
	if err != nil {
		return Item{Name: "gh", Level: LevelRequired, Detail: "gh is not logged in", Fix: "Install gh and log in first"}, false
	}
	_ = result
	return Item{Name: "gh", Level: LevelRequired, OK: true, Detail: "gh is installed and logged in"}, true
}

// checkHarness looks at the harness of the instance and of its reviewer. With
// no instance it looks for one that could be chosen. A model is called only by
// fedor init and by a change of the harness, not here.
func checkHarness(ctx context.Context, runner proc.Runner, rec instance.Record, layers config.Layers, repoOK bool) Item {
	item := Item{Name: "harness", Level: LevelRequired}
	if rec.Name != "" && repoOK {
		for _, settings := range []config.Harness{layers.Harness, layers.Harness.Reviewer()} {
			if !harness.LoggedIn(ctx, runner, settings) {
				item.Detail = settings.Kind + " is not installed or not logged in"
				item.Fix = "Install it and log in, or choose another harness with fedor tune --harness"
				return item
			}
		}
		item.OK, item.Detail = true, layers.Harness.Kind+" is installed and logged in"
		return item
	}
	ready := setup.ReadyHarnesses(ctx, runner)
	if len(ready) == 0 {
		item.Detail, item.Fix = "no supported harness is installed and logged in", "Install and log in to a supported harness first"
		return item
	}
	item.OK, item.Detail = true, "installed and logged in: "+strings.Join(ready, ", ")
	return item
}

func loadTarget(in Input) (instance.Record, instance.Dir, config.Layers, Item) {
	layers, err := config.Load(config.Source{Checkout: in.Cwd})
	if err != nil {
		return instance.Record{}, instance.Dir{}, config.Layers{}, Item{Name: "repository", Level: LevelRequired, Detail: err.Error(), Fix: "Fix the repository settings"}
	}
	rec, dir, err := instance.Select(in.Home, in.Instance, in.Cwd)
	if err != nil {
		if proc.DirExists(filepath.Join(in.Cwd, ".git")) || fileExists(filepath.Join(in.Cwd, ".git")) {
			return instance.Record{}, instance.Dir{}, layers, Item{Name: "repository", Level: LevelRequired, OK: true, Detail: "local checkout is present; no instance is selected"}
		}
		return instance.Record{}, instance.Dir{}, layers, Item{Name: "repository", Level: LevelRequired, Detail: "no GitHub checkout or instance was found", Fix: "Run the check from the application checkout"}
	}
	loaded, loadErr := config.Load(config.Source{Checkout: rec.Checkout, Instance: dir})
	if loadErr != nil {
		return rec, dir, layers, Item{Name: "repository", Level: LevelRequired, Detail: loadErr.Error(), Fix: "Fix the instance or repository settings"}
	}
	return rec, dir, loaded, Item{Name: "repository", Level: LevelRequired, OK: true, Detail: rec.Repository + " at " + rec.Checkout}
}

func checkSDLC(layers config.Layers, repoOK bool) Item {
	if !repoOK {
		return Item{Name: "sdlc", Level: LevelDesirable, Detail: "skipped until the repository is readable"}
	}
	if strings.TrimSpace(layers.SDLC) == "" {
		return Item{Name: "sdlc", Level: LevelDesirable, Detail: "SDLC.md is missing", Fix: "Draft SDLC.md or use the default"}
	}
	if text, _, err := config.DefaultPair(); err == nil && text == layers.SDLC {
		return Item{Name: "sdlc", Level: LevelDesirable, OK: true, Detail: "the product's default SDLC.md applies"}
	}
	return Item{Name: "sdlc", Level: LevelDesirable, OK: true, Detail: "SDLC.md is present"}
}

func checkFedor(cwd string, layers config.Layers, repoOK bool) Item {
	if !repoOK {
		return Item{Name: "fedor-dir", Level: LevelDesirable, Detail: "skipped until the repository is readable"}
	}
	if layers.Process.BaseBranch == "" {
		return Item{Name: "fedor-dir", Level: LevelDesirable, Detail: ".fedor/ is not valid", Fix: "Compile .fedor/ from SDLC.md or use the defaults"}
	}
	if cwd != "" && !proc.DirExists(filepath.Join(cwd, ".fedor")) {
		return Item{Name: "fedor-dir", Level: LevelDesirable, OK: true, Detail: ".fedor/ is absent; product defaults apply"}
	}
	if len(layers.Outdated) > 0 {
		return Item{Name: "fedor-dir", Level: LevelDesirable, Detail: strings.Join(layers.Outdated, "; "), Fix: "Rename the settings in a pull request; the earlier names still work"}
	}
	return Item{Name: "fedor-dir", Level: LevelDesirable, OK: true, Detail: ".fedor/ is valid"}
}

func checkLabels(layers config.Layers, repoOK bool) Item {
	if !repoOK {
		return Item{Name: "labels", Level: LevelDesirable, Detail: "skipped until the repository is readable"}
	}
	names := sdlc.ConfiguredLabels(layers.Process.Labels)
	return Item{Name: "labels", Level: LevelDesirable, OK: true, Detail: fmt.Sprintf("%d configured label roles", len(names))}
}

// checkSources says how the last check of each source went.
func checkSources(dir instance.Dir, layers config.Layers, repoOK bool) []Item {
	enabled := ingress.Enabled(layers)
	if !repoOK || dir.Name == "" || len(enabled) == 0 {
		return nil
	}
	state, err := ingress.Load(dir.Ingress())
	if err != nil {
		return []Item{{Name: "sources", Level: LevelDesirable, Detail: err.Error(), Fix: "Move the file away; the collectors read the issues again"}}
	}
	var items []Item
	for i, line := range state.Text(enabled) {
		name := enabled[i]
		item := Item{Name: "source", Level: LevelDesirable, Detail: line, OK: state.Sources[name].Problem == ""}
		if missing := ingress.Missing(name, layers.RepoIngress); len(missing) > 0 {
			item.OK, item.Detail = false, name+": "+strings.Join(missing, ", ")+" is not set"
			item.Fix = "Add it to .fedor/ingress.json"
		} else if !item.OK {
			item.Fix = "Check the MCP server of " + ingress.Titles[name] + " and its login in " + layers.Harness.Kind
		}
		items = append(items, item)
	}
	return items
}

func checkCI(layers config.Layers, repoOK bool) Item {
	if !repoOK {
		return Item{Name: "ci", Level: LevelDesirable, Detail: "skipped until the repository is readable"}
	}
	if !sdlc.CIEnabled(layers.Process.CI) {
		return Item{Name: "ci", Level: LevelDesirable, OK: true, Detail: "CI block is off"}
	}
	return Item{Name: "ci", Level: LevelDesirable, OK: true, Detail: "CI block is on for " + layers.Process.CI.Workflow + " / " + layers.Process.CI.Job}
}

func liveLayers(ctx context.Context, in Input, rec instance.Record, layers config.Layers, repoOK bool) config.Layers {
	if !repoOK {
		return layers
	}
	checkout := checkoutPath(in, rec)
	sdlcText, processText, ok := config.ReadBasePair(ctx, in.Runner, checkout, layers.Process.BaseBranch)
	if !ok {
		return layers
	}
	process, err := config.ParseProcess(processText)
	if err != nil {
		return layers
	}
	layers.SDLC = sdlcText
	layers.Process = process
	return layers
}

func checkoutPath(in Input, rec instance.Record) string {
	if rec.Checkout != "" {
		return rec.Checkout
	}
	return in.Cwd
}

func checkAgree(ctx context.Context, in Input, rec instance.Record, dir instance.Dir, layers config.Layers, repoOK bool) (Item, bool) {
	if !repoOK {
		return Item{Name: "agree", Level: LevelConsistency, Detail: "skipped until the repository is readable"}, false
	}
	script := sdlc.ScriptCheck(layers.SDLC, layers.Process)
	if script.Status == sdlc.StatusMismatch {
		return Item{Name: "agree", Level: LevelConsistency, Detail: script.Sentence, Fix: "Add the names to SDLC.md or change .fedor/process.json"}, false
	}
	compared := comparisonCurrent(ctx, in, rec, dir, layers)
	if compared {
		return Item{Name: "agree", Level: LevelConsistency, OK: true, Detail: "script check passed; agent comparison is current"}, true
	}
	return Item{Name: "agree", Level: LevelConsistency, OK: true, Detail: "script check passed; agent comparison is not current"}, false
}

func comparisonCurrent(ctx context.Context, in Input, rec instance.Record, dir instance.Dir, layers config.Layers) bool {
	if dir.Name == "" {
		return false
	}
	data, err := os.ReadFile(dir.SDLCCheck())
	if err != nil {
		return false
	}
	var check sdlc.Check
	if err := json.Unmarshal(data, &check); err != nil {
		return false
	}
	digest := pairDigest(ctx, in, rec, layers)
	if digest == "" {
		return false
	}
	return sdlc.Current(check, digest) && check.Status == sdlc.StatusValid
}

func pairDigest(ctx context.Context, in Input, rec instance.Record, layers config.Layers) string {
	sdlcText, processText, ok := config.ReadBasePair(ctx, in.Runner, checkoutPath(in, rec), layers.Process.BaseBranch)
	if !ok {
		return ""
	}
	return sdlc.DigestPair(sdlcText, processText)
}

func checkGitHubLabels(ctx context.Context, in Input, layers config.Layers) Item {
	owner, repo, ok := splitRepo(ctx, in)
	if !ok {
		return Item{Name: "github-labels", Level: LevelConsistency, Detail: "repository owner and name are unknown", Fix: "Select an instance or run from a GitHub checkout"}
	}
	gh := layers.Harness.GHCommand
	if gh == "" {
		gh = "gh"
	}
	present, err := github.Client{Runner: in.Runner, GH: gh, Owner: owner, Repo: repo}.Labels(ctx)
	if err != nil {
		return Item{Name: "github-labels", Level: LevelConsistency, Detail: "GitHub labels could not be read", Fix: "Check gh access to the repository"}
	}
	halt := sdlc.EvaluateHalt(sdlc.ConfiguredLabels(layers.Process.Labels), present, sdlc.LabelsKnown)
	if halt.Halted {
		return Item{Name: "github-labels", Level: LevelConsistency, Detail: "missing labels: " + strings.Join(halt.Missing, ", "), Fix: "Create the configured labels on GitHub"}
	}
	return Item{Name: "github-labels", Level: LevelConsistency, OK: true, Detail: "configured labels exist on GitHub"}
}

// checkInstances looks at what the instances of the repository share: the
// roles, the labels they take, and the tasks.
func checkInstances(ctx context.Context, in Input, rec instance.Record, layers config.Layers) []Item {
	store := claims.Store{Runner: in.Runner, Checkout: checkoutPath(in, rec), Name: rec.Name}
	view, err := store.Read(ctx)
	if err != nil {
		return []Item{{Name: "instances", Level: LevelConsistency, Detail: "the records under refs/fedor/ could not be read: " + err.Error(), Fix: "Check git access to the repository"}}
	}
	items := []Item{{Name: "instances", Level: LevelConsistency, OK: true, Detail: "the instances of the repository are readable"}}
	if len(view.Instances) == 0 {
		items[0].Detail = "no instance has started for this repository yet"
	} else if vacant := view.Vacant(); len(vacant) > 0 {
		items[0] = Item{Name: "instances", Level: LevelConsistency, Detail: "no instance has the roles " + strings.Join(vacant, ", "), Fix: "Give them to an instance: fedor tune --roles " + strings.Join(vacant, ",")}
	}
	client, ok := ghClient(ctx, in, layers)
	if !ok {
		return items
	}
	return append(items, checkTaken(ctx, client, view), checkUnowned(ctx, client, view, layers))
}

// checkTaken finds labels that an instance takes and GitHub does not have.
func checkTaken(ctx context.Context, client github.Client, view *claims.View) Item {
	present, err := client.Labels(ctx)
	if err != nil {
		return Item{Name: "instance-labels", Level: LevelConsistency, Detail: "GitHub labels could not be read", Fix: "Check gh access to the repository"}
	}
	var missing []string
	for _, member := range view.Members(time.Now()) {
		for _, label := range member.Labels {
			if !slices.Contains(present, label) {
				missing = append(missing, label+" of "+member.Name)
			}
		}
	}
	if len(missing) > 0 {
		return Item{Name: "instance-labels", Level: LevelConsistency, Detail: "GitHub has no label " + strings.Join(missing, ", "), Fix: "Create the label, or change it with fedor tune --take-labels"}
	}
	return Item{Name: "instance-labels", Level: LevelConsistency, OK: true, Detail: "the labels that the instances take exist"}
}

// checkUnowned finds tickets that look taken and belong to nobody. An earlier
// version, or a person, may have set the label.
func checkUnowned(ctx context.Context, client github.Client, view *claims.View, layers config.Layers) Item {
	label := layers.Process.Labels.Claimed
	open, err := client.Open(ctx)
	if err != nil {
		return Item{Name: "claimed-issues", Level: LevelConsistency, Detail: "issues could not be read", Fix: "Check gh access to the repository"}
	}
	var lost []int
	for _, issue := range open {
		if claim, ok := view.Claims[issue.Number]; github.HasLabel(issue.Labels, label) && (!ok || claim.Ended) {
			lost = append(lost, issue.Number)
		}
	}
	if len(lost) > 0 {
		return Item{Name: "claimed-issues", Level: LevelConsistency, Detail: "no instance owns " + claims.Numbers(lost) + ", though the label " + label + " is set", Fix: "Remove the label, and give the start signal again when Fedor should do the work"}
	}
	return Item{Name: "claimed-issues", Level: LevelConsistency, OK: true, Detail: "every issue with the label " + label + " has an owner"}
}

func splitRepository(repository string) (string, string, bool) {
	owner, repo, ok := strings.Cut(repository, "/")
	return owner, repo, ok && owner != "" && repo != ""
}

func checkRules(ctx context.Context, in Input, layers config.Layers) ([]Item, []rules.Rule) {
	owner, repo, ok := splitRepo(ctx, in)
	if !ok {
		return []Item{{Name: "branch-rules", Level: LevelConsistency, Detail: "repository owner and name are unknown", Fix: "Select an instance or run from a GitHub checkout"}}, nil
	}
	gh := layers.Harness.GHCommand
	if gh == "" {
		gh = "gh"
	}
	github, err := rules.Read(ctx, in.Runner, gh, owner, repo, layers.Process.BaseBranch)
	if err != nil {
		return []Item{{Name: "branch-rules", Level: LevelConsistency, Detail: err.Error(), Fix: "Check gh access to the repository"}}, nil
	}
	report := rules.Combine(github, layers.Process.BaseBranchRules)
	report.BaseBranch = layers.Process.BaseBranch
	var items []Item
	for _, rule := range report.Rules {
		items = append(items, ruleItem(rule))
	}
	return items, report.Rules
}

// checkLanding names what keeps ready work from landing.
func checkLanding(ctx context.Context, in Input, rec instance.Record, layers config.Layers, list []rules.Rule) []Item {
	client, ok := ghClient(ctx, in, layers)
	if !ok || len(list) == 0 || !sdlc.CIEnabled(layers.Process.CI) {
		return nil
	}
	text := ""
	workflows, _ := client.Workflows(ctx)
	for _, workflow := range workflows {
		if workflow.Matches(layers.Process.CI.Workflow) {
			text, _, _ = config.ReadBaseFile(ctx, in.Runner, checkoutPath(in, rec), layers.Process.BaseBranch, workflow.Path)
		}
	}
	var items []Item
	for _, found := range landing.Obstacles(layers.Process, rules.Report{Rules: list}, text) {
		items = append(items, Item{Name: "landing:" + found.Name, Level: LevelConsistency, Detail: found.Detail, Fix: found.Fix})
	}
	if len(items) == 0 {
		return []Item{{Name: "landing", Level: LevelConsistency, OK: true, Detail: "the rules of the base branch and the workflow let ready work land"}}
	}
	return items
}

func ruleItem(rule rules.Rule) Item {
	item := Item{
		Name:   "rule:" + rule.Name,
		Level:  LevelConsistency,
		OK:     ruleOK(rule),
		Detail: fmt.Sprintf("%s is %v from %s", rule.Name, rule.Value, rule.Source),
	}
	if rule.Value == nil {
		item.Detail = rule.Name + " is not set"
		if rule.State == rules.StateUnknown {
			item.Detail = rule.Name + " is unknown; GitHub did not show it"
		}
	}
	if rule.Mismatch != "" {
		item.Detail = rule.Mismatch
		item.Fix = "Update SDLC.md or accept the GitHub rule"
	}
	if rule.Name == "nativeMergeQueue" && rule.State == rules.StateUnknown {
		item.Fix = "Name nativeMergeQueue in SDLC.md or grant read access"
	}
	return item
}

func ruleOK(rule rules.Rule) bool {
	if rule.Mismatch != "" {
		return false
	}
	if rule.Name == "nativeMergeQueue" && rule.State == rules.StateUnknown {
		return false
	}
	return true
}

func splitRepo(ctx context.Context, in Input) (string, string, bool) {
	rec, _, err := instance.Select(in.Home, in.Instance, in.Cwd)
	if err == nil {
		return splitRepository(rec.Repository)
	}
	return remoteRepository(ctx, in)
}

func remoteRepository(ctx context.Context, in Input) (string, string, bool) {
	if in.Runner == nil || in.Cwd == "" {
		return "", "", false
	}
	return setup.Repository(ctx, in.Runner, in.Cwd)
}

func ghClient(ctx context.Context, in Input, layers config.Layers) (github.Client, bool) {
	owner, repo, ok := splitRepo(ctx, in)
	if !ok {
		return github.Client{}, false
	}
	gh := layers.Harness.GHCommand
	if gh == "" {
		gh = "gh"
	}
	return github.Client{Runner: in.Runner, GH: gh, Owner: owner, Repo: repo}, true
}

func checkGitHubWrite(ctx context.Context, in Input, layers config.Layers) Item {
	client, ok := ghClient(ctx, in, layers)
	if !ok {
		return Item{Name: "gh-write", Level: LevelRequired, Detail: "repository owner and name are unknown", Fix: "Select an instance or run from a GitHub checkout"}
	}
	can, err := client.CanWrite(ctx)
	if err != nil {
		return Item{Name: "gh-write", Level: LevelRequired, Detail: "GitHub write access could not be read", Fix: "Check gh access to the repository"}
	}
	if !can {
		return Item{Name: "gh-write", Level: LevelRequired, Detail: "gh is not allowed to write to this repository", Fix: "Log in with an account that can write to this repository"}
	}
	return Item{Name: "gh-write", Level: LevelRequired, OK: true, Detail: "gh can write to this repository"}
}

func checkBaseBranch(ctx context.Context, in Input, layers config.Layers) Item {
	client, ok := ghClient(ctx, in, layers)
	if !ok {
		return Item{Name: "github-branch", Level: LevelConsistency, Detail: "repository owner and name are unknown", Fix: "Select an instance or run from a GitHub checkout"}
	}
	exists, err := client.BranchExists(ctx, layers.Process.BaseBranch)
	if err != nil || !exists {
		return Item{Name: "github-branch", Level: LevelConsistency, Detail: "base branch " + layers.Process.BaseBranch + " is missing on GitHub", Fix: "Create the base branch or change SDLC.md"}
	}
	return Item{Name: "github-branch", Level: LevelConsistency, OK: true, Detail: "base branch " + layers.Process.BaseBranch + " exists on GitHub"}
}

func checkGitHubCI(ctx context.Context, in Input, layers config.Layers) Item {
	client, ok := ghClient(ctx, in, layers)
	if !ok {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "repository owner and name are unknown", Fix: "Select an instance or run from a GitHub checkout"}
	}
	workflows, err := client.Workflows(ctx)
	if err != nil {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "GitHub workflows could not be read", Fix: "Check gh access to the repository"}
	}
	if !sdlc.CIEnabled(layers.Process.CI) {
		return ciOffItem(workflows)
	}
	return ciOnItem(ctx, client, layers, workflows)
}

func ciOffItem(workflows []github.Workflow) Item {
	if len(workflows) == 0 {
		return Item{Name: "github-ci", Level: LevelConsistency, OK: true, Detail: "CI block is off; repository has no workflow"}
	}
	return Item{Name: "github-ci", Level: LevelConsistency, OK: true, Detail: "CI block is off; repository has workflow " + workflows[0].Name}
}

func ciOnItem(ctx context.Context, client github.Client, layers config.Layers, workflows []github.Workflow) Item {
	if !slices.ContainsFunc(workflows, func(item github.Workflow) bool { return item.Matches(layers.Process.CI.Workflow) }) {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "configured workflow " + layers.Process.CI.Workflow + " is missing", Fix: "Add the workflow or change the CI block"}
	}
	runID, err := client.LatestRunID(ctx, layers.Process.CI.Workflow)
	if err != nil {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "configured workflow runs could not be read", Fix: "Check gh access to the repository"}
	}
	if runID == 0 {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "configured workflow " + layers.Process.CI.Workflow + " has not run", Fix: "Run the workflow once, or change the CI block"}
	}
	jobs, err := client.JobNames(ctx, runID)
	if err != nil {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "configured job could not be read", Fix: "Check gh access to the repository"}
	}
	if !slices.Contains(jobs, layers.Process.CI.Job) {
		return Item{Name: "github-ci", Level: LevelConsistency, Detail: "configured job " + layers.Process.CI.Job + " has not run", Fix: "Name the job that the workflow runs"}
	}
	return Item{Name: "github-ci", Level: LevelConsistency, OK: true, Detail: "configured workflow and job have run"}
}

func saveRules(dir instance.Dir, base, digest string, list []rules.Rule) {
	if dir.Name == "" || len(list) == 0 {
		return
	}
	payload := rules.Report{BaseBranch: base, Digest: digest, ReadAt: time.Now(), Rules: list}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(dir.State(), 0o755)
	_ = os.WriteFile(dir.BranchRules(), append(data, '\n'), 0o644)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Text formats the report for a person.
func Text(report Report) string {
	var b strings.Builder
	if report.OK {
		b.WriteString("tune check: required items passed\n")
	} else {
		b.WriteString("tune check: a required item is missing\n")
	}
	if report.Instance != "" {
		b.WriteString("instance: " + report.Instance + "\n")
	}
	for _, item := range report.Items {
		mark := "fail"
		if item.OK {
			mark = "ok"
		}
		fmt.Fprintf(&b, "%s [%s] %s: %s\n", mark, item.Level, item.Name, item.Detail)
		if item.Fix != "" && !item.OK {
			fmt.Fprintf(&b, "  fix: %s\n", item.Fix)
		}
	}
	if report.SDLCCompared {
		b.WriteString("SDLC comparison by an agent is current\n")
	} else {
		b.WriteString("SDLC comparison by an agent is not current\n")
	}
	return b.String()
}

// JSON formats the report for a skill.
func JSON(report Report) []byte {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return []byte(`{"ok":false}`)
	}
	return data
}
