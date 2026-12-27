package loop

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/heal"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/settings"
)

// logLines is how much of the log the agent reads.
const logLines = 60

func (s *Service) healDir() string { return filepath.Join(s.Dir.State(), "self-heal") }

func (s *Service) healProposal() string {
	return filepath.Join(s.healDir(), ".dispatch", "heal.json")
}

// stepHeal looks at problems that keep coming back. It runs one session at a
// time, once for each problem, and waits between sessions.
func (s *Service) stepHeal(ctx context.Context, in stepInput, slots registry.File) {
	s.ticks++
	state, err := registry.LoadHeal(s.Dir.Heal())
	if err != nil {
		s.writeLog(err.Error())
		return
	}
	if state.PID != 0 {
		s.collectHeal(ctx, in, state)
		return
	}
	service := in.layers.Service
	if service.HealEveryTicks <= 0 || s.ticks%service.HealEveryTicks != 0 {
		return
	}
	findings := heal.Find(slots, *in.retries, service.HealStrikes)
	state.Seen = slices.DeleteFunc(state.Seen, func(key string) bool {
		number, _, _ := strings.Cut(key, "/")
		_, open := slots.Slots[number]
		return !open
	})
	i := slices.IndexFunc(findings, func(finding heal.Finding) bool { return !slices.Contains(state.Seen, finding.Key) })
	cooling := s.now().Sub(state.At) < time.Duration(service.HealCooldownMs)*time.Millisecond
	if i < 0 || cooling || in.halt.Halted || s.launchesPaused() {
		return
	}
	s.startHeal(in, state, findings[i])
}

func (s *Service) startHeal(in stepInput, state registry.HealFile, finding heal.Finding) {
	if !s.place(in, machine.KindHeal, machine.KindHeal) {
		s.count("dispatch_heal_launches_total", 1, "agent", "skipped")
		return
	}
	_ = os.Remove(s.healProposal())
	if err := os.MkdirAll(s.healDir(), 0o755); err != nil {
		s.writeLog(err.Error())
		return
	}
	// The session only writes a proposal, so it never needs full access.
	in.layers.Harness.Permissions = config.PermissionsNarrow
	session, err := s.startSession(in, machine.KindHeal, harness.Request{Worktree: s.healDir(), Prompt: heal.Prompt(s.healContext(finding))})
	if err != nil {
		s.count("dispatch_heal_launches_total", 1, "agent", "error")
		return
	}
	s.count("dispatch_heal_launches_total", 1, "agent", "spawned")
	s.healing = session
	state.PID, state.Start, state.At = session.PID, session.Started, s.now()
	state.Issue, state.Text = finding.Issue, finding.Text
	state.Seen = append(state.Seen, finding.Key)
	s.saveHeal(state)
	s.writeLog(fmt.Sprintf("self-heal looks at issue %d: %s, %d tries", finding.Issue, finding.Kind, finding.Tries))
}

func (s *Service) healContext(finding heal.Finding) heal.Context {
	text := func(path string) string {
		data, _ := os.ReadFile(path)
		return strings.TrimSpace(string(data))
	}
	lines := strings.Split(text(filepath.Join(s.Dir.Logs(), "dispatcher.log")), "\n")
	var undone []string
	for _, change := range settings.List(s.Dir) {
		if change.Undone && change.By == settings.BySelfHeal {
			undone = append(undone, strings.Join(change.Changed, ", ")+": "+change.Reason)
		}
	}
	return heal.Context{
		Finding: finding, Service: text(s.Dir.ServiceJSON()), Harness: text(s.Dir.HarnessJSON()), Notes: text(s.Dir.Notes()),
		Log: strings.Join(lines[max(0, len(lines)-logLines):], "\n"), Undone: undone, Proposal: s.healProposal(),
	}
}

func (s *Service) collectHeal(ctx context.Context, in stepInput, state registry.HealFile) {
	session := s.healing
	if session == nil {
		session = harness.Attach(state.PID, state.Start, s.healDir())
	}
	if !session.Ended() {
		limit := time.Duration(in.layers.Service.RunTimeoutMin) * time.Minute
		if limit > 0 && s.now().Sub(state.At) >= limit {
			_ = stopSession(session)
		}
		return
	}
	// An issue cannot be opened while GitHub is away.
	if !in.githubOK {
		return
	}
	s.healing = nil
	state.PID = 0
	state.Result = s.endHeal(ctx, in, state)
	s.saveHeal(state)
	s.writeLog("self-heal ended: " + state.Result)
}

// endHeal carries out the proposal and says what happened.
func (s *Service) endHeal(ctx context.Context, in stepInput, state registry.HealFile) string {
	data, err := os.ReadFile(s.healProposal())
	if err != nil {
		return "the session proposed nothing"
	}
	proposal, err := heal.Parse(data)
	if err != nil {
		return "the proposal was refused: " + err.Error()
	}
	switch proposal.Status {
	case heal.StatusChange:
		return s.applyHeal(proposal)
	case heal.StatusRepository:
		body := fmt.Sprintf("%s\n\nFedor found this while it worked on #%d. It starts no work on this issue by itself.", proposal.Summary, state.Issue)
		number, err := in.client.CreateIssue(ctx, "Fix what stops the work on #"+registry.Key(state.Issue), body)
		if err != nil {
			return "no issue was opened: " + err.Error()
		}
		return fmt.Sprintf("the cause is in the repository, see issue %d", number)
	case heal.StatusDispatcher:
		return "the cause is a defect of the dispatcher: " + proposal.Summary
	default:
		return "nothing to change: " + proposal.Summary
	}
}

func (s *Service) applyHeal(proposal heal.Proposal) string {
	change := settings.Change{At: s.now(), By: settings.BySelfHeal, Reason: proposal.Summary, Changed: proposal.Changed()}
	err := settings.Apply(s.Dir, change, func() error {
		notes, _ := readOptional(s.Dir.Notes())
		notes = strings.TrimSpace(notes+"\n\n"+proposal.Note) + "\n"
		return cmp.Or(
			settings.Merge(s.Dir.ServiceJSON(), proposal.Service()),
			settings.Merge(s.Dir.HarnessJSON(), proposal.Harness()),
			durable.WriteAtomic(s.Dir.Notes(), []byte(strings.TrimLeft(notes, "\n"))),
		)
	})
	if err != nil {
		return "the proposal was refused: " + err.Error()
	}
	values, _ := json.Marshal(proposal)
	return "changed " + strings.Join(change.Changed, ", ") + ": " + string(values) + ". fedor tune --undo takes it back"
}

func (s *Service) saveHeal(state registry.HealFile) {
	if err := registry.SaveHeal(s.Dir.Heal(), state); err != nil {
		s.writeLog(err.Error())
	}
}
