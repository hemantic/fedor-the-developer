package cli

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/metrics"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// liveLogLines is the part of the log on a page that updates itself.
const liveLogLines = 12

// sheet is the text of the dashboard while it is written.
type sheet struct {
	now   time.Time
	width int
	lines []line
	// open is the task whose details are shown, and marked the one that the
	// keys act on.
	open, marked int
	// from and to are the lines of the marked task.
	from, to int
	logs     int
}

func (s *sheet) add(parts ...part) { s.lines = append(s.lines, parts) }

func (s *sheet) title(text string) {
	s.add()
	s.add(part{paint.cyan, text})
}

// long writes a text over as many lines as it needs, after a mark.
func (s *sheet) long(st style, mark, text string) {
	indent := cells(mark)
	room := s.width
	if room > 0 {
		room = max(room-indent, 10)
	}
	for i, row := range wrap(text, room) {
		if i > 0 {
			mark = strings.Repeat(" ", indent)
		}
		s.add(part{st, mark}, part{st, row})
	}
}

// healthOf uses the words of the page. A service that does not run is stopped,
// whatever its last files say.
func healthOf(item boardItem) part {
	words := map[string]part{
		"degraded": {paint.red, "has a problem"}, "paused": {paint.yellow, "paused"}, "progressing": {paint.green, "working"}, "idle_done": {paint.dim, "idle"},
	}
	if !item.Running {
		return part{paint.red, "stopped"}
	}
	if known, ok := words[item.Verdict]; ok {
		return known
	}
	return part{nil, item.Verdict}
}

func waiting(item boardItem) int {
	sum := 0
	for _, task := range item.Tasks {
		if task.NeedsPerson {
			sum++
		}
	}
	return sum
}

func amount(number int, one, many string) string {
	if number == 1 {
		return "1 " + one
	}
	return strconv.Itoa(number) + " " + many
}

func summaryOf(board boardState) string {
	people := 0
	for _, item := range board.Instances {
		people += waiting(item)
	}
	return amount(len(board.Instances), "instance", "instances") + " · " + amount(people, "task needs you", "tasks need you")
}

// lasting is a span in its largest useful unit.
func lasting(seconds float64) string {
	const minute, hour, day = 60, 3600, 86400
	switch {
	case seconds < minute:
		return fmt.Sprintf("%.0fs", math.Round(seconds))
	case seconds < hour:
		return fmt.Sprintf("%.0fm", math.Round(seconds/minute))
	case seconds < 2*day:
		return fmt.Sprintf("%.0fh", math.Round(seconds/hour))
	}
	return fmt.Sprintf("%.0fd", math.Round(seconds/day))
}

func (s *sheet) beside(at *time.Time) string {
	if at == nil {
		return "never"
	}
	if past := s.now.Sub(*at).Seconds(); past >= 0 {
		return lasting(past) + " ago"
	}
	return "in " + lasting(at.Sub(s.now).Seconds())
}

// words joins what is not empty.
func words(separator string, list ...string) string {
	return strings.Join(slices.DeleteFunc(list, func(text string) bool { return text == "" }), separator)
}

func either(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}

func (s *sheet) instance(item boardItem) {
	s.add(part{paint.bold, item.Name}, part{nil, "  "}, healthOf(item), part{nil, fmt.Sprintf("  %d/%d places", item.Used, item.Places)})
	s.long(paint.dim, "", item.Repository+" · "+item.Checkout)
	s.long(paint.dim, "", words(
		" · ",
		either(item.Running, "service runs", "service does not run"), "last heartbeat "+s.beside(item.Heartbeat),
		either(item.Claiming, "takes new tickets", "takes no new tickets"), either(item.AtLogin, "starts at login", "does not start at login"),
		words(" ", item.Harness, item.Model), "version "+item.Version,
	))
	s.banners(item)
	s.tasks(item)
	s.queue(item.Queue)
	s.tickets(item.Skipped)
	s.numbers(item.Numbers)
	s.upkeep(item)
	s.log(item.Log)
}

func (s *sheet) banners(item boardItem) {
	if item.Problem != "" {
		s.long(paint.red, "! ", item.Problem)
	}
	if len(item.MissingLabels) > 0 {
		s.long(paint.red, "! ", "Labels are missing on GitHub: "+strings.Join(item.MissingLabels, ", "))
	}
	if item.Setup != "done" {
		s.long(paint.yellow, "- ", "Setup "+item.Setup)
	}
	if item.Idle != "" {
		s.long(paint.yellow, "- ", "Takes no new tickets: "+item.Idle)
	}
	if item.PausedUntil != nil {
		s.long(paint.yellow, "- ", "New sessions are paused, the next try is "+s.beside(item.PausedUntil)+onlyIf(": ", item.PauseReason))
	}
}

// ordered puts what waits for a person first.
func ordered(tasks []boardTask) (people, rest []boardTask) {
	for _, task := range tasks {
		if task.NeedsPerson {
			people = append(people, task)
		} else {
			rest = append(rest, task)
		}
	}
	return people, rest
}

func (s *sheet) tasks(item boardItem) {
	people, rest := ordered(item.Tasks)
	numbers, phases := 0, 0
	for _, task := range item.Tasks {
		numbers, phases = max(numbers, cells(hash(task.Issue))), max(phases, cells(task.Phase))
	}
	for _, group := range []struct {
		title string
		tasks []boardTask
	}{{"Needs you", people}, {either(len(people) > 0, "Other tasks", "Tasks"), rest}} {
		if len(group.tasks) == 0 {
			continue
		}
		s.title(group.title)
		for _, task := range group.tasks {
			s.task(task, numbers, phases)
		}
	}
	if len(item.Tasks) == 0 {
		s.title("Tasks")
		s.add(part{paint.dim, "No tasks."})
	}
}

func phaseStyle(task boardTask) style {
	switch {
	case task.NeedsPerson:
		return paint.red
	case slices.Contains([]string{"plan", "implement"}, task.Phase):
		return paint.yellow
	}
	return paint.cyan
}

func (s *sheet) task(task boardTask, numbers, phases int) {
	mark, title := "  ", style(nil)
	marked := task.Issue == s.marked
	if marked {
		mark, title, s.from = "› ", paint.bold, len(s.lines)
	}
	s.add(
		part{paint.bold, mark}, part{title, pad(hash(task.Issue), numbers) + "  "}, part{phaseStyle(task), pad(task.Phase, phases) + "  "},
		part{title, orElse(task.Title, "—")},
	)
	indent := strings.Repeat(" ", 4+numbers)
	pull := ""
	if task.PR > 0 {
		pull = "pull request " + hash(task.PR)
	}
	s.add(part{nil, indent}, part{paint.dim, words(" · ", task.State, pull, triesOf(task), task.Reason)})
	if task.Issue == s.open {
		s.details(task, indent)
	}
	if marked {
		s.to = len(s.lines)
	}
}

func triesOf(task boardTask) string {
	var out []string
	for _, kind := range slices.Sorted(maps.Keys(task.Tries)) {
		out = append(out, string(kind)+" "+strconv.Itoa(task.Tries[kind]))
	}
	return onlyIf("tries: ", strings.Join(out, ", "))
}

func (s *sheet) details(task boardTask, indent string) {
	since := func(at *time.Time) string {
		if at == nil {
			return ""
		}
		return s.beside(at)
	}
	number := func(value int) string {
		if value == 0 {
			return ""
		}
		return strconv.Itoa(value)
	}
	var sessions []string
	for _, one := range task.Sessions {
		sessions = append(sessions, words(" ", one.Role, one.For, one.Harness, one.Model, s.beside(&one.Started), either(one.Cut, "ended without a result", "")))
	}
	for _, field := range [][2]string{
		{"Reason", task.Reason},
		{"Problem", task.Problem},
		{"Next try", since(task.NextTry)},
		{"CI since", since(task.CISince)},
		{"Merge", either(task.Land, "requested", "")},
		{"Owner", task.Owner},
		{"Attempt", number(task.Attempt)},
		{"Process id", number(task.Session)},
		{"Branch", task.Branch},
		{"Commit", shortSHA(task.Head)},
		{"Worktree", task.Worktree},
		{"Sessions", strings.Join(sessions, " · ")},
	} {
		if field[1] != "" {
			s.long(nil, indent+pad(field[0], 12), field[1])
		}
	}
}

func shortSHA(sha string) string { return sha[:min(7, len(sha))] }

func hash(issue int) string { return "#" + strconv.Itoa(issue) }

func hashes(issues []int) string {
	var out []string
	for _, issue := range issues {
		out = append(out, hash(issue))
	}
	return strings.Join(out, ", ")
}

func (s *sheet) queue(queue boardQueue) {
	s.title("Merge queue")
	if len(queue.Issues) == 0 {
		s.add(part{paint.dim, "Nothing is being merged."})
	} else {
		text := queue.State + " " + hashes(queue.Issues) + onlyIf(" at ", shortSHA(queue.Candidate))
		if queue.Since != nil {
			text += ", " + s.beside(queue.Since)
		}
		if queue.Tries > 1 {
			text += ", try " + strconv.Itoa(queue.Tries)
		}
		s.long(nil, "", text)
	}
	if len(queue.Waiting) > 0 {
		s.long(nil, "", "Waiting: "+hashes(queue.Waiting))
	}
	if len(queue.Suspects) > 0 {
		s.long(nil, "", "A batch failed. Still to test apart: "+hashes(slices.Concat(queue.Suspects...)))
	}
}

func (s *sheet) tickets(list []registry.Skip) {
	s.title("Ready tickets that wait")
	if len(list) == 0 {
		s.add(part{paint.dim, "None at the last heartbeat."})
	}
	for _, skip := range list {
		s.long(nil, hash(skip.Issue)+"  ", skip.Reason)
	}
}

// compact is a number with one letter for its size.
func compact(value float64) string {
	unit := ""
	for _, next := range []string{"K", "M", "B"} {
		if value < 999.95 {
			break
		}
		value, unit = value/1000, next
	}
	return strconv.FormatFloat(math.Round(value*10)/10, 'f', -1, 64) + unit
}

// figures are the metrics that help a person. The label in by is shown apart.
var figures = []struct {
	name, label, by string
	format          func(float64) string
}{
	{"dispatch_claimable", "Ready tickets", "", compact},
	{"dispatch_stall_slots", "Tasks without progress", "", compact},
	{"dispatch_run_stale", "Silent sessions", "", compact},
	{"dispatch_outcome_invalid", "Unreadable results", "", compact},
	{"dispatch_false_needs_input", "Wait although checks passed", "", compact},
	{"dispatch_launches_total", "Sessions", "prompt", compact},
	{"dispatch_publish_total", "Published", "result", compact},
	{"dispatch_ci_class_total", "CI failures", "class", compact},
	{"dispatch_run_active_seconds_total", "Agent time", "", lasting},
	{"dispatch_tokens_total", "Tokens", "kind", compact},
}

func (s *sheet) numbers(samples []metrics.Sample) {
	var out []string
	for _, figure := range figures {
		sums := map[string]float64{}
		for _, sample := range samples {
			if sample.Name != figure.name {
				continue
			}
			label := figure.label
			if figure.by != "" {
				label += ", " + orElse(sample.Labels[figure.by], "unknown")
			}
			sums[label] += sample.Value
		}
		for _, label := range slices.Sorted(maps.Keys(sums)) {
			out = append(out, label+" "+figure.format(sums[label]))
		}
	}
	if len(out) > 0 {
		s.title("Numbers")
		s.long(nil, "", strings.Join(out, " · "))
	}
}

func (s *sheet) upkeep(item boardItem) {
	var list []string
	for _, source := range item.Sources {
		list = append(list, "Source "+source)
	}
	list = append(list, onlyIf("Recovery of stopped tasks: ", item.Recovery), onlyIf("Last self-heal: ", item.SelfHeal))
	if words("", list...) == "" {
		return
	}
	s.title("Sources and upkeep")
	for _, text := range list {
		if text != "" {
			s.long(nil, "", text)
		}
	}
}

func (s *sheet) log(list []string) {
	s.title("Dispatcher log, newest first")
	if len(list) == 0 {
		s.add(part{paint.dim, "The log is empty."})
	}
	for i := len(list) - 1; i >= max(0, len(list)-s.logs); i-- {
		s.add(part{paint.dim, list[i]})
	}
}

func (s *sheet) machine(board boardState) {
	state := board.Machine
	s.title("This machine")
	s.add(part{nil, fmt.Sprintf("%d of %s", len(state.Sessions), amount(state.MaxSessions, "session", "sessions"))})
	for _, waiter := range state.Waiting {
		s.add(part{nil, waiter.Instance + " waits for a place"})
	}
	for _, account := range state.GitHub {
		for _, api := range slices.Sorted(maps.Keys(account.APIs)) {
			budget := account.APIs[api]
			s.add(part{nil, fmt.Sprintf("GitHub %s, %s: %d of %d", api, account.Name, budget.Remaining, budget.Limit)})
		}
	}
	updates := state.Updates
	version := "Version " + orElse(updates.Version, board.Program)
	if updates.Waiting != nil {
		version += ", " + updates.Waiting.Version + " waits"
	}
	s.add(part{nil, version})
	s.add(part{nil, "Self-improvement " + state.SelfImprovement})
	notes := []string{board.Problem, state.Problem, onlyIf("The last look for a release failed: ", updates.Problem)}
	if updates.Failure != nil {
		notes = append(notes, "Version "+updates.Failure.Version+" was not kept: "+updates.Failure.Reason)
	}
	if updates.Question != nil {
		notes = append(notes, "Version "+updates.Question.Version+" waits for a decision: "+updates.Question.Text)
	}
	for _, note := range notes {
		if note != "" {
			s.long(paint.red, "! ", note)
		}
	}
}

func (s *sheet) nothing() {
	s.add(part{nil, "No instance exists on this machine. Connect a repository from its checkout with fedor init."})
}

// boardText is the whole dashboard once, for a pipe or a file.
func boardText(board boardState, now time.Time, p paint) string {
	s := &sheet{now: now, logs: boardLogLines}
	s.add(part{paint.bold, "Fedor"}, part{nil, "  " + summaryOf(board)})
	for _, item := range board.Instances {
		s.add()
		s.instance(item)
	}
	if len(board.Instances) == 0 && board.Problem == "" {
		s.nothing()
	}
	s.machine(board)
	return strings.Join(s.render(p), "\n") + "\n"
}

func (s *sheet) render(p paint) []string {
	var out []string
	for _, one := range s.lines {
		out = append(out, one.render(p, s.width))
	}
	return out
}
