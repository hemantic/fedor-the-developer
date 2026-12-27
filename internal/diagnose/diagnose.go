package diagnose

// Diagnosis is the CI cause used for retry routing.
type Diagnosis string

const (
	// DiagnosisMissing means the intended run is absent or stalled.
	DiagnosisMissing Diagnosis = "missing"
	// DiagnosisInfra means provider evidence confirmed an infrastructure failure.
	DiagnosisInfra Diagnosis = "infra"
	// DiagnosisBaseBroken means a comparable base run failed the same way.
	DiagnosisBaseBroken Diagnosis = "baseBroken"
	// DiagnosisCandidate means the comparable base passed and the candidate failed.
	DiagnosisCandidate Diagnosis = "candidate"
	// DiagnosisUnresolved means evidence is incomplete.
	DiagnosisUnresolved Diagnosis = "unresolved"
	// DiagnosisGreen means the relevant checks of the current candidate passed.
	DiagnosisGreen Diagnosis = "green"
	// DiagnosisUnknown means GitHub could not be reached. Nothing is decided.
	DiagnosisUnknown Diagnosis = "unknown"
)

// Run is one recorded CI execution.
type Run struct {
	SHA           string
	BaseSHA       string
	Workflow      string
	Event         string
	RunID         int
	AttemptID     int
	Conclusion    string
	FailedChecks  []string
	InfraEvidence bool
	CancelReason  string
	Stale         bool
}

// Input is the evidence for one candidate.
type Input struct {
	GitHubOK     bool
	CandidateSHA string
	Workflow     string
	Candidate    []Run
	Base         []Run
}

// Decide uses only runs of the current candidate SHA and the configured
// workflow. Unreachable GitHub is unknown.
func Decide(in Input) Diagnosis {
	if !in.GitHubOK {
		return DiagnosisUnknown
	}
	run, ok := currentRun(in)
	if !ok {
		return DiagnosisMissing
	}
	if Unfinished(run) {
		return DiagnosisMissing
	}
	if run.Conclusion == "success" {
		return DiagnosisGreen
	}
	if run.Conclusion == "cancelled" {
		return cancelled(run)
	}
	if run.InfraEvidence {
		return DiagnosisInfra
	}
	return compareBase(run, in)
}

// Unfinished reports whether the run has no result yet.
func Unfinished(run Run) bool {
	switch run.Conclusion {
	case "", "pending", "in_progress", "queued", "requested", "waiting":
		return true
	default:
		return false
	}
}

func currentRun(in Input) (Run, bool) {
	for _, run := range in.Candidate {
		if run.Stale {
			continue
		}
		if run.SHA == in.CandidateSHA && run.Workflow == in.Workflow {
			return run, true
		}
	}
	return Run{}, false
}

func cancelled(run Run) Diagnosis {
	if run.InfraEvidence {
		return DiagnosisInfra
	}
	return DiagnosisUnresolved
}

func compareBase(run Run, in Input) Diagnosis {
	base, ok := comparableBase(run, in)
	if !ok {
		return DiagnosisUnresolved
	}
	if base.Conclusion == "success" {
		return DiagnosisCandidate
	}
	if base.Conclusion == "failure" && sameChecks(run.FailedChecks, base.FailedChecks) {
		return DiagnosisBaseBroken
	}
	return DiagnosisUnresolved
}

func comparableBase(run Run, in Input) (Run, bool) {
	for _, base := range in.Base {
		if base.Stale {
			continue
		}
		if base.SHA == run.BaseSHA && base.Workflow == in.Workflow {
			return base, true
		}
	}
	return Run{}, false
}

func sameChecks(a, b []string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	have := map[string]int{}
	for _, name := range a {
		have[name]++
	}
	for _, name := range b {
		if have[name] == 0 {
			return false
		}
		have[name]--
	}
	return true
}

// GreenForHead reports whether green checks belong to the current head.
func GreenForHead(run Run, head string) bool {
	return !run.Stale && run.SHA == head && run.Conclusion == "success"
}
