// Package setup connects one repository to a new dispatcher instance.
package setup

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/service"
)

// Reason says who has to act when a command stops.
type Reason string

const (
	// ReasonFailed means the command ran and could not finish.
	ReasonFailed Reason = "failed"
	// ReasonUsage means a flag is missing or wrong.
	ReasonUsage Reason = "usage"
	// ReasonPerson means a person has to log in or confirm.
	ReasonPerson Reason = "person"
)

// Stop ends a command and names what to do next.
type Stop struct {
	Reason  Reason
	Message string
	Flag    string
	Next    string
}

func (s *Stop) Error() string { return s.Message }

// The configuration outcomes, as --config names them.
const (
	ConfigReady          = "ready"
	ConfigFromRepository = "from-repository"
	ConfigBase           = "base"
	ConfigMinimal        = "minimal"
	ConfigRefuse         = "refuse"
)

// Configs are the values of --config.
var Configs = []string{ConfigReady, ConfigFromRepository, ConfigBase, ConfigMinimal, ConfigRefuse}

// Machine is what setup works on.
type Machine struct {
	Home     home.Paths
	Runner   proc.Runner
	Services service.Manager
	// Program and Version are the running fedor, which becomes the installed
	// version.
	Program string
	Version string
	// Path is where the service looks for gh and the harness.
	Path string
	// Wait is how long to wait for the first heartbeat.
	Wait time.Duration
	// DryRun reads the base branch from GitHub and leaves the checkout as it
	// is, without a fetch.
	DryRun bool
	// Trial runs one short session in a directory. Tests replace the real one.
	Trial func(ctx context.Context, settings config.Harness, dir string) error
	// Look reads an outside system once. Tests replace the real reading.
	// folder is where the session runs, or empty before the instance exists.
	Look func(ctx context.Context, folder string, settings config.Harness, source string, scope config.RepoIngress) error
	// Step hears what begins now, for a person who waits. It may be nil.
	Step func(text string)
	// Another allows one more instance next to the ones that the repository has.
	Another bool
}

// StepHarnesses is the step that looks for harnesses.
const StepHarnesses = "Looking for harnesses that are ready to work"

func (m Machine) step(text string) {
	if m.Step != nil {
		m.Step(text)
	}
}

// remoteBase keeps what a dry run read from the base branch.
type remoteBase struct {
	files map[string]*string
	err   error
}

// CI is a workflow that already runs on pull requests.
type CI struct {
	Workflow  string   `json:"workflow"`
	Job       string   `json:"job"`
	OtherJobs []string `json:"otherJobs,omitempty"`

	text string
}

// Offer is what the checks found and what a person can choose.
type Offer struct {
	Repository string   `json:"repository"`
	Checkout   string   `json:"checkout"`
	BaseBranch string   `json:"baseBranch"`
	Harnesses  []string `json:"harnesses"`
	Config     string   `json:"config"`
	Found      []string `json:"found"`
	CI         *CI      `json:"ci"`
	Running    []string `json:"running"`
	Existing   string   `json:"existing,omitempty"`
	// Instances already serve the repository, on any machine.
	Instances []claims.Member `json:"instances"`
	// Sources are the outside systems that the repository describes.
	Sources []string `json:"sources"`
	// NotReady is why the configuration of the repository cannot be used.
	NotReady string `json:"notReady,omitempty"`

	present []string
	id      string
	remote  *remoteBase
}

// ReadyHarnesses lists the harnesses that are installed and logged in. It
// costs no model call.
func ReadyHarnesses(ctx context.Context, runner proc.Runner) []string {
	ready := []string{}
	for _, kind := range harness.Kinds() {
		if harness.LoggedIn(ctx, runner, config.Harness{Kind: kind}) {
			ready = append(ready, kind)
		}
	}
	return ready
}

// TryHarness proves with one short session that the harness can edit a file and
// run a command with the chosen permissions.
func (m Machine) TryHarness(ctx context.Context, settings config.Harness) error {
	m.step("Trying " + settings.Kind + " in a short session; this can take up to " + strconv.Itoa(int(harness.TrialLimit.Minutes())) + " minutes")
	trial := m.Trial
	if trial == nil {
		trial = func(ctx context.Context, settings config.Harness, dir string) error {
			return harness.Trial(ctx, m.Runner, settings, dir)
		}
	}
	dir, err := os.MkdirTemp("", "fedor-trial-")
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "trial run", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	limited, cancel := context.WithTimeout(ctx, harness.TrialLimit)
	defer cancel()
	if err := trial(limited, settings, dir); err != nil {
		return &Stop{Reason: ReasonFailed, Flag: "--harness", Message: settings.Kind + " did not complete a trial run: " + err.Error(), Next: "Make " + settings.Kind + " work in a terminal, or choose another harness"}
	}
	return nil
}

// Repository reads the GitHub name of a checkout. It asks for the address as
// it is written, without the rewriting that git can be configured to do.
func Repository(ctx context.Context, runner proc.Runner, dir string) (string, string, bool) {
	result, err := runner.Run(ctx, dir, "git", "config", "--get", "remote.origin.url")
	if err != nil {
		return "", "", false
	}
	match := githubURL.FindStringSubmatch(strings.TrimSpace(result.Stdout))
	if match == nil {
		return "", "", false
	}
	return match[1], match[2], true
}

var githubURL = regexp.MustCompile(`^(?:https?://(?:[^/@]+@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([^/]+)/([^/]+?)(?:\.git)?/?$`)

// Application finds the main checkout of the GitHub repository that a
// directory belongs to. When there is none, it says why.
func Application(ctx context.Context, runner proc.Runner, cwd string) (string, string) {
	result, err := runner.Run(ctx, cwd, "git", "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	if err != nil || len(lines) != 3 {
		return "", "this directory is not in a git checkout"
	}
	root := lines[0]
	if lines[1] != lines[2] {
		// A linked worktree, such as one of a task.
		root = filepath.Dir(lines[2])
		if inside, err := runner.Run(ctx, root, "git", "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(inside.Stdout) != "true" {
			return "", "the main checkout of this worktree was not found"
		}
	}
	if _, _, ok := Repository(ctx, runner, root); !ok {
		return "", root + " has no GitHub remote named origin"
	}
	return root, ""
}

// Probe runs the required checks and looks at the repository. It writes
// nothing except what git fetches, and in a dry run nothing at all.
func (m Machine) Probe(ctx context.Context, cwd string) (Offer, error) {
	checkout, err := m.checkout(ctx, cwd)
	if err != nil {
		return Offer{}, err
	}
	owner, repo, ok := Repository(ctx, m.Runner, checkout)
	if !ok {
		return Offer{}, &Stop{Reason: ReasonFailed, Message: checkout + " has no GitHub remote named origin", Next: "Run fedor init from a local copy of a GitHub repository"}
	}
	offer := Offer{Repository: owner + "/" + repo, Checkout: checkout, Found: []string{}, Running: []string{}, Instances: []claims.Member{}, Sources: []string{}, remote: &remoteBase{files: map[string]*string{}}}
	client := m.client(offer.Repository)
	m.step("Checking your access to " + offer.Repository + " on GitHub")
	if err := m.checkGH(ctx, client); err != nil {
		return offer, err
	}
	if err := m.findInstances(&offer); err != nil || offer.Existing != "" && !m.Another {
		return offer, err
	}
	m.step("Looking for other dispatchers")
	if err := cmp.Or(m.unfinished(offer.Existing), m.findPeers(ctx, &offer)); err != nil {
		return offer, err
	}
	if err := m.findOldServices(ctx, &offer); err != nil {
		return offer, err
	}
	m.step(StepHarnesses)
	offer.Harnesses = ReadyHarnesses(ctx, m.Runner)
	if len(offer.Harnesses) == 0 {
		return offer, &Stop{Reason: ReasonPerson, Message: "no supported harness is ready", Next: "Install Cursor CLI, Claude Code, Codex, or BB, log in to it, and run fedor init again"}
	}
	return m.inspect(ctx, client, offer)
}

func (m Machine) checkout(ctx context.Context, cwd string) (string, error) {
	outside := &Stop{Reason: ReasonFailed, Message: cwd + " is not a local copy of a GitHub repository", Next: "Run fedor init from the application checkout"}
	if !proc.Available(m.Runner, "git") {
		return "", &Stop{Reason: ReasonFailed, Message: "git is not installed", Next: "Install git and run fedor init again"}
	}
	result, err := m.Runner.Run(ctx, cwd, "git", "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	if err != nil || len(lines) != 3 {
		return "", outside
	}
	if lines[1] != lines[2] {
		return "", &Stop{Reason: ReasonFailed, Message: cwd + " is a linked worktree, not the main checkout", Next: "Run fedor init from " + filepath.Dir(lines[2])}
	}
	return lines[0], nil
}

func (m Machine) checkGH(ctx context.Context, client github.Client) error {
	if !proc.Available(m.Runner, "gh") {
		return &Stop{Reason: ReasonFailed, Message: "gh is not installed", Next: "Install gh, run gh auth login, and run fedor init again"}
	}
	if _, err := m.Runner.Run(ctx, "", "gh", "auth", "status"); err != nil {
		return &Stop{Reason: ReasonPerson, Message: "gh is not logged in", Next: "Run gh auth login, and run fedor init again"}
	}
	can, err := client.CanWrite(ctx)
	if err != nil {
		return &Stop{Reason: ReasonFailed, Message: "GitHub did not say whether you can write to " + client.Owner + "/" + client.Repo + ": " + err.Error()}
	}
	if !can {
		return &Stop{Reason: ReasonFailed, Message: "the gh account has no write access to " + client.Owner + "/" + client.Repo, Next: "Ask for write access or log in with another account"}
	}
	return nil
}

func (m Machine) client(repository string) github.Client {
	owner, repo, _ := strings.Cut(repository, "/")
	return github.Client{Runner: m.Runner, Owner: owner, Repo: repo}
}

func (m Machine) findInstances(offer *Offer) error {
	list, err := instance.List(m.Home)
	if err != nil {
		return err
	}
	for _, rec := range list {
		if strings.EqualFold(rec.Repository, offer.Repository) {
			offer.Existing = rec.Name
		}
		if lock.Live((instance.Dir{Home: m.Home, Name: rec.Name}).Lock()) {
			offer.Running = append(offer.Running, rec.Name)
		}
	}
	return nil
}

// findOldServices stops before a second dispatcher takes the same tickets.
// The earlier program has no instance, so findInstances does not see it.
func (m Machine) findOldServices(ctx context.Context, offer *Offer) error {
	var names, stops []string
	for _, old := range m.Services.OldServices(ctx) {
		owner, repo, ok := Repository(ctx, m.Runner, old.Checkout)
		if old.Checkout == offer.Checkout || ok && strings.EqualFold(owner+"/"+repo, offer.Repository) {
			names, stops = append(names, old.Name), append(stops, old.Stop)
			continue
		}
		offer.Running = append(offer.Running, old.Name)
	}
	if len(names) == 0 {
		return nil
	}
	return &Stop{
		Reason:  ReasonPerson,
		Message: "a service of the earlier dispatcher already serves " + offer.Repository + ": " + strings.Join(names, ", "),
		Next:    "When it has no task at work, stop it with " + strings.Join(stops, " && ") + " and run fedor init again",
	}
}

// inspect decides which configuration to offer.
func (m Machine) inspect(ctx context.Context, client github.Client, offer Offer) (Offer, error) {
	m.step("Reading the labels and the base branch")
	var err error
	if offer.BaseBranch, err = client.DefaultBranch(ctx); err != nil {
		return offer, err
	}
	if offer.id, err = client.RepositoryID(ctx); err != nil {
		return offer, err
	}
	if offer.present, err = client.Labels(ctx); err != nil {
		return offer, err
	}
	if err := m.fetchBase(ctx, offer); err != nil {
		return offer, err
	}
	m.step("Reading the CI and the process files")
	workflows, err := client.Workflows(ctx)
	if err != nil {
		return offer, err
	}
	if offer.CI, err = m.findCI(ctx, client, offer, workflows); err != nil {
		return offer, err
	}
	offer.Found = m.signals(ctx, offer)
	offer.Config = ConfigBase
	if len(offer.Found) > 0 {
		offer.Config = ConfigFromRepository
	}
	if offer.NotReady = m.notReady(ctx, offer, workflows); offer.NotReady == "" {
		offer.Config = ConfigReady
	}
	if described, err := scope(instance.Dir{}, m.baseReader(ctx, offer)); err == nil {
		offer.Sources = usable(described)
	}
	return offer, offer.remote.err
}

func (m Machine) fetchBase(ctx context.Context, offer Offer) error {
	if m.DryRun {
		return nil
	}
	_, err := m.Runner.Run(ctx, offer.Checkout, "git", "fetch", "--quiet", "origin", "+refs/heads/"+offer.BaseBranch+":refs/remotes/origin/"+offer.BaseBranch)
	return err
}

func (m Machine) baseReader(ctx context.Context, offer Offer) func(string) (string, bool, error) {
	return func(path string) (string, bool, error) {
		text, ok := m.baseFile(ctx, offer, path)
		return text, ok, offer.remote.err
	}
}

func (m Machine) baseFile(ctx context.Context, offer Offer, path string) (string, bool) {
	remote := offer.remote
	if !m.DryRun {
		text, ok, err := config.ReadBaseFile(ctx, m.Runner, offer.Checkout, offer.BaseBranch, path)
		remote.err = cmp.Or(remote.err, err)
		return text, ok
	}
	known, seen := remote.files[path]
	if !seen {
		text, ok, err := m.client(offer.Repository).File(ctx, offer.BaseBranch, path)
		remote.err = cmp.Or(remote.err, err)
		if ok {
			known = &text
		}
		remote.files[path] = known
	}
	if known == nil {
		return "", false
	}
	return *known, true
}

// signals lists what shows that the repository already has a process.
func (m Machine) signals(ctx context.Context, offer Offer) []string {
	found := []string{}
	for _, path := range []string{"SDLC.md", ".fedor/process.json", "AGENTS.md", "CLAUDE.md", "CONTRIBUTING.md", ".github/CONTRIBUTING.md", ".github/pull_request_template.md", "CODEOWNERS", ".github/CODEOWNERS"} {
		if _, ok := m.baseFile(ctx, offer, path); ok {
			found = append(found, path)
		}
	}
	if offer.CI != nil {
		found = append(found, "the workflow "+offer.CI.Workflow)
	}
	defaults := defaultProcess()
	mapped := mapLabels(defaults.Labels, offer.present)
	for _, name := range sdlc.ConfiguredLabels(mapped) {
		if slices.Contains(offer.present, name) {
			found = append(found, "the label "+name)
		}
	}
	if offer.BaseBranch != defaults.BaseBranch {
		found = append(found, "the base branch "+offer.BaseBranch)
	}
	return found
}

// ready reports a pair that agrees by names and names only what exists.
func (m Machine) notReady(ctx context.Context, offer Offer, workflows []github.Workflow) string {
	sdlcText, hasSDLC := m.baseFile(ctx, offer, "SDLC.md")
	processText, hasProcess := m.baseFile(ctx, offer, ".fedor/process.json")
	switch {
	case !hasProcess:
		return "there is no .fedor/process.json"
	case !hasSDLC:
		return "there is no SDLC.md"
	}
	process, err := config.ParseProcess(processText)
	if err != nil {
		return err.Error()
	}
	if check := sdlc.ScriptCheck(sdlcText, process); check.Status == sdlc.StatusMismatch {
		return check.Sentence
	}
	if halt := sdlc.EvaluateHalt(sdlc.ConfiguredLabels(process.Labels), offer.present, sdlc.LabelsKnown); halt.Halted {
		return "GitHub has no label " + strings.Join(halt.Missing, ", ")
	}
	known := func(workflow github.Workflow) bool { return workflow.Matches(process.CI.Workflow) }
	if process.CI.Enabled && !slices.ContainsFunc(workflows, known) {
		return "GitHub has no workflow " + process.CI.Workflow
	}
	return ""
}

var (
	pullRequestTrigger = regexp.MustCompile(`(?m)^\s*(-\s*)?["']?(on:.*)?pull_request["']?\b`)
	checkName          = regexp.MustCompile(`(?i)test|check|\bci\b|build`)
)

// findCI picks the workflow that checks pull requests. The job names come from
// its last run, because only a job that has run can be waited for.
func (m Machine) findCI(ctx context.Context, client github.Client, offer Offer, workflows []github.Workflow) (*CI, error) {
	var names []string
	texts := map[string]string{}
	for _, workflow := range workflows {
		if text, ok := m.baseFile(ctx, offer, workflow.Path); ok && pullRequestTrigger.MatchString(text) {
			names = append(names, workflow.Name)
			texts[workflow.Name] = text
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	ci := &CI{Workflow: preferred(names)}
	ci.text = texts[ci.Workflow]
	run, err := client.LatestRunID(ctx, ci.Workflow)
	if err != nil || run == 0 {
		return ci, err
	}
	jobs, err := client.JobNames(ctx, run)
	if err != nil || len(jobs) == 0 {
		return ci, err
	}
	ci.Job = preferred(jobs)
	ci.OtherJobs = slices.DeleteFunc(jobs, func(name string) bool { return name == ci.Job })
	return ci, nil
}

func preferred(names []string) string {
	if i := slices.IndexFunc(names, checkName.MatchString); i >= 0 {
		return names[i]
	}
	return names[0]
}

// Refuse records that a person declined every offered configuration.
func (m Machine) Refuse(offer Offer) error {
	return m.remember("refusals.json", offer.Repository, time.Now().UTC().Format(time.RFC3339))
}

// remember stores one answer about a repository for the whole machine.
func (m Machine) remember(file, key, value string) error {
	path := filepath.Join(m.Home.Machine(), file)
	answers := map[string]string{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &answers)
	}
	answers[key] = value
	return writeJSON(path, answers)
}

// Authorization is the recorded minimal choice for one repository.
func (m Machine) Authorization(id string) sdlc.Authorization {
	return cmp.Or(registry.LoadFirstRuns(m.Home)[id], sdlc.AuthAbsent)
}
