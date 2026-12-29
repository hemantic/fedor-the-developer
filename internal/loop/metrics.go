package loop

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/metrics"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

// stallAfter is how long a place may be held without a sign of life.
const stallAfter = 30 * time.Minute

const unknown = "unknown"

var (
	slotPhases   = []string{"provisioning", "plan", "awaiting_approve", "implement", "publishing", "awaiting_ci", "review", "landing", "needs_input", "awaiting_series", "blocked", "cleanup", unknown}
	gates        = []string{"absent", "pending", "failed", "green", unknown}
	buckets      = []string{"claimable", "in_flight", "awaiting_ci", "needs_operator", "landing"}
	queueStates  = []string{"queued", "building", "testing", "conflict", "failed", "done", unknown}
	metricOwners = []string{"sdk", "chat"}
)

// count grows one counter. It is saved at the end of the tick.
func (s *Service) count(name string, by float64, labels ...string) {
	s.counters.Add(name, by, labels...)
}

// record writes the metrics after a tick. Its own failure is only logged.
func (s *Service) record(ctx context.Context, started time.Time, tickErr error) {
	result := "ok"
	switch {
	case s.step == "tick" && ferr.IsKind(tickErr, ferr.KindConflict):
		result = "lock_skip"
	case tickErr != nil:
		result = "error"
		s.count("dispatch_tick_errors_total", 1, cmp.Or(s.step, unknown))
	case s.limited():
		result = "rate_limited"
	}
	s.count("dispatch_ticks_total", 1, result)
	if tickErr == nil {
		s.lastTick = s.now()
	}
	s.tickTook = s.now().Sub(started)
	verdict := Verdict(s.Dir, tickErr)
	s.count("dispatch_health_checks_total", 1, verdict)
	s.gauges = s.measure(ctx)
	s.gauges.Flag("dispatch_healthy", verdict != "degraded")
	s.writeMetrics(true)
}

// writeMetrics rewrites the file of the instance and its copy for the machine.
func (s *Service) writeMetrics(up bool) {
	gauges := s.gauges
	if gauges == nil {
		return
	}
	now := s.now()
	delete(gauges, "dispatch_up")
	gauges.Flag("dispatch_up", up)
	for name, value := range map[string]float64{
		"dispatch_metrics_generated_unixtime": float64(now.Unix()),
		"dispatch_last_tick_unixtime":         0,
		"dispatch_tick_age_seconds":           0,
		"dispatch_tick_duration_seconds":      s.tickTook.Seconds(),
	} {
		delete(gauges, name)
		gauges.Add(name, value)
	}
	if !s.lastTick.IsZero() {
		gauges.Add("dispatch_last_tick_unixtime", float64(s.lastTick.Unix()))
		gauges.Add("dispatch_tick_age_seconds", now.Sub(s.lastTick).Seconds())
	}
	text := []byte(metrics.Render(s.Dir.Name, gauges, s.counters))
	copied := filepath.Join(s.Home.MachineMetrics(), s.Dir.Name+".prom")
	for _, err := range []error{s.counters.Save(s.Dir.Counters()), durable.WriteAtomic(s.Dir.Metrics(), text), durable.WriteAtomic(copied, text)} {
		if err != nil {
			s.writeLog("the metrics were not written: " + err.Error())
		}
	}
}

// Verdict is the health of an instance in one word.
func Verdict(dir instance.Dir, tickErr error) string {
	beat, _ := registry.LoadHeartbeat(dir.Heartbeat())
	claiming, _ := registry.LoadClaiming(dir.Claiming())
	slots, _ := registry.LoadSlots(dir.Slots())
	switch {
	case tickErr != nil || beat.Error != "":
		return "degraded"
	case claiming.Paused:
		return "paused"
	case len(slots.Slots) == 0:
		return "idle_done"
	default:
		return "progressing"
	}
}

// measure takes the snapshot of the instance from its saved state.
func (s *Service) measure(ctx context.Context) metrics.Values {
	out := metrics.Values{}
	slots, _ := registry.LoadSlots(s.Dir.Slots())
	skipped, _ := registry.LoadSkipped(s.Dir.Skipped())
	queue, _, _ := landing.Load(s.Dir.Queue())
	for _, phase := range slotPhases {
		for _, owner := range metricOwners {
			out.Add("dispatch_slots", 0, phase, owner)
		}
	}
	for name, values := range map[string][]string{"dispatch_gate_slots": gates, "dispatch_tasks": buckets, "dispatch_mq_items": queueStates} {
		for _, value := range values {
			out.Add(name, 0, value)
		}
	}
	for _, name := range []string{"dispatch_stall_slots", "dispatch_run_stale", "dispatch_outcome_invalid", "dispatch_false_needs_input", "dispatch_mq_depth", "dispatch_mq_oldest_age_seconds"} {
		out.Add(name, 0)
	}
	for _, item := range slots.Slots {
		s.measureSlot(out, item)
	}
	s.measureQueue(out, slots, queue)
	pause, _ := registry.LoadHarnessPause(s.Dir.HarnessPause())
	out.Flag("dispatch_rate_limited", s.limited())
	out.Flag("dispatch_sdk_paused", retry.HarnessBlocked(pause, s.now()))
	out.Flag("dispatch_main_guard", queue.Broken > 0)
	out.Add("dispatch_graphql_nodes", float64(s.github.Spent()))
	out.Add("dispatch_in_flight", float64(Occupying(slots)))
	out.Add("dispatch_in_flight_max", float64(s.maxSlots))
	claimable := 0.0
	for _, skip := range skipped.Tickets {
		if !skip.Held {
			claimable++
		}
	}
	out.Add("dispatch_claimable", claimable)
	out.Add("dispatch_tasks", claimable, "claimable")
	out.Flag("dispatch_tokens_available", len(s.counters["dispatch_tokens_total"]) > 0)
	out.Flag("dispatch_git_bare", s.bare(ctx, s.Checkout) || s.bare(ctx, filepath.Join(s.Dir.Worktrees(), landing.Branch)))
	return out
}

func (s *Service) bare(ctx context.Context, dir string) bool {
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	text, _ := git(ctx, s.Runner, dir, "rev-parse", "--is-bare-repository")
	return text == "true"
}

func (s *Service) measureSlot(out metrics.Values, item registry.Slot) {
	phase, gate, owner := phaseName(item, s.blocked), gateOf(item), "sdk"
	if slot.ChatKeepsTask(item.Owner) {
		owner = "chat"
	}
	out.Add("dispatch_slots", 1, phase, owner)
	out.Add("dispatch_gate_slots", 1, gate)
	if bucket := bucketOf(item, phase); bucket != "" {
		out.Add("dispatch_tasks", 1, bucket)
	}
	if phase == "awaiting_ci" {
		out.Add("dispatch_awaiting_ci_seconds", max(0, s.now().Sub(item.CISince).Seconds()), registry.Key(item.Issue), gate, classOf(item))
	}
	if gate == "green" && (phase == "needs_input" || phase == "blocked") && item.Problem != "" {
		out.Add("dispatch_false_needs_input", 1)
	}
	if outcome := harness.ReadOutcome(item.Worktree); outcome != nil && !outcome.Valid && item.SessionPID == 0 {
		out.Add("dispatch_outcome_invalid", 1)
	}
	seen := s.lastSign(item)
	if stale := s.now().Sub(seen) > stallAfter; stale && !seen.IsZero() {
		if item.SessionPID != 0 {
			out.Add("dispatch_run_stale", 1)
		}
		if slot.Occupies(item.Wait, item.Phase != "") {
			out.Add("dispatch_stall_slots", 1)
		}
	}
}

// lastSign is the last time something visibly happened to a task.
func (s *Service) lastSign(item registry.Slot) time.Time {
	last := item.SessionSince
	if item.CISince.After(last) && item.Wait == retry.WaitCI {
		last = item.CISince
	}
	if item.SessionPID != 0 && len(item.Sessions) > 0 {
		log := filepath.Join(s.sessionDir(item), ".dispatch", item.Sessions[len(item.Sessions)-1].Log)
		if info, err := os.Stat(log); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

func (s *Service) measureQueue(out metrics.Values, slots registry.File, queue landing.Queue) {
	var batch []int
	if queue.Batch != nil {
		state := string(queue.Batch.State)
		if queue.Batch.State == landing.Pushing {
			state = string(landing.Testing)
		}
		for _, member := range queue.Batch.Members {
			batch = append(batch, member.Issue)
			out.Add("dispatch_mq_items", 1, state)
		}
	}
	oldest := time.Duration(0)
	for _, item := range slots.Slots {
		if item.Wait != retry.WaitLanding {
			continue
		}
		if !item.LandSince.IsZero() {
			oldest = max(oldest, s.now().Sub(item.LandSince))
		}
		if !slices.Contains(batch, item.Issue) {
			out.Add("dispatch_mq_items", 1, "queued")
			out.Add("dispatch_mq_depth", 1)
		}
	}
	out.Add("dispatch_mq_oldest_age_seconds", oldest.Seconds())
}

// phaseName is the phase of a slot in the words of the catalog.
func phaseName(item registry.Slot, blocked string) string {
	switch {
	case item.Closed || item.Phase == "":
		return "cleanup"
	case item.Job == registry.JobPublish:
		return "publishing"
	case item.Job == registry.JobProvision || !item.Provisioned:
		return "provisioning"
	}
	switch item.Wait {
	case retry.WaitCI, retry.WaitBaseBroken:
		return "awaiting_ci"
	case retry.WaitLanding:
		return "landing"
	case retry.WaitPerson:
		return waitName(item, blocked)
	case retry.WaitRunning, retry.WaitRetry, retry.WaitChat:
	}
	switch item.Phase {
	case phasePlan, phaseImplement, phaseLanding:
		return item.Phase
	case phaseCheck, phaseReview:
		return "review"
	default:
		return unknown
	}
}

func waitName(item registry.Slot, blocked string) string {
	switch {
	case item.WantLabel != "" && item.WantLabel == blocked:
		return "blocked"
	case item.Phase == phaseReview:
		return "review"
	case item.Phase == phasePlan && item.Plan != "":
		return "awaiting_approve"
	default:
		return "needs_input"
	}
}

func bucketOf(item registry.Slot, phase string) string {
	switch {
	case phase == "awaiting_ci" || phase == "landing":
		return phase
	case item.Wait == retry.WaitPerson:
		return "needs_operator"
	case slot.Occupies(item.Wait, item.Phase != "") && !slot.ChatKeepsTask(item.Owner):
		return "in_flight"
	default:
		return ""
	}
}

func gateOf(item registry.Slot) string {
	switch {
	case item.PR == 0:
		return "absent"
	case item.Problem == retry.KindCheckFailed || item.Problem == retry.KindCIInfra || item.Problem == retry.KindCIUnresolved || item.Wait == retry.WaitBaseBroken:
		return "failed"
	case item.Wait == retry.WaitCI:
		return "pending"
	case item.Phase == phaseCheck || item.Phase == phaseReview || item.Phase == phaseLanding:
		return "green"
	default:
		return unknown
	}
}

func classOf(item registry.Slot) string {
	if item.Wait == retry.WaitBaseBroken {
		return "inherited"
	}
	return "none"
}

// promptOf names what a session is started for.
func promptOf(item registry.Slot, entry registry.Session, continues bool) string {
	switch {
	case item.Phase == phasePlan && item.Plan != "":
		return "plan-revision"
	case item.Phase == phasePlan:
		return "plan"
	case entry.For != "":
		return "fix-" + entry.For
	case len(item.Unread) > 0 || item.Inbox != "":
		return "follow-up"
	case continues:
		return "resume"
	default:
		return "implement"
	}
}

func (s *Service) countLaunch(item registry.Slot, prompt string) {
	s.count("dispatch_launches_total", 1, prompt)
	if prompt != "plan" && prompt != "implement" && prompt != "review" {
		s.count("dispatch_rework_total", 1, registry.Key(item.Issue), prompt)
	}
}

// countRun adds the time and the tokens of a session that ended.
func (s *Service) countRun(item registry.Slot, since time.Time, entry registry.Session, report harness.Report) {
	stage := cmp.Or(entry.Phase, phaseImplement)
	if entry.For != "" {
		stage = "fix-" + entry.For
	}
	if entry.Role == registry.RoleReview {
		stage = phaseReview
	}
	model := cmp.Or(entry.Model, unknown)
	if !since.IsZero() {
		s.count("dispatch_run_active_seconds_total", max(0, s.now().Sub(since).Seconds()), stage, model)
	}
	if report.Input+report.Output > 0 {
		s.count("dispatch_tokens_total", float64(report.Input), registry.Key(item.Issue), stage, model, "input")
		s.count("dispatch_tokens_total", float64(report.Output), registry.Key(item.Issue), stage, model, "output")
	}
}

func publishResult(layers config.Layers, result jobResult) string {
	switch {
	case result.err != nil && result.head == "":
		return "push-failed"
	case result.err != nil:
		return "pr-failed"
	case result.command == "":
		return "ok"
	case result.command == layers.Project.FormatCommand:
		return "format-failed"
	default:
		return "prepush-failed"
	}
}
