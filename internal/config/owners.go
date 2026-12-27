package config

// Owner is the one place a setting may live.
type Owner string

const (
	// OwnerProcess is .fedor/process.json.
	OwnerProcess Owner = "process"
	// OwnerProject is .fedor/project.json.
	OwnerProject Owner = "project"
	// OwnerRepoIngress is .fedor/ingress.json.
	OwnerRepoIngress Owner = "repo-ingress"
	// OwnerService is instance settings/service.json.
	OwnerService Owner = "service"
	// OwnerHarness is instance settings/harness.json.
	OwnerHarness Owner = "harness"
	// OwnerInstanceIngress is instance settings/ingress.json.
	OwnerInstanceIngress Owner = "instance-ingress"
	// OwnerSecrets is instance secrets.env.
	OwnerSecrets Owner = "secrets"
)

// Setting is one key of a settings file and its owner.
type Setting struct {
	Key   string
	Owner Owner
	File  string
	// About says what the setting does. The tables in docs/configuration.md
	// come from it.
	About string
}

// retryKinds may override the default retries.
var retryKinds = []string{"agent-run", "planning", "provision", "prepush", "conflict", "check-failed", "ci-infra", "ci-missing", "ci-unresolved", "source"}

// Catalog lists every setting that the dispatcher reads. A name that is not
// here is an error.
func Catalog() []Setting {
	out := []Setting{
		{"baseBranch", OwnerProcess, "process.json", "Branch that tasks start from and land in"},
		{"startCommand", OwnerProcess, "process.json", "Comment that starts a ticket in a repository without a start label"},
		{"labels.go", OwnerProcess, "process.json", "Starts a ticket"},
		{"labels.planRequired", OwnerProcess, "process.json", "The ticket needs an approved plan first"},
		{"labels.approved", OwnerProcess, "process.json", "The plan is approved"},
		{"labels.land", OwnerProcess, "process.json", "Asks to merge"},
		{"labels.claimed", OwnerProcess, "process.json", "The dispatcher has the ticket"},
		{"labels.plan", OwnerProcess, "process.json", "The plan is being written or waits"},
		{"labels.review", OwnerProcess, "process.json", "The pull request waits"},
		{"labels.needsInput", OwnerProcess, "process.json", "A person has to answer"},
		{"labels.blocked", OwnerProcess, "process.json", "The ticket is not taken"},
		{"ci.enabled", OwnerProcess, "process.json", "Whether the dispatcher waits for checks. Landing needs it"},
		{"ci.workflow", OwnerProcess, "process.json", "Name of the workflow with the checks"},
		{"ci.job", OwnerProcess, "process.json", "Name of the job that has to pass"},
		{"review.enabled", OwnerProcess, "process.json", "A separate review before a pull request is ready"},
		{"landing.method", OwnerProcess, "process.json", "`queue` is the merge queue of the dispatcher, `pull-request` an ordinary merge on GitHub"},
		{"landing.mode", OwnerProcess, "process.json", "`command` waits for a person, `auto` lands within the limits of `ship`"},
		{"ship.uiPathPrefixes", OwnerProcess, "process.json", "A change here waits for a person"},
		{"ship.forbiddenPathPrefixes", OwnerProcess, "process.json", "A change here waits for a person"},
		{"ship.forbiddenPathExact", OwnerProcess, "process.json", "A change of one of these files waits for a person"},
		{"ship.forbiddenPathSubstrings", OwnerProcess, "process.json", "A change of a path with one of these texts waits for a person"},
		{"ship.testPathPrefixes", OwnerProcess, "process.json", "A change without a file here waits for a person"},
		{"ship.dependencyFiles", OwnerProcess, "process.json", "A change of one of these files waits for a person"},
		{"ship.dependabotLockfileOnly", OwnerProcess, "process.json", "A Dependabot update lands by itself only when `dependencyFiles` are lock files"},
		{"minVersion", OwnerProcess, "process.json", "Lowest release of the dispatcher that may take tickets here"},
		{"baseBranchRules.protected", OwnerProcess, "process.json", "The base branch is protected"},
		{"baseBranchRules.pushRestricted", OwnerProcess, "process.json", "Only some accounts may push to it"},
		{"baseBranchRules.requiredChecks", OwnerProcess, "process.json", "Checks that GitHub requires"},
		{"baseBranchRules.requiredApprovals", OwnerProcess, "process.json", "Approvals that GitHub requires"},
		{"baseBranchRules.codeOwnerReview", OwnerProcess, "process.json", "A code owner has to approve"},
		{"baseBranchRules.nativeMergeQueue", OwnerProcess, "process.json", "The merge queue of GitHub is required"},
		{"baseBranchRules.linearHistory", OwnerProcess, "process.json", "Merge commits are not allowed"},
		{"baseBranchRules.mergeMethods", OwnerProcess, "process.json", "Ways to merge that are allowed"},
		{"baseBranchRules.pushEnvironment", OwnerProcess, "process.json", "Variables that the hooks of the repository need when the dispatcher pushes"},
		{"provisionCommand", OwnerProject, "project.json", "Prepares a new worktree"},
		{"formatCommand", OwnerProject, "project.json", "Formats the change before it is published"},
		{"prepushCommand", OwnerProject, "project.json", "Has to succeed before a push"},
		{"agentsFiles", OwnerProject, "project.json", "Instructions that the agent gets in the prompt"},
		{"sentry.host", OwnerRepoIngress, "ingress.json", "Address of Sentry"},
		{"sentry.org", OwnerRepoIngress, "ingress.json", "Organization. Required"},
		{"sentry.project", OwnerRepoIngress, "ingress.json", "Project. Required"},
		{"sentry.minEvents", OwnerRepoIngress, "ingress.json", "Fewer events give no issue yet"},
		{"sentry.start", OwnerRepoIngress, "ingress.json", "`auto` starts the issue, `manual` waits for a person"},
		{"sentry.noise", OwnerRepoIngress, "ingress.json", "Patterns. A problem whose title or place matches gets no issue"},
		{"grafana.url", OwnerRepoIngress, "ingress.json", "Address of Grafana"},
		{"grafana.app", OwnerRepoIngress, "ingress.json", "Application whose alerts count"},
		{"grafana.project", OwnerRepoIngress, "ingress.json", "Project of the alerts. It may stay empty"},
		{"grafana.infraAlertNames", OwnerRepoIngress, "ingress.json", "Alerts whose issues never start by themselves"},
		{"grafana.appAlertNames", OwnerRepoIngress, "ingress.json", "When it is set, only these alerts may start by themselves"},
		{"grafana.start", OwnerRepoIngress, "ingress.json", "As for `sentry`"},
		{"grafana.noise", OwnerRepoIngress, "ingress.json", "As for `sentry`"},
		{"aikido.repoName", OwnerRepoIngress, "ingress.json", "Name of the repository in Aikido"},
		{"aikido.severities", OwnerRepoIngress, "ingress.json", "Levels that give an issue"},
		{"aikido.start", OwnerRepoIngress, "ingress.json", "As for `sentry`"},
		{"aikido.noise", OwnerRepoIngress, "ingress.json", "As for `sentry`"},
		{"brokenBase.start", OwnerRepoIngress, "ingress.json", "As for `sentry`"},
		{"maxSlots", OwnerService, "service.json", "Tasks that this instance has at once"},
		{"takeLabels", OwnerService, "service.json", "Labels of the tickets that this instance takes"},
		{"ciHoldMs", OwnerService, "service.json", "How long a push may stay without a run of CI"},
		{"runTimeoutMin", OwnerService, "service.json", "Longest agent session"},
		{"tickIntervalMs", OwnerService, "service.json", "Time between two heartbeats of the dispatcher"},
		{"ingressTickIntervalMs", OwnerService, "service.json", "Time between two heartbeats of the collectors"},
		{"formatTimeoutMs", OwnerService, "service.json", "Longest run of `formatCommand`"},
		{"reviewRounds", OwnerService, "service.json", "How often a blocking review sends the work back before a person decides"},
		{"landingQuietMs", OwnerService, "service.json", "How long a merge without an answer waits before it is looked up as lost"},
		{"ciWatchdogMs", OwnerService, "service.json", "How long a run of CI may go on before it counts as stuck"},
		{"healEveryTicks", OwnerService, "service.json", "Heartbeats between two checks for self-heal. Zero turns it off"},
		{"healStrikes", OwnerService, "service.json", "How often a failure comes back before self-heal starts"},
		{"healCooldownMs", OwnerService, "service.json", "Pause between two self-heal sessions"},
		{"recovery", OwnerService, "service.json", "Runs the recovery skill for stopped tasks"},
		{"processIssues", OwnerService, "service.json", "One issue a day about the largest problem of the process"},
		{"instructionsFile", OwnerService, "service.json", "File with the instructions of the operator, instead of `AGENTS.md` of the instance"},
		{"accessTtlMs", OwnerService, "service.json", "How long an answer about write access is kept"},
		{"retries.default.count", OwnerService, "service.json", "Retries before a person is asked"},
		{"retries.default.firstPauseMin", OwnerService, "service.json", "Pause before the first retry. Each next one is longer"},
		{"retries.default.maxPauseMin", OwnerService, "service.json", "Longest pause, a day at most"},
		{"kind", OwnerHarness, "harness.json", "`cursor-cli`, `claude-code`, `codex`, or `bb`. Cursor is reached only through Cursor CLI"},
		{"command", OwnerHarness, "harness.json", "The program, when it is not the usual one of this kind"},
		{"extraArgs", OwnerHarness, "harness.json", "Arguments that are added to every run"},
		{"model", OwnerHarness, "harness.json", "The model. Empty leaves the choice to the harness"},
		{"reviewKind", OwnerHarness, "harness.json", "The harness of the separate reviewer. Empty means the same one"},
		{"reviewModel", OwnerHarness, "harness.json", "The model of the reviewer"},
		{"strongerModel", OwnerHarness, "harness.json", "The model that self-heal may turn to"},
		{"ghCommand", OwnerHarness, "harness.json", "The `gh` program"},
		{"permissions", OwnerHarness, "harness.json", "`narrow` or `full`. The reviewer is always narrow"},
		{"bb.provider", OwnerHarness, "harness.json", "Provider that BB uses"},
		{"bb.projectId", OwnerHarness, "harness.json", "Project in BB. Empty means the one with this checkout"},
		{"bb.serverUrl", OwnerHarness, "harness.json", "Address of the BB server"},
		{"maxOpen", OwnerInstanceIngress, "ingress.json", "Collected issues that may be open"},
		{"checkEveryMin", OwnerInstanceIngress, "ingress.json", "Minutes between two checks of a source"},
		{"sentry.enabled", OwnerInstanceIngress, "ingress.json", "Whether this instance collects from Sentry"},
		{"grafana.enabled", OwnerInstanceIngress, "ingress.json", "Whether it collects from Grafana"},
		{"aikido.enabled", OwnerInstanceIngress, "ingress.json", "Whether it collects from Aikido"},
		{"brokenBase.enabled", OwnerInstanceIngress, "ingress.json", "Whether it watches the base branch. Needs CI"},
		{"CURSOR_API_KEY", OwnerSecrets, "secrets.env", "Key for Cursor CLI, when it is not logged in"},
	}
	for _, kind := range retryKinds {
		for _, field := range []string{"count", "firstPauseMin", "maxPauseMin"} {
			out = append(out, Setting{"retries." + kind + "." + field, OwnerService, "service.json", "As in `retries.default`, for this kind"})
		}
	}
	return out
}

// keysOf lists the settings of one owner.
func keysOf(owner Owner) []string {
	var out []string
	for _, setting := range Catalog() {
		if setting.Owner == owner {
			out = append(out, setting.Key)
		}
	}
	return out
}

// OwnerOf returns the owner of key, if the catalog names it.
func OwnerOf(key string) (Owner, bool) {
	for _, setting := range Catalog() {
		if setting.Key == key {
			return setting.Owner, true
		}
	}
	return "", false
}

func fileOwner(file string, instance bool) Owner {
	switch file {
	case "process.json":
		return OwnerProcess
	case "project.json":
		return OwnerProject
	case "ingress.json":
		if instance {
			return OwnerInstanceIngress
		}
		return OwnerRepoIngress
	case "service.json":
		return OwnerService
	case "harness.json":
		return OwnerHarness
	default:
		return ""
	}
}
