package diagnose

import "testing"

func TestDecideUnknownMissingAndGreen(t *testing.T) {
	t.Parallel()

	if Decide(Input{}) != DiagnosisUnknown {
		t.Fatal("unknown")
	}
	in := Input{GitHubOK: true, CandidateSHA: "aaa", Workflow: "CI"}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("missing")
	}
	in.Candidate = []Run{{SHA: "old", Workflow: "CI", Conclusion: "success"}}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("stale sha")
	}
	in.Candidate = []Run{{SHA: "aaa", Workflow: "Other", Conclusion: "success"}}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("other workflow")
	}
	in.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: "pending"}}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("pending")
	}
	in.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: "in_progress"}}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("in progress")
	}
	in.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: ""}}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("empty")
	}
	in.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: "success", Stale: true}}
	if Decide(in) != DiagnosisMissing {
		t.Fatal("stale flag")
	}
	in.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: "success"}}
	if Decide(in) != DiagnosisGreen {
		t.Fatal("green")
	}
}

func TestDecideFailureKinds(t *testing.T) {
	t.Parallel()

	base := Input{GitHubOK: true, CandidateSHA: "aaa", Workflow: "CI"}
	cancel := base
	cancel.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: "cancelled"}}
	if Decide(cancel) != DiagnosisUnresolved {
		t.Fatal("cancel")
	}
	cancel.Candidate[0].InfraEvidence = true
	if Decide(cancel) != DiagnosisInfra {
		t.Fatal("cancel infra")
	}
	infra := base
	infra.Candidate = []Run{{SHA: "aaa", Workflow: "CI", Conclusion: "failure", InfraEvidence: true}}
	if Decide(infra) != DiagnosisInfra {
		t.Fatal("infra")
	}
	unresolved := base
	unresolved.Candidate = []Run{{SHA: "aaa", Workflow: "CI", BaseSHA: "bbb", Conclusion: "failure", FailedChecks: []string{"check"}}}
	if Decide(unresolved) != DiagnosisUnresolved {
		t.Fatal("no base")
	}
	candidate := unresolved
	candidate.Base = []Run{{SHA: "bbb", Workflow: "CI", Conclusion: "success"}}
	if Decide(candidate) != DiagnosisCandidate {
		t.Fatal("candidate")
	}
	broken := unresolved
	broken.Base = []Run{{SHA: "bbb", Workflow: "CI", Conclusion: "failure", FailedChecks: []string{"check"}}}
	if Decide(broken) != DiagnosisBaseBroken {
		t.Fatal("base")
	}
	mismatch := unresolved
	mismatch.Base = []Run{{SHA: "bbb", Workflow: "CI", Conclusion: "failure", FailedChecks: []string{"other"}}}
	if Decide(mismatch) != DiagnosisUnresolved {
		t.Fatal("mismatch")
	}
	staleBase := unresolved
	staleBase.Base = []Run{{SHA: "bbb", Workflow: "CI", Conclusion: "success", Stale: true}}
	if Decide(staleBase) != DiagnosisUnresolved {
		t.Fatal("stale base")
	}
	pendingBase := unresolved
	pendingBase.Base = []Run{{SHA: "bbb", Workflow: "CI", Conclusion: "pending"}}
	if Decide(pendingBase) != DiagnosisUnresolved {
		t.Fatal("pending base")
	}
}

func TestSameChecksAndGreenForHead(t *testing.T) {
	t.Parallel()

	if sameChecks(nil, []string{"a"}) || sameChecks([]string{"a"}, []string{"a", "b"}) {
		t.Fatal("length")
	}
	if !sameChecks([]string{"a", "a"}, []string{"a", "a"}) {
		t.Fatal("dup")
	}
	if sameChecks([]string{"a", "b"}, []string{"a", "a"}) {
		t.Fatal("count")
	}
	if !GreenForHead(Run{SHA: "aaa", Conclusion: "success"}, "aaa") {
		t.Fatal("green head")
	}
	if GreenForHead(Run{SHA: "old", Conclusion: "success"}, "aaa") {
		t.Fatal("old head")
	}
	if GreenForHead(Run{SHA: "aaa", Conclusion: "success", Stale: true}, "aaa") {
		t.Fatal("stale")
	}
}
