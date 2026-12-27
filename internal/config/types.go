package config

import "cmp"

// Labels maps each role to the repository's label name.
type Labels struct {
	Go           string `json:"go"`
	PlanRequired string `json:"planRequired"`
	Approved     string `json:"approved"`
	Land         string `json:"land"`
	Claimed      string `json:"claimed"`
	Plan         string `json:"plan"`
	Review       string `json:"review"`
	NeedsInput   string `json:"needsInput"`
	Blocked      string `json:"blocked"`
}

// CI is the repository CI block. Off by default.
type CI struct {
	Enabled  bool   `json:"enabled"`
	Workflow string `json:"workflow"`
	Job      string `json:"job"`
}

// Review turns a separate review on or off.
type Review struct {
	Enabled bool `json:"enabled"`
}

// Landing is the compiled landing method and mode.
type Landing struct {
	Method string `json:"method"`
	Mode   string `json:"mode"`
}

// Ship is the compiled path lists that limit automatic landing.
type Ship struct {
	UIPathPrefixes          []string `json:"uiPathPrefixes"`
	ForbiddenPathPrefixes   []string `json:"forbiddenPathPrefixes"`
	ForbiddenPathExact      []string `json:"forbiddenPathExact"`
	ForbiddenPathSubstrings []string `json:"forbiddenPathSubstrings"`
	TestPathPrefixes        []string `json:"testPathPrefixes"`
	DependencyFiles         []string `json:"dependencyFiles"`
	DependabotLockfileOnly  bool     `json:"dependabotLockfileOnly"`
}

// BaseBranchRules are the rules SDLC.md compiled into process.json.
type BaseBranchRules struct {
	Protected         *bool             `json:"protected,omitempty"`
	PushRestricted    *bool             `json:"pushRestricted,omitempty"`
	RequiredChecks    []string          `json:"requiredChecks,omitempty"`
	RequiredApprovals *int              `json:"requiredApprovals,omitempty"`
	CodeOwnerReview   *bool             `json:"codeOwnerReview,omitempty"`
	NativeMergeQueue  *bool             `json:"nativeMergeQueue,omitempty"`
	LinearHistory     *bool             `json:"linearHistory,omitempty"`
	MergeMethods      []string          `json:"mergeMethods,omitempty"`
	PushEnvironment   map[string]string `json:"pushEnvironment,omitempty"`
}

// Process is .fedor/process.json.
type Process struct {
	BaseBranch      string          `json:"baseBranch"`
	StartCommand    string          `json:"startCommand"`
	Labels          Labels          `json:"labels"`
	CI              CI              `json:"ci"`
	Review          Review          `json:"review"`
	Landing         Landing         `json:"landing"`
	Ship            Ship            `json:"ship"`
	BaseBranchRules BaseBranchRules `json:"baseBranchRules"`
	// MinVersion is the lowest release of the dispatcher that may take tickets
	// here.
	MinVersion string `json:"minVersion"`
}

// Project is .fedor/project.json.
type Project struct {
	ProvisionCommand string   `json:"provisionCommand"`
	FormatCommand    string   `json:"formatCommand"`
	PrepushCommand   string   `json:"prepushCommand"`
	AgentsFiles      []string `json:"agentsFiles"`
}

// RepoSentry is repository Sentry scope.
type RepoSentry struct {
	Host      string `json:"host"`
	Org       string `json:"org"`
	Project   string `json:"project"`
	MinEvents int    `json:"minEvents"`
	SourceRules
}

// RepoGrafana is repository Grafana scope.
type RepoGrafana struct {
	URL             string   `json:"url"`
	App             string   `json:"app"`
	Project         string   `json:"project"`
	InfraAlertNames []string `json:"infraAlertNames"`
	AppAlertNames   []string `json:"appAlertNames"`
	SourceRules
}

// RepoAikido is repository Aikido scope.
type RepoAikido struct {
	RepoName   string   `json:"repoName"`
	Severities []string `json:"severities"`
	SourceRules
}

// SourceRules are what every outside system has.
type SourceRules struct {
	// Start is manual, or auto when issues may start without a person.
	Start string `json:"start"`
	// Noise lists patterns of problems that get no issue.
	Noise []string `json:"noise"`
}

// RepoBase says how the issue about a broken base branch starts.
type RepoBase struct {
	Start string `json:"start"`
}

// RepoIngress is .fedor/ingress.json.
type RepoIngress struct {
	Sentry     RepoSentry  `json:"sentry"`
	Grafana    RepoGrafana `json:"grafana"`
	Aikido     RepoAikido  `json:"aikido"`
	BrokenBase RepoBase    `json:"brokenBase"`
}

// RetryOverride is one retry kind. A missing field keeps the default.
type RetryOverride struct {
	Count         *int `json:"count,omitempty"`
	FirstPauseMin *int `json:"firstPauseMin,omitempty"`
	MaxPauseMin   *int `json:"maxPauseMin,omitempty"`
}

// Retries is the instance retry table. Timeouts and retries belong to the
// instance, never to the repository.
type Retries struct {
	Default      RetryOverride `json:"default"`
	AgentRun     RetryOverride `json:"agent-run"`
	Planning     RetryOverride `json:"planning"`
	Provision    RetryOverride `json:"provision"`
	Prepush      RetryOverride `json:"prepush"`
	Conflict     RetryOverride `json:"conflict"`
	CheckFailed  RetryOverride `json:"check-failed"`
	CIInfra      RetryOverride `json:"ci-infra"`
	CIMissing    RetryOverride `json:"ci-missing"`
	CIUnresolved RetryOverride `json:"ci-unresolved"`
	Source       RetryOverride `json:"source"`
}

// Service is instance settings/service.json.
type Service struct {
	MaxSlots int `json:"maxSlots"`
	// TakeLabels are the ticket labels that this instance takes.
	TakeLabels            []string `json:"takeLabels"`
	CIHoldMs              int      `json:"ciHoldMs"`
	RunTimeoutMin         int      `json:"runTimeoutMin"`
	TickIntervalMs        int      `json:"tickIntervalMs"`
	IngressTickIntervalMs int      `json:"ingressTickIntervalMs"`
	FormatTimeoutMs       int      `json:"formatTimeoutMs"`
	ReviewRounds          int      `json:"reviewRounds"`
	LandingQuietMs        int      `json:"landingQuietMs"`
	CIWatchdogMs          int      `json:"ciWatchdogMs"`
	HealEveryTicks        int      `json:"healEveryTicks"`
	HealStrikes           int      `json:"healStrikes"`
	HealCooldownMs        int      `json:"healCooldownMs"`
	// Recovery runs the recovery skill for stopped tasks.
	Recovery bool `json:"recovery"`
	// ProcessIssues opens an issue about the largest problem of the process.
	ProcessIssues    bool    `json:"processIssues"`
	InstructionsFile string  `json:"instructionsFile"`
	AccessTTLMs      int     `json:"accessTtlMs"`
	Retries          Retries `json:"retries"`
}

// BB is the BB harness block.
type BB struct {
	Provider  string `json:"provider"`
	ProjectID string `json:"projectId"`
	ServerURL string `json:"serverUrl"`
}

// HarnessKinds are the supported harnesses.
var HarnessKinds = []string{"cursor-cli", "claude-code", "codex", "bb"}

// Harness is instance settings/harness.json.
type Harness struct {
	Kind        string   `json:"kind"`
	Command     string   `json:"command"`
	ExtraArgs   []string `json:"extraArgs"`
	Model       string   `json:"model"`
	ReviewModel string   `json:"reviewModel"`
	// ReviewKind is the harness of the reviewer. Empty means the same one.
	ReviewKind    string `json:"reviewKind"`
	StrongerModel string `json:"strongerModel"`
	GHCommand     string `json:"ghCommand"`
	Permissions   string `json:"permissions"`
	BB            BB     `json:"bb"`
}

// Reviewer is the harness of the separate review. A program or a model that the
// operator named for the agent does not fit another harness.
func (h Harness) Reviewer() Harness {
	if h.ReviewKind != "" && h.ReviewKind != h.Kind {
		h.Kind, h.Command, h.Model, h.ExtraArgs = h.ReviewKind, "", "", nil
	}
	h.Model = cmp.Or(h.ReviewModel, h.Model)
	return h
}

// CollectorSwitch turns one instance collector on or off.
type CollectorSwitch struct {
	Enabled bool `json:"enabled"`
}

// InstanceIngress is instance settings/ingress.json.
type InstanceIngress struct {
	MaxOpen int `json:"maxOpen"`
	// CheckEveryMin is the time between two checks of one source.
	CheckEveryMin int             `json:"checkEveryMin"`
	Sentry        CollectorSwitch `json:"sentry"`
	Grafana       CollectorSwitch `json:"grafana"`
	Aikido        CollectorSwitch `json:"aikido"`
	BrokenBase    CollectorSwitch `json:"brokenBase"`
}

// Layers is the loaded configuration of one instance and its repository.
type Layers struct {
	SDLC            string
	Process         Process
	Project         Project
	RepoIngress     RepoIngress
	Service         Service
	Harness         Harness
	InstanceIngress InstanceIngress
	// Outdated names settings in .fedor/ that still have an earlier name.
	Outdated []string
}
