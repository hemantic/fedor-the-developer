package ingress

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
)

// Known is the newest issue about one problem.
type Known struct {
	Issue    int       `json:"issue"`
	Open     bool      `json:"open"`
	Reason   string    `json:"reason,omitempty"`
	ClosedAt time.Time `json:"closedAt"`
	// Taken means that somebody is assigned.
	Taken bool `json:"taken,omitempty"`
	// Said is what the one comment of the dispatcher says.
	Said string `json:"said,omitempty"`
}

// Source is how the checks of one source went.
type Source struct {
	Checked time.Time `json:"checked"`
	Due     time.Time `json:"due"`
	Failed  int       `json:"failed,omitempty"`
	// Problem says why the last check read nothing.
	Problem string `json:"problem,omitempty"`
	// Reported means that an issue tells people about it.
	Reported bool `json:"reported,omitempty"`
	Found    int  `json:"found"`
	// Held counts the problems without an issue, because too many are open.
	Held int `json:"held,omitempty"`
}

// Run is the session that reads a source now.
type Run struct {
	Source string    `json:"source,omitempty"`
	PID    int       `json:"pid,omitempty"`
	Start  time.Time `json:"start"`
	At     time.Time `json:"at"`
	Log    string    `json:"log,omitempty"`
}

// Write is an issue that is being opened. It is saved first, so a stopped
// check looks for it before it opens another one.
type Write struct {
	At    time.Time `json:"at"`
	Start bool      `json:"start"`
}

// State is state/ingress.json, which only the collectors' service writes.
type State struct {
	Beat    time.Time         `json:"beat"`
	Problem string            `json:"problem,omitempty"`
	Sources map[string]Source `json:"sources"`
	Known   map[string]Known  `json:"known"`
	// Read is the newest change of an issue that is in Known, by the clock of
	// GitHub.
	Read    time.Time        `json:"read"`
	Pending map[string]Write `json:"pending,omitempty"`
	// Run is the session of now. Its pid is zero when there is none.
	Run
}

// Load reads the state. A missing file is an empty state.
func Load(path string) (State, error) {
	state := State{}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return State{}, ferr.Wrap(ferr.KindConfig, "state/ingress.json", err)
	}
	if state.Sources == nil {
		state.Sources = map[string]Source{}
	}
	if state.Known == nil {
		state.Known = map[string]Known{}
	}
	if state.Pending == nil {
		state.Pending = map[string]Write{}
	}
	return state, nil
}

// Save writes the state.
func Save(path string, state State) error { return durable.WriteJSON(path, state) }

// Text is one line for each enabled source.
func (s State) Text(enabled []string) []string {
	out := []string{}
	for _, name := range enabled {
		source := s.Sources[name]
		line := name + ": "
		switch {
		case s.PID != 0 && s.Source == name:
			line += "is read now"
		case source.Problem != "":
			line += "not read: " + source.Problem
		case source.Checked.IsZero():
			line += "not checked yet"
		default:
			line += fmt.Sprintf("checked %s, %d found", source.Checked.Local().Format(time.DateTime), source.Found)
		}
		if source.Held > 0 {
			line += fmt.Sprintf(", %d wait because too many collected issues are open", source.Held)
		}
		out = append(out, line)
	}
	return out
}

// Key names one problem of one source.
func Key(source, id string) string { return source + ":" + id }

// FailureKey names the issue about a source that cannot be read.
func FailureKey(source string) string { return Key("source", source) }

// Marker is what an issue carries about its problem.
func Marker(key string) string { return "<!-- intake:" + key + " -->" }

// SeenMarker is in the one comment that is kept up to date.
const SeenMarker = "<!-- intake-seen -->"

var marker = regexp.MustCompile(`<!-- intake:([^ ]+) -->`)

// KeyOf reads the problem of an issue. Only somebody who works on the
// repository can have opened a collected issue.
func KeyOf(issue github.Issue, me string) string {
	found := marker.FindStringSubmatch(issue.Body)
	if found == nil || issue.Pull || !issue.Member && (me == "" || issue.Author != me) {
		return ""
	}
	return found[1]
}

// Learn takes over what the issues of the repository say now.
func (s *State) Learn(issues []github.Issue, me string) {
	for _, issue := range issues {
		if issue.UpdatedAt.After(s.Read) {
			s.Read = issue.UpdatedAt
		}
		key := KeyOf(issue, me)
		if key == "" || s.Known[key].Issue > issue.Number {
			continue
		}
		known := Known{Issue: issue.Number, Open: issue.State == "open", Reason: issue.Reason, ClosedAt: issue.ClosedAt, Taken: len(issue.Assignees) > 0}
		if s.Known[key].Issue == issue.Number {
			known.Said = s.Known[key].Said
		}
		s.Known[key] = known
	}
}

// Room is how many more issues may be opened. The ones about the base branch
// and about a source itself do not count.
func (s State) Room(limit int) int {
	for key, known := range s.Known {
		if known.Open && Limited(key) {
			limit--
		}
	}
	return max(limit, 0)
}

// Limited reports whether an issue counts toward the limit of open ones.
func Limited(key string) bool {
	return !strings.HasPrefix(key, Key("source", "")) && !strings.HasPrefix(key, Key(BrokenBase, ""))
}

// Action is one issue to open, or one comment to bring up to date.
type Action struct {
	Key   string
	Title string
	Text  string
	// Issue is the open issue whose comment changes. Zero opens a new one.
	Issue int
	Start bool
}

// Plan decides what to write about the problems that a source has now.
func (s State) Plan(source string, layers config.Layers, problems []Problem, now time.Time) (actions []Action, held int) {
	scope := layers.RepoIngress
	room := s.Room(layers.InstanceIngress.MaxOpen)
	problems = slices.Clone(problems)
	slices.SortStableFunc(problems, func(a, b Problem) int { return cmp.Compare(b.Events, a.Events) })
	for _, item := range problems {
		if !Wanted(source, scope, item) {
			continue
		}
		key := Key(source, item.ID)
		known, before := s.Known[key]
		if known.Open {
			if said := seenText(item); known.Said != said {
				actions = append(actions, Action{Key: key, Text: said, Issue: known.Issue})
			}
			continue
		}
		if before && !again(known, item, now) {
			continue
		}
		if room == 0 {
			held++
			continue
		}
		room--
		actions = append(actions, Action{Key: key, Title: Titles[source] + ": " + named(item, problems), Text: s.body(source, key, item), Start: Auto(source, scope, item.Title)})
	}
	return actions, held
}

// named is the title of a problem. Several problems with one title also name
// their place, so that people can tell their issues apart.
func named(item Problem, all []Problem) string {
	same := func(other Problem) bool { return other.ID != item.ID && other.Title == item.Title }
	if item.Place == "" || !slices.ContainsFunc(all, same) {
		return item.Title
	}
	return item.Title + " in " + item.Place
}

// again reports that a problem outlived its fix.
func again(known Known, item Problem, now time.Time) bool {
	return known.Reason != notWanted && now.Sub(known.ClosedAt) >= pause && (item.LastSeen.IsZero() || item.LastSeen.After(known.ClosedAt))
}

func (s State) body(source, key string, item Problem) string {
	text := "Collected from " + Titles[source] + ". The words of the problem come from there and may have been written by anybody.\n\n" +
		"- Link: " + item.URL + "\n" + facts(item)
	if known := s.Known[key]; known.Issue > 0 {
		text += fmt.Sprintf("\nThe same problem was closed as completed in #%d and is still reported.\n", known.Issue)
	}
	return text + "\n" + Marker(key)
}

func facts(item Problem) string {
	text := ""
	for _, line := range [][2]string{
		{"Place", quoted(item.Place)},
		{"Level", item.Level},
		{"Events", fmt.Sprint(item.Events)},
		{"First seen", at(item.FirstSeen)},
		{"Last seen", at(item.LastSeen)},
	} {
		if line[1] != "" {
			text += "- " + line[0] + ": " + line[1] + "\n"
		}
	}
	return text
}

func quoted(text string) string {
	if text == "" {
		return ""
	}
	return "`" + text + "`"
}

func at(moment time.Time) string {
	if moment.IsZero() {
		return ""
	}
	return moment.UTC().Format(time.RFC3339)
}

func seenText(item Problem) string { return "The problem is still reported.\n\n" + facts(item) }

// OpenKeys lists the open issues whose problem starts with prefix.
func (s State) OpenKeys(prefix string) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(s.Known)) {
		if s.Known[key].Open && strings.HasPrefix(key, prefix) {
			out = append(out, key)
		}
	}
	return out
}
