package landing

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/rules"
)

// Obstacle is a setting or a rule that keeps ready work from landing.
type Obstacle struct {
	Name   string
	Detail string
	Fix    string
}

// Obstacles compares the landing settings with the rules of the base branch
// and with the text of the workflow that the dispatcher waits for. An unread
// workflow is empty and gives no finding.
func Obstacles(process config.Process, report rules.Report, workflow string) []Obstacle {
	if !process.CI.Enabled {
		return nil
	}
	base := process.BaseBranch
	queue := process.Landing.Method == "queue"
	native := report.Rule("nativeMergeQueue")
	var out []Obstacle
	add := func(found bool, name, detail, fix string) {
		if found {
			out = append(out, Obstacle{name, detail, fix})
		}
	}
	add(report.On("nativeMergeQueue"), "native-queue", base+" needs GitHub's own merge queue, so Fedor merges nothing there", "Merge ready pull requests on GitHub")
	add(native.State == rules.StateUnknown, "native-queue", "it is unknown whether "+base+" needs GitHub's own merge queue, so Fedor merges nothing there", "Name nativeMergeQueue in SDLC.md or grant read access")
	add(queue && report.On("pushRestricted"), "push", base+" accepts no direct push, and landing.method queue needs one", "Set landing.method to pull-request in .fedor/process.json")
	add(!queue && MergeMethod(report.Names("mergeMethods"), report.On("linearHistory")) == "", "merge-method", "no merge method of the repository fits the rules of "+base, "Allow squash or rebase in the settings of the repository")
	need := report.Number("requiredApprovals")
	add(need > 0, "approvals", fmt.Sprintf("%s needs %d approvals, and the gh account cannot approve its own pull requests", base, need), "Have another person approve before /land")
	add(skipsDrafts.MatchString(workflow), "drafts", "the workflow "+process.CI.Workflow+" looks at drafts; Fedor makes a pull request ready only after its checks pass on the draft", "Let the job "+process.CI.Job+" run on drafts")
	add(queue && workflow != "" && !runsOnQueue(workflow), "queue-ci", "the workflow "+process.CI.Workflow+" does not run on pushes to "+Branch+", so nothing passes the merge queue", "Add "+Branch+" to on.push.branches of the workflow")
	return out
}

var (
	skipsDrafts = regexp.MustCompile(`pull_request\.draft`)
	pushTrigger = regexp.MustCompile(`^(\s*)["']?push["']?:`)
	inlinePush  = regexp.MustCompile(`(?m)^["']?on["']?:.*\bpush\b`)
)

// runsOnQueue reads the push trigger of a workflow. Without a list of branches
// it runs on every branch.
func runsOnQueue(workflow string) bool {
	if inlinePush.MatchString(workflow) {
		return true
	}
	indent, found := 0, false
	var block []string
	for line := range strings.Lines(workflow) {
		depth := len(line) - len(strings.TrimLeft(line, " \t"))
		switch m := pushTrigger.FindStringSubmatch(line); {
		case m != nil && !found:
			indent, found = depth, true
		case found && strings.TrimSpace(line) != "" && depth <= indent:
			return branchesAllow(block)
		case found:
			block = append(block, line)
		}
	}
	return found && branchesAllow(block)
}

func branchesAllow(block []string) bool {
	text := strings.Join(block, "")
	return !strings.Contains(text, "branches:") || hasAny(text, Branch, "'*'", `"*"`, "**")
}
