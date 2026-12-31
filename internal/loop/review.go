package loop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

// reviewPrefix starts the name of a worktree that a reviewer reads. Branches
// of tasks start with a number.
const reviewPrefix = "review-"

// finding is one remark of the reviewer.
type finding struct {
	Blocking bool   `json:"blocking"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
}

const reviewTask = `You are the reviewer of GitHub issue #%d. Read the change and report what is
wrong. Do not fix anything: do not edit files, do not commit, do not push, and
do not comment on GitHub. This worktree is thrown away after you stop.

The change is the commit %s. See it with:
git diff %s...HEAD

Look for behaviour that differs from the approved text, for bugs, lost data,
security problems, and missing tests. Read the code around the change.

When you stop, write .dispatch/review.json in this worktree:

{"findings": [{"blocking": true, "path": "file", "line": 12, "text": "What is wrong and how it shows"}]}

A finding is blocking when the change must not be merged with it. Without
problems, write {"findings": []}. Without this file the review counts as failed.`

func (s *Service) reviewTree(issue int) string {
	return filepath.Join(s.Dir.Worktrees(), reviewPrefix+registry.Key(issue))
}

// sessionDir is where the session of a task runs.
func (s *Service) sessionDir(item registry.Slot) string {
	if item.Phase == phaseCheck {
		return s.reviewTree(item.Issue)
	}
	return item.Worktree
}

// afterChecks moves a head with green checks to the separate review, or makes
// it ready.
func (s *Service) afterChecks(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	next := in
	next.layers.Process = processFor(in.policy, in.policy.Active.ID, in.layers.Process)
	if next.layers.Process.Review.Enabled && item.Reviewed != item.HeadSHA {
		return s.beginReview(ctx, next, item)
	}
	return s.readyForReview(ctx, in, item)
}

func (s *Service) beginReview(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	return s.launch(ctx, in, enterPhase(in, item, phaseCheck))
}

// launchReview starts the reviewer in a worktree of its own, so nothing it
// writes can reach the branch.
func (s *Service) launchReview(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if item.Reviewed == item.HeadSHA {
		return s.readyForReview(ctx, in, item)
	}
	launch := registry.Key(item.Issue)
	if !s.place(in, launch, machine.KindReview) {
		item.Reason = noPlace
		return item
	}
	tree := s.reviewTree(item.Issue)
	_ = fetchBranch(ctx, s.Runner, s.Checkout, item.Branch)
	err := s.detachedTree(ctx, tree, item.HeadSHA)
	if err == nil {
		err = harness.Prepare(tree)
	}
	if err != nil {
		item.Reason = "the review could not start: " + err.Error()
		return s.failKind(ctx, in, item, retry.KindAgentRun, "no review", registry.NextAgent)
	}
	_ = os.Remove(filepath.Join(tree, ".dispatch", "review.json"))
	in.layers.Harness.Permissions = config.PermissionsNarrow
	in.layers.Harness = in.layers.Harness.Reviewer()
	entry := s.newSession(in, item, registry.RoleReview, "")
	s.noteLaunch(item, launchNote{Session: entry})
	session, err := s.startSession(in, launch, harness.Request{Worktree: tree, Prompt: s.reviewPrompt(in, item, tree), Log: entry.Log})
	if err != nil {
		return item
	}
	s.countLaunch(item, phaseReview)
	s.Sessions[item.Issue] = session
	entry.ID = session.Name
	item = recordSession(item, entry)
	item.SessionPID, item.SessionStart, item.SessionSince = session.PID, session.Started, s.now()
	item.Reason = ""
	return s.setPhaseLabel(ctx, in, item, "")
}

// keepReviewLog saves the log of the reviewer next to the other sessions of
// the task, because its worktree goes away.
func (s *Service) keepReviewLog(item registry.Slot, tree string, since time.Time) harness.Report {
	if len(item.Sessions) == 0 {
		return harness.Report{}
	}
	entry := item.Sessions[len(item.Sessions)-1]
	path := filepath.Join(tree, ".dispatch", entry.Log)
	if text, err := readOptional(path); err == nil {
		_ = writeSlotFile(item.Worktree, entry.Log, text)
	}
	report := harness.ReadReport(config.Harness{Kind: entry.Kind}, path)
	s.countRun(item, since, entry, report)
	return report
}

func (s *Service) reviewPrompt(in stepInput, item registry.Slot, tree string) string {
	return strings.Join([]string{
		fmt.Sprintf(reviewTask, item.Issue, item.HeadSHA, remoteBase(in.layers.Process.BaseBranch)),
		"The process of the repository:\n" + in.layers.SDLC,
		"The instructions of the repository:\n" + repositoryInstructions(in.layers, tree),
		"Approved title: " + item.Stored.Title + "\n\nApproved text:\n" + approvedTextExcerpt(item.Issue, item.Stored.Body),
	}, "\n\n") + "\n"
}

func readFindings(tree string) ([]finding, error) {
	data, err := os.ReadFile(filepath.Join(tree, ".dispatch", "review.json"))
	if err != nil {
		return nil, err
	}
	var raw struct {
		Findings *[]finding `json:"findings"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	if raw.Findings == nil {
		return nil, errors.New("review.json has no findings")
	}
	return *raw.Findings, nil
}

// afterReview posts the findings. Blocking ones go to the agent of the task, a
// limited number of times.
func (s *Service) afterReview(ctx context.Context, in stepInput, item registry.Slot, since time.Time) registry.Slot {
	tree := s.reviewTree(item.Issue)
	findings, err := readFindings(tree)
	report := s.keepReviewLog(item, tree, since)
	s.dropTree(ctx, tree)
	failed := s.harnessFailed(in, report)
	if item.Inbox != "" {
		return s.launch(ctx, in, enterPhase(in, item, phaseImplement))
	}
	if err != nil {
		if failed {
			return item
		}
		item.Reason = cmp.Or(item.Reason, report.Detail, "the review ended without a result")
		return s.failKind(ctx, in, item, retry.KindAgentRun, "no review", registry.NextAgent)
	}
	text, blocking := findingsText(findings)
	if text != "" {
		if err := in.client.CommentPull(ctx, item.PR, "Review of "+short(item.HeadSHA)+":\n\n"+text); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: the review was not posted: %v", item.Issue, err))
		}
	}
	if !blocking {
		item.Reviewed, item.ReviewRounds = item.HeadSHA, 0
		return s.readyForReview(ctx, in, item)
	}
	item.ReviewBlocked = item.HeadSHA
	item.ReviewRounds++
	if rounds := in.layers.Service.ReviewRounds; item.ReviewRounds >= rounds {
		item.ReviewRounds = 0
		item.Phase = phaseReview
		return s.askPerson(ctx, in, item, in.layers.Process.Labels.NeedsInput, fmt.Sprintf("The review still has blocking findings after %d rounds", rounds), text)
	}
	item = addInbox(item, "A separate review found problems. Fix the blocking ones:\n"+text)
	return s.launch(ctx, in, enterPhase(in, item, phaseImplement))
}

func findingsText(findings []finding) (string, bool) {
	var lines []string
	blocking := false
	for _, item := range findings {
		line := "- "
		if item.Blocking {
			blocking = true
			line += "**Blocking.** "
		}
		if item.Path != "" {
			line += fmt.Sprintf("`%s:%d` ", item.Path, item.Line)
		}
		lines = append(lines, line+strings.TrimSpace(item.Text))
	}
	return strings.Join(lines, "\n"), blocking
}

// dropTree throws a reviewer's worktree away with everything in it.
func (s *Service) dropTree(ctx context.Context, tree string) {
	if _, err := git(ctx, s.Runner, s.Checkout, "worktree", "remove", "--force", tree); err != nil {
		s.writeLog("the worktree " + tree + " was not removed: " + err.Error())
	}
}
