package loop

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
)

const (
	// readLimit is how long one look at a source may take.
	readLimit = 15 * time.Minute
	// unseen is how long GitHub may hide an issue that it has just opened.
	unseen = 2 * time.Minute
)

// RunCollectors is the loop of the collectors' service. It shares nothing with
// the dispatcher's loop but files that each of them writes as a whole.
func (s *Service) RunCollectors(ctx context.Context) error {
	s.collects = true
	return s.keepRunning(ctx, s.Dir.IngressHold(), s.Dir.IngressLock(), func() {
		if err := s.Collect(ctx); err != nil && ctx.Err() == nil {
			s.writeLog("collectors: " + err.Error())
		}
	}, func(service config.Service) int { return service.IngressTickIntervalMs })
}

// Collect is one heartbeat of the collectors.
func (s *Service) Collect(ctx context.Context) error {
	state, err := ingress.Load(s.Dir.Ingress())
	if err != nil {
		return err
	}
	in, stopped := s.collectInput(ctx)
	if stopped == "" {
		stopped = s.collect(ctx, in, &state)
	}
	if stopped != "" && stopped != state.Problem {
		s.writeLog("collectors: " + stopped)
	}
	state.Beat, state.Problem = s.now(), cmp.Or(stopped, s.settingsErr)
	return s.saveIngress(state)
}

func (s *Service) saveIngress(state ingress.State) error {
	return ingress.Save(s.Dir.Ingress(), state)
}

// collectInput reads the settings that the dispatcher made active. It says why
// nothing may be collected now.
func (s *Service) collectInput(ctx context.Context) (stepInput, string) {
	policy, err := registry.LoadPolicy(s.Dir.Policy())
	if err != nil {
		return stepInput{}, err.Error()
	}
	if policy.Active.ID == "" {
		return stepInput{}, "the dispatcher has no active process yet"
	}
	base := policy.Process.BaseBranch
	layers, err := s.settings(ctx, base)
	if err != nil {
		return stepInput{}, err.Error()
	}
	layers.Process = policy.Process
	in := stepInput{layers: layers, policy: policy, client: s.gh(layers), noLabels: s.Record.NoLabels()}
	s.github.Refresh(ctx)
	if s.limited() {
		return in, "the GitHub budget is used up"
	}
	in.view, err = s.claims.Read(ctx)
	if err != nil {
		return in, err.Error()
	}
	if !in.holds(claims.RoleIngress, s.me()) {
		return in, "another instance has the role " + claims.RoleIngress
	}
	in.githubOK = true
	return in, ""
}

func (s *Service) collect(ctx context.Context, in stepInput, state *ingress.State) string {
	issues, err := in.client.Changed(ctx, state.Read)
	if err != nil {
		return "the issues were not read: " + err.Error()
	}
	state.Learn(issues, s.github.Account().Name)
	s.settleWrites(ctx, in, state)
	if state.PID != 0 && !s.collectRun(ctx, in, state) {
		return ""
	}
	claiming, err := registry.LoadClaiming(s.Dir.Claiming())
	if err != nil || claiming.Paused {
		return cmp.Or(claimingProblem(err), "collecting is paused")
	}
	enabled := ingress.Enabled(in.layers)
	if slices.Contains(enabled, ingress.BrokenBase) {
		s.watchBroken(ctx, in, state)
	}
	s.startCheck(ctx, in, state, enabled)
	return s.placeErr
}

func claimingProblem(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// settleWrites finishes the issues whose opening was interrupted. One that
// GitHub does not show was never opened.
func (s *Service) settleWrites(ctx context.Context, in stepInput, state *ingress.State) {
	for key, write := range state.Pending {
		if known := state.Known[key]; known.Open {
			s.finishOpening(ctx, in, state, key, known.Issue)
		} else if s.now().Sub(write.At) > unseen {
			delete(state.Pending, key)
		}
	}
}

// open opens one issue. The wish is saved first.
func (s *Service) open(ctx context.Context, in stepInput, state *ingress.State, action ingress.Action) {
	if _, waits := state.Pending[action.Key]; waits {
		return
	}
	state.Pending[action.Key] = ingress.Write{At: s.now(), Start: action.Start}
	if err := s.saveIngress(*state); err != nil {
		s.logFailure(err)
		return
	}
	number, err := in.client.CreateIssue(ctx, action.Title, action.Text)
	if err != nil || number == 0 {
		s.writeLog(fmt.Sprintf("collectors: no issue about %s: %v", action.Key, err))
		return
	}
	state.Known[action.Key] = ingress.Known{Issue: number, Open: true}
	s.logFailure(s.saveIngress(*state))
	s.finishOpening(ctx, in, state, action.Key, number)
}

// finishOpening gives the issue what it needs besides its text.
func (s *Service) finishOpening(ctx context.Context, in stepInput, state *ingress.State, key string, number int) {
	labels := in.layers.Process.Labels
	var err error
	switch {
	case strings.HasPrefix(key, ingress.Key("source", "")):
		if !in.noLabels {
			err = in.client.AddLabel(ctx, number, labels.NeedsInput)
		}
	case !state.Pending[key].Start:
	case in.noLabels:
		err = in.client.Start(ctx, number, in.layers.Process.StartCommand)
	default:
		err = in.client.AddLabel(ctx, number, labels.Go)
	}
	if err != nil {
		s.logFailure(err)
		return
	}
	delete(state.Pending, key)
	s.logFailure(s.saveIngress(*state))
}

// say keeps one comment on an open issue up to date.
func (s *Service) say(ctx context.Context, in stepInput, state *ingress.State, key, text string) {
	known := state.Known[key]
	if known.Said == text {
		return
	}
	comments, err := in.client.Comments(ctx, known.Issue)
	if err == nil {
		body := text + "\n" + ingress.SeenMarker
		me := s.github.Account().Name
		i := slices.IndexFunc(comments, func(comment github.Comment) bool {
			return comment.Author == me && strings.Contains(comment.Body, ingress.SeenMarker)
		})
		if i >= 0 {
			err = in.client.EditComment(ctx, comments[i].ID, body)
		} else {
			err = in.client.Comment(ctx, known.Issue, body)
		}
	}
	if err != nil {
		s.logFailure(err)
		return
	}
	known.Said = text
	state.Known[key] = known
}

func (s *Service) sourceDir(source string) string {
	return filepath.Join(s.Dir.State(), "ingress", source)
}

// startCheck looks at one source that is due. Only one session runs at a time.
func (s *Service) startCheck(ctx context.Context, in stepInput, state *ingress.State, enabled []string) {
	for _, name := range enabled {
		source := state.Sources[name]
		if name == ingress.BrokenBase || s.now().Before(source.Due) {
			continue
		}
		if missing := ingress.Missing(name, in.layers.RepoIngress); len(missing) > 0 {
			source.Problem = strings.Join(missing, ", ") + " is not set in .fedor/ingress.json"
			state.Sources[name] = source
			continue
		}
		if s.launchesPaused() || !s.place(in, machine.KindCollect, machine.KindCollect) {
			return
		}
		s.startRead(ctx, in, state, name)
		s.logFailure(s.pool(in.layers).Settle(false))
		return
	}
}

func (s *Service) startRead(ctx context.Context, in stepInput, state *ingress.State, name string) {
	servers, err := harness.Servers(ctx, s.Runner, in.layers.Harness, name)
	if err != nil {
		s.sourceFailed(ctx, in, state, name, err.Error())
		return
	}
	dir := s.sourceDir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.logFailure(err)
		return
	}
	since := state.Sources[name].Checked
	if since.IsZero() {
		since = s.now().Add(-24 * time.Hour)
	}
	session, err := s.startSession(in, machine.KindCollect, harness.Request{
		Worktree: dir, Prompt: ingress.Prompt(name, in.layers.RepoIngress, since), ReadOnly: true, Servers: servers,
	})
	if err != nil {
		return
	}
	state.Run = ingress.Run{Source: name, PID: session.PID, Start: session.Started, At: s.now(), Log: session.Log}
	s.logFailure(s.saveIngress(*state))
}

// collectRun reads the answer of a session that ended. It returns false while
// the session runs.
func (s *Service) collectRun(ctx context.Context, in stepInput, state *ingress.State) bool {
	run := state.Run
	session := harness.Attach(run.PID, run.Start, s.sourceDir(run.Source))
	if !session.Ended() {
		if s.now().Sub(run.At) >= readLimit {
			_ = stopSession(session)
		}
		return false
	}
	state.Run = ingress.Run{}
	// A harness without a login or without a budget says nothing about the source.
	if s.harnessFailed(in, harness.ReadReport(in.layers.Harness, run.Log)) {
		return true
	}
	problems, refused, err := ingress.Parse(run.Source, in.layers.RepoIngress, harness.Answer(in.layers.Harness, run.Log))
	if refused > 0 {
		s.writeLog(fmt.Sprintf("collectors: %d entries of %s were refused", refused, run.Source))
	}
	if err != nil {
		s.sourceFailed(ctx, in, state, run.Source, err.Error())
		return true
	}
	s.sourceAnswered(ctx, in, state, run, problems)
	return true
}

// sourceFailed tries again after a pause, and tells people once the tries are
// used up. An answer that did not come is never taken for "no problems".
func (s *Service) sourceFailed(ctx context.Context, in stepInput, state *ingress.State, name, why string) {
	source := state.Sources[name]
	policy := retry.PolicyFor(in.layers.Service.Retries, retry.KindSource)
	source.Failed++
	source.Problem = why
	source.Due = s.now().Add(retry.Pause(policy, source.Failed))
	key := ingress.FailureKey(name)
	if source.Failed > policy.Count {
		source.Due = s.now().Add(time.Duration(policy.MaxPauseMin) * time.Minute)
		if !source.Reported && !state.Known[key].Open {
			s.open(ctx, in, state, ingress.Action{Key: key, Title: "Fedor cannot read " + ingress.Titles[name], Text: "The collector of " + ingress.Titles[name] +
				" got no answer " + fmt.Sprint(source.Failed) + " times. Until this is repaired, its problems do not become issues.\n\nThe last reason: " + why +
				"\n\nThe development application of this instance reaches the system through its own MCP server. Check there that the server is connected and logged in. The collector tries again once a day, and closes this issue when the system answers.\n\n" + ingress.Marker(key)})
		}
		source.Reported = state.Known[key].Open
	}
	state.Sources[name] = source
	s.writeLog("collectors: " + name + " was not read: " + why)
}

func (s *Service) sourceAnswered(ctx context.Context, in stepInput, state *ingress.State, run ingress.Run, problems []ingress.Problem) {
	if key := ingress.FailureKey(run.Source); state.Known[key].Open {
		s.closeKnown(ctx, in, state, key, ingress.Titles[run.Source]+" answers again.")
	}
	actions, held := state.Plan(run.Source, in.layers, problems, s.now())
	for _, action := range actions {
		if action.Issue > 0 {
			s.say(ctx, in, state, action.Key, action.Text)
			continue
		}
		s.open(ctx, in, state, action)
	}
	state.Sources[run.Source] = ingress.Source{
		Checked: run.At, Due: run.At.Add(time.Duration(in.layers.InstanceIngress.CheckEveryMin) * time.Minute), Found: len(problems), Held: held,
	}
}

func (s *Service) closeKnown(ctx context.Context, in stepInput, state *ingress.State, key, why string) {
	known := state.Known[key]
	err := in.client.Comment(ctx, known.Issue, why)
	if err == nil {
		err = in.client.CloseIssue(ctx, known.Issue)
	}
	if err != nil {
		s.logFailure(err)
		return
	}
	known.Open, known.ClosedAt = false, s.now()
	state.Known[key] = known
}

// watchBroken keeps one issue about failing checks of the base branch. It needs
// no session, and an answer that GitHub does not give changes nothing.
func (s *Service) watchBroken(ctx context.Context, in stepInput, state *ingress.State) {
	run, ok := s.lastBaseRun(ctx, in)
	if !ok {
		return
	}
	base := in.layers.Process.BaseBranch
	open := state.OpenKeys(ingress.Key(ingress.BrokenBase, ""))
	source := ingress.Source{Checked: s.now()}
	defer func() { state.Sources[ingress.BrokenBase] = source }()
	if run.Conclusion == "success" {
		for _, key := range open {
			if !s.started(in, state.Known[key]) {
				s.closeKnown(ctx, in, state, key, "The checks pass on `"+base+"` again.")
			}
		}
		return
	}
	if run.Conclusion != "failure" || run.InfraEvidence || len(run.FailedChecks) == 0 {
		return
	}
	source.Found = 1
	failed := fmt.Sprintf("Failed checks: %s. Run %d of the workflow `%s` on commit %s.", strings.Join(run.FailedChecks, ", "), run.RunID, run.Workflow, short(run.SHA))
	if len(open) > 0 {
		s.say(ctx, in, state, open[0], "The checks still fail on `"+base+"`.\n\n"+failed)
		return
	}
	key := ingress.Key(ingress.BrokenBase, short(run.SHA))
	if _, before := state.Known[key]; before {
		// Somebody closed the issue about this very commit.
		return
	}
	s.open(ctx, in, state, ingress.Action{
		Key: key, Title: "The checks fail on " + base, Start: ingress.Auto(ingress.BrokenBase, in.layers.RepoIngress, ""),
		Text: "CI is red on `" + base + "`, so other tasks wait and nothing lands.\n\n" + failed + "\n\n" + ingress.Marker(key),
	})
}

func (s *Service) lastBaseRun(ctx context.Context, in stepInput) (diagnose.Run, bool) {
	ci := in.layers.Process.CI
	runs, _ := in.client.BranchRuns(ctx, in.layers.Process.BaseBranch, ci.Workflow)
	for _, run := range runs {
		if diagnose.Unfinished(run) {
			continue
		}
		run, err := readJobs(ctx, in.client, ci, run)
		return run, err == nil
	}
	return diagnose.Run{}, false
}

// started reports that a person or an instance works on a collected issue.
func (s *Service) started(in stepInput, known ingress.Known) bool {
	claim, claimed := in.view.Claims[known.Issue]
	return known.Taken || claimed && !claim.Ended
}
