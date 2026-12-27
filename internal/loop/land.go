package loop

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/rules"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// CIOffAnswer is what a request to merge gets while CI is off.
const CIOffAnswer = "CI is off in this repository, so Fedor merges nothing. Merge the pull request on GitHub, and the task completes by itself."

// landTries is how often the queue and GitHub may send a task back before a
// person decides.
const landTries = 3

// FindTask resolves the number of a ticket or of its pull request.
func FindTask(slots registry.File, number int) (string, bool) {
	for key, item := range slots.Slots {
		if item.Issue == number || item.PR == number {
			return key, true
		}
	}
	return "", false
}

// SetLand records or withdraws the request to merge one task.
func SetLand(dir StatePaths, number int, on bool) (registry.Slot, error) {
	hold, err := lock.Shared(dir.StateLock())
	if err != nil {
		return registry.Slot{}, err
	}
	defer func() { _ = hold.Close() }()
	slots, err := registry.LoadSlots(dir.Slots())
	if err != nil {
		return registry.Slot{}, err
	}
	key, ok := FindTask(slots, number)
	if !ok {
		return registry.Slot{}, ferr.New(ferr.KindNotFound, fmt.Sprintf("%d is not a task of this instance or its pull request", number))
	}
	item := slots.Slots[key]
	if on {
		item = requestLand(item)
	} else {
		item.Land, item.LandLabel = false, false
	}
	slots.Slots[key] = item
	return item, registry.SaveSlots(dir.Slots(), slots)
}

// requestLand puts a request in force and lets a stopped merge go on.
func requestLand(item registry.Slot) registry.Slot {
	item.Land = true
	item.LandStop = false
	item.LandNotices = nil
	return item
}

// syncLand keeps the request and the land label in step. The label may stand
// on the ticket or on its pull request.
func (s *Service) syncLand(ctx context.Context, in stepInput, item registry.Slot, issue github.Issue, pull safety.Pull) registry.Slot {
	if in.noLabels || in.halt.Halted {
		return item
	}
	label := in.layers.Process.Labels.Land
	number := 0
	switch {
	case github.HasLabel(issue.Labels, label):
		number = item.Issue
	case github.HasLabel(pull.Labels, label):
		number = pull.Number
	}
	switch {
	case number == 0 && item.LandLabel:
		return s.landLabelRemoved(ctx, in, item, pull)
	case number == 0 && item.Land:
		if err := in.client.AddLabel(ctx, item.Issue, label); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: label %s was not set: %v", item.Issue, label, err))
			return item
		}
		item.LandLabel = true
	case number != 0 && !item.LandLabel:
		if s.labelVerdict(ctx, in, number, label) == safety.VerdictApply {
			item = requestLand(item)
			item.LandLabel = true
		}
	}
	return item
}

// landLabelRemoved withdraws the request when a person with write access
// removed the label. Triage access alone can remove labels too.
func (s *Service) landLabelRemoved(ctx context.Context, in stepInput, item registry.Slot, pull safety.Pull) registry.Slot {
	events, err := in.client.Events(ctx, item.Issue)
	if err != nil {
		return item
	}
	if pull.Number > 0 {
		more, err := in.client.Events(ctx, pull.Number)
		if err != nil {
			return item
		}
		events = append(events, more...)
	}
	slices.SortStableFunc(events, func(a, b access.Event) int { return a.At.Compare(b.At) })
	switch s.writer(ctx, in, access.LastLabelRemover(events, in.layers.Process.Labels.Land)) {
	case safety.VerdictApply:
		item.Land, item.LandLabel = false, false
	case safety.VerdictIgnore:
		// The next look puts the label back.
		item.LandLabel = false
	case safety.VerdictWait:
	}
	return item
}

// awaitLand moves a ready task towards the base branch when it was asked for,
// or when the repository lands by itself.
func (s *Service) awaitLand(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !in.githubOK || !in.baseRead || in.halt.Halted || item.LandStop || item.PR == 0 {
		return item
	}
	// Landing is a phase of its own, so it runs under the active process.
	in.layers.Process = processFor(in.policy, in.policy.Active.ID, in.layers.Process)
	if !s.landAsked(in, item) {
		return item
	}
	if !in.layers.Process.CI.Enabled {
		return s.landWaits(ctx, in, item, CIOffAnswer)
	}
	item, ok := s.admit(ctx, in, item)
	if !ok {
		return item
	}
	item = enterPhase(in, item, phaseLanding)
	item.Wait = retry.WaitLanding
	item.LandSince = s.now()
	item.Reason = "waits for its turn to merge"
	return item
}

func (s *Service) landAsked(in stepInput, item registry.Slot) bool {
	return item.Land || in.layers.Process.Landing.Mode == "auto"
}

// awaitTurn keeps a task in the landing path while it is asked for.
func (s *Service) awaitTurn(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if s.landAsked(in, item) {
		if gone := s.landerGone(in); gone != "" {
			return s.landStopped(ctx, in, item, "Nobody merges now", gone+" Start that instance again, or give the role to another one with `fedor tune --roles landing`.")
		}
		return item
	}
	return backToReview(item, "the pull request is ready for review")
}

func backToReview(item registry.Slot, reason string) registry.Slot {
	item.Phase = phaseReview
	item.Wait = retry.WaitPerson
	item.Reason = reason
	return item
}

// landWaits says once why the merge does not happen yet.
func (s *Service) landWaits(ctx context.Context, in stepInput, item registry.Slot, reason string) registry.Slot {
	if item.Holder != "" {
		return giveBack(item, claims.ReturnWaits, "", reason)
	}
	item = backToReview(item, reason)
	if !slices.Contains(item.LandNotices, reason) {
		item.LandNotices = append(item.LandNotices, reason)
		s.comment(ctx, in, item.Issue, "The merge waits. "+reason)
	}
	return item
}

// landStopped gives the decision to a person. The merge goes on after /land.
func (s *Service) landStopped(ctx context.Context, in stepInput, item registry.Slot, title, detail string) registry.Slot {
	if item.Holder != "" {
		return giveBack(item, claims.ReturnStopped, title, detail)
	}
	item = backToReview(item, title)
	item.LandStop = true
	item.MergeSent, item.Candidate = time.Time{}, ""
	return s.askPerson(ctx, in, item, in.layers.Process.Labels.NeedsInput, title, detail+"\n\nComment `/land` to try the merge again.")
}

// landCheck looks at one condition of landing. An empty reason lets the task
// pass. known is false when GitHub did not answer, and nothing is decided.
type landCheck func(ctx context.Context, in stepInput, item registry.Slot, view github.PullState) (reason string, known bool)

// admit checks one task at this moment. When it does not pass, the returned
// slot already waits for what is missing.
func (s *Service) admit(ctx context.Context, in stepInput, item registry.Slot) (registry.Slot, bool) {
	view, err := in.client.PullState(ctx, item.PR)
	if err != nil || view.State != "OPEN" {
		return item, false
	}
	if view.Head != item.HeadSHA {
		return s.adoptHead(in, item, view.Head), false
	}
	if in.layers.Process.Review.Enabled && item.Reviewed != view.Head && item.ReviewBlocked != view.Head {
		if item.Holder != "" {
			return giveBack(item, claims.ReturnAgain, "", ""), false
		}
		return s.beginReview(ctx, in, item), false
	}
	for _, check := range []landCheck{s.checkPull, s.checkGate, s.checkReviews, s.checkRules, s.checkRequired, s.checkBase} {
		reason, known := check(ctx, in, item, view)
		if !known {
			return item, false
		}
		if reason != "" {
			return s.landWaits(ctx, in, item, reason), false
		}
	}
	return s.admitChecked(ctx, in, item, view)
}

// admitChecked looks at the evidence for the exact head and at conflicts with
// the base branch.
func (s *Service) admitChecked(ctx context.Context, in stepInput, item registry.Slot, view github.PullState) (registry.Slot, bool) {
	ordinary := in.layers.Process.Landing.Method == "pull-request"
	switch {
	case view.Merge == github.MergeDirty, ordinary && view.Merge == github.MergeBehind:
		return s.refreshHead(ctx, in, item), false
	case ordinary && view.Merge == github.MergeBlocked:
		return s.landWaits(ctx, in, item, "GitHub blocks the merge: a required check or review of `"+view.Base+"` is missing."), false
	case ordinary && view.Merge == github.MergeUnknown:
		return item, false
	}
	seen := s.observeCI(ctx, in, item, view.Head)
	switch {
	case seen.diagnosis == diagnose.DiagnosisGreen:
		return item, true
	case seen.diagnosis == diagnose.DiagnosisUnknown && !seen.waiting:
		return item, false
	}
	if item.Holder != "" {
		return giveBack(item, claims.ReturnAgain, "", ""), false
	}
	return s.awaitChecks(in, item), false
}

// awaitChecks sends the head through CI under the process of the landing.
func (s *Service) awaitChecks(in stepInput, item registry.Slot) registry.Slot {
	item = enterPhase(in, item, phaseImplement)
	item.Wait = retry.WaitCI
	item.CISince = s.now()
	item.Reason = ""
	return item
}

// adoptHead takes commits that a person pushed. They pass every check again.
func (s *Service) adoptHead(in stepInput, item registry.Slot, head string) registry.Slot {
	if item.Holder != "" {
		return giveBack(item, claims.ReturnAgain, "", "")
	}
	item.HeadSHA, item.BaseSHA, item.CIRunID = head, "", 0
	return s.awaitChecks(in, item)
}

// refreshHead brings the base branch into the task. A conflict goes to its
// agent, and a clean result passes the checks again.
func (s *Service) refreshHead(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if item.Holder != "" {
		return giveBack(item, claims.ReturnConflict, "", "")
	}
	if item.Update {
		return s.updateStopped(ctx, in, item, "The update does not fit the base branch", "It conflicts with `"+in.layers.Process.BaseBranch+"` or has to be brought up to date with it.")
	}
	next, changed := s.updateFromBase(ctx, in, item)
	if !changed {
		return item
	}
	next.Policy = in.policy.Active.ID
	next.Phase = phaseImplement
	return next
}

func (s *Service) checkPull(_ context.Context, in stepInput, item registry.Slot, view github.PullState) (string, bool) {
	base := in.layers.Process.BaseBranch
	switch {
	case view.Fork:
		return "The pull request comes from a fork. A person merges it.", true
	case view.Draft:
		return "The pull request is a draft. Mark it ready for review on GitHub.", true
	case view.Base != base:
		return "The pull request goes to `" + view.Base + "`, and the process lands on `" + base + "`. Fedor does not change that by itself.", true
	case in.layers.Process.Review.Enabled && item.ReviewBlocked == view.Head:
		return "The review of this revision has blocking findings.", true
	default:
		return "", true
	}
}

// checkGate limits what lands without a request.
func (s *Service) checkGate(ctx context.Context, in stepInput, item registry.Slot, view github.PullState) (string, bool) {
	if item.Land || item.Holder != "" {
		// The owner has looked at the files of this exact head.
		return "", true
	}
	names, err := git(ctx, s.Runner, s.readable(ctx, item), "-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", remoteBase(view.Base)+"..."+view.Head)
	if err != nil {
		return "", false
	}
	gate := landing.Gate
	if item.Update {
		gate = landing.GateUpdate
	}
	reasons := gate(in.layers.Process.Ship, strings.Split(names, "\n"))
	if len(reasons) == 0 {
		return "", true
	}
	return "This change does not land by itself: " + strings.Join(reasons, "; ") + ". Comment `/land` to merge it.", true
}

func (s *Service) checkReviews(ctx context.Context, in stepInput, item registry.Slot, view github.PullState) (string, bool) {
	reviews, err := in.client.Reviews(ctx, item.PR)
	if err != nil {
		return "", false
	}
	report, err := rules.Load(s.Dir.BranchRules())
	if err != nil {
		return "", false
	}
	approvals := 0
	verdicts := landing.Verdicts(reviews)
	for _, author := range slices.Sorted(maps.Keys(verdicts)) {
		switch s.writer(ctx, in, author) {
		case safety.VerdictWait:
			return "", false
		case safety.VerdictIgnore:
			continue
		case safety.VerdictApply:
		}
		review := verdicts[author]
		if review.State == github.ReviewChanges {
			return "@" + author + " asked for changes. The merge goes on after a new review from them or after they dismiss it.", true
		}
		if review.State == github.ReviewApproved && review.Head == view.Head {
			approvals++
		}
	}
	return missingApproval(report, view, approvals), true
}

func missingApproval(report rules.Report, view github.PullState, approvals int) string {
	switch need := report.Number("requiredApprovals"); {
	case approvals < need:
		return fmt.Sprintf("This revision has %d of %d required approvals.", approvals, need)
	case view.Decision == github.ReviewChanges:
		return "GitHub shows requested changes."
	case view.Decision == github.ReviewRequired:
		return "GitHub still needs an approval, for example from a code owner."
	case report.On("codeOwnerReview") && view.Decision != github.ReviewApproved:
		return "The process needs a review from a code owner, and GitHub does not ask for one, so Fedor cannot see it. Turn the rule on in GitHub, or merge by hand."
	default:
		return ""
	}
}

func (s *Service) checkRules(ctx context.Context, in stepInput, _ registry.Slot, view github.PullState) (string, bool) {
	report, err := rules.Load(s.Dir.BranchRules())
	if err != nil {
		return "", false
	}
	saved := report.Rule("nativeMergeQueue")
	named := saved.Source == rules.SourceSDLC
	now := rules.RequiresQueue(ctx, s.Runner, in.client.GH, s.Owner, s.Repo, view.Base)
	base := "`" + view.Base + "`"
	switch {
	case now == rules.StateKnown, named && report.On("nativeMergeQueue"):
		return base + " needs GitHub's own merge queue, which Fedor does not support. Merge through GitHub, and the task completes by itself.", true
	case !named && (now == rules.StateUnknown || saved.State == rules.StateUnknown):
		return "Fedor cannot see whether " + base + " needs GitHub's own merge queue, so it merges nothing. Run `fedor tune check` for the details.", true
	}
	process := in.layers.Process
	switch {
	case process.Landing.Method == "queue" && report.On("pushRestricted"):
		return base + " accepts no direct push, and the merge queue needs one. Set `landing.method` to `pull-request` in `.fedor/process.json`.", true
	case process.Landing.Method == "pull-request" && mergeMethod(report) == "":
		return "No merge method of the repository fits the rules of " + base + ".", true
	default:
		return "", true
	}
}

func mergeMethod(report rules.Report) string {
	return landing.MergeMethod(report.Names("mergeMethods"), report.On("linearHistory"))
}

// checkRequired waits for the required checks that the configured CI job does
// not cover.
func (s *Service) checkRequired(ctx context.Context, in stepInput, _ registry.Slot, view github.PullState) (string, bool) {
	missing, err := s.missingChecks(ctx, in, view.Head)
	if err != nil {
		return "", false
	}
	if len(missing) == 0 {
		return "", true
	}
	return "These required checks have not passed on this revision: " + strings.Join(missing, ", ") + ".", true
}

func (s *Service) missingChecks(ctx context.Context, in stepInput, sha string) ([]string, error) {
	report, err := rules.Load(s.Dir.BranchRules())
	if err != nil {
		return nil, err
	}
	names := slices.DeleteFunc(report.Names("requiredChecks"), func(name string) bool { return name == in.layers.Process.CI.Job })
	if len(names) == 0 {
		return nil, nil
	}
	passed, err := in.client.PassedChecks(ctx, sha)
	return slices.DeleteFunc(names, func(name string) bool { return passed[name] }), err
}

// checkBase waits while the checks of the base branch are red. Other work goes
// on.
func (s *Service) checkBase(ctx context.Context, in stepInput, _ registry.Slot, view github.PullState) (string, bool) {
	ci := in.layers.Process.CI
	runs, err := in.client.BranchRuns(ctx, view.Base, ci.Workflow)
	if err != nil {
		return "", false
	}
	for _, run := range runs {
		if diagnose.Unfinished(run) {
			continue
		}
		run, err = readJobs(ctx, in.client, ci, run)
		if err != nil {
			return "", false
		}
		if run.Conclusion == "failure" && !run.InfraEvidence {
			return "The checks of `" + view.Base + "` fail: " + strings.Join(run.FailedChecks, ", ") + ". The merge goes on when they pass there.", true
		}
		return "", true
	}
	return "", true
}

// stepLanding merges what waits for its turn.
func (s *Service) stepLanding(ctx context.Context, in stepInput, slots *registry.File) (bool, error) {
	queue, damaged, err := landing.Load(s.Dir.Queue())
	if err != nil || !in.githubOK || !in.baseRead || in.halt.Halted {
		return damaged, err
	}
	holds := in.holds(claims.RoleLanding, s.me())
	switch {
	case holds || queue.Batch != nil && queue.Batch.State == landing.Pushing:
		// A push that was sent is followed to its end even without the role.
	case queue.Batch == nil:
		return damaged, nil
	default:
		// Another instance took the role over.
		return damaged, landing.Save(s.Dir.Queue(), landing.Queue{})
	}
	s.openLane(ctx, in, &queue, slots)
	defer s.closeLane(ctx, in, slots)
	if !holds {
		return damaged, s.stepQueue(ctx, in, &queue, slots)
	}
	if err := s.mergePulls(ctx, in, slots); err != nil {
		return damaged, err
	}
	return damaged, s.stepQueue(ctx, in, &queue, slots)
}

// mergePulls merges the tasks that land through GitHub's ordinary merge.
func (s *Service) mergePulls(ctx context.Context, in stepInput, slots *registry.File) error {
	for _, key := range slices.Sorted(maps.Keys(slots.Slots)) {
		item := slots.Slots[key]
		mine := in
		mine.layers.Process = processFor(in.policy, item.Policy, in.layers.Process)
		if item.Wait != retry.WaitLanding || !item.MergeSent.IsZero() || mine.layers.Process.Landing.Method != "pull-request" {
			continue
		}
		if err := s.mergePull(ctx, mine, slots, key); err != nil {
			return err
		}
	}
	return nil
}

// mergePull asks GitHub for an ordinary merge of the checked head. The request
// is saved first, so a lost answer is never followed by a second merge.
func (s *Service) mergePull(ctx context.Context, in stepInput, slots *registry.File, key string) error {
	item, ok := s.admit(ctx, in, slots.Slots[key])
	slots.Slots[key] = item
	report, err := rules.Load(s.Dir.BranchRules())
	if !ok || err != nil {
		return err
	}
	if err := s.reserve(ctx, in, slots, []int{item.Issue}, item.HeadSHA); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: the merge was not sent: %v", item.Issue, err))
		return nil
	}
	item.MergeSent = s.now()
	slots.Slots[key] = item
	if err := s.saveState(*slots, *in.retries); err != nil {
		return err
	}
	err = in.client.MergePull(ctx, item.PR, item.HeadSHA, mergeMethod(report))
	answer := landing.ReadMerge(err)
	s.settleLand(ctx, in, []int{item.Issue}, s.me(), answer)
	switch answer {
	case landing.Done:
		s.wakeUp()
	case landing.Moved:
		item = s.mergeMoved(ctx, in, item, err.Error())
	case landing.Refused:
		item = s.landStopped(ctx, in, item, "GitHub refused the merge", err.Error()+"\n\nA rule of `"+in.layers.Process.BaseBranch+"` that Fedor did not know may be the cause. Run `fedor tune check`, and bring `SDLC.md` or the rule in line.")
	case landing.Uncertain:
		s.writeLog(fmt.Sprintf("issue %d: the merge has no clear answer: %v", item.Issue, err))
	}
	slots.Slots[key] = item
	return nil
}

// mergeMoved tries a merge again that GitHub did not take, a few times.
func (s *Service) mergeMoved(ctx context.Context, in stepInput, item registry.Slot, reason string) registry.Slot {
	if item.Holder != "" {
		return giveBack(item, claims.ReturnMoved, "", reason)
	}
	item.MergeSent = time.Time{}
	item.QueueFails++
	item = backToReview(item, "the merge is tried again: "+reason)
	if item.QueueFails >= landTries {
		item.QueueFails = 0
		item = s.landStopped(ctx, in, item, "GitHub did not merge the pull request", reason)
	}
	return item
}

// resolveMerge finds out what became of a merge or a push. Until GitHub shows
// it, nothing else happens to the task.
func (s *Service) resolveMerge(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	if !in.githubOK || !in.baseRead {
		return item
	}
	pulls, err := s.pullsOf(ctx, in, item)
	if err != nil {
		return item
	}
	if merged, ok := safety.MergedPull(pulls, item.Attempt); ok {
		return s.completeMerged(ctx, in, item, merged)
	}
	quiet := time.Duration(in.layers.Service.LandingQuietMs) * time.Millisecond
	if s.beingLanded(in, item) || s.jobs.busy(queueJob) || s.now().Sub(item.MergeSent) < quiet {
		return item
	}
	if item.Candidate == "" {
		item.MergeSent = time.Time{}
		return item
	}
	base := remoteBase(in.layers.Process.BaseBranch)
	if _, err := git(ctx, s.Runner, s.Checkout, "merge-base", "--is-ancestor", item.Candidate, base); err != nil {
		item.MergeSent, item.Candidate = time.Time{}, ""
		return item
	}
	if err := in.client.ClosePull(ctx, item.PR); err != nil {
		s.writeLog(fmt.Sprintf("issue %d: pull request %d was not closed: %v", item.Issue, item.PR, err))
		return item
	}
	s.comment(ctx, in, item.Issue, fmt.Sprintf("The change is in `%s` as %s. GitHub did not mark pull request %d as merged, so Fedor closed it.", in.layers.Process.BaseBranch, short(item.Candidate), item.PR))
	return s.completeMerged(ctx, in, item, safety.Pull{Number: item.PR})
}

// pushEnvironment is what the hooks of the repository expect when the
// dispatcher pushes the base branch or the candidate.
func pushEnvironment(process config.Process) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(process.BaseBranchRules.PushEnvironment)) {
		out = append(out, name+"="+process.BaseBranchRules.PushEnvironment[name])
	}
	return out
}

func byRequest(a, b registry.Slot) int {
	return cmp.Or(a.LandSince.Compare(b.LandSince), cmp.Compare(a.Issue, b.Issue))
}
