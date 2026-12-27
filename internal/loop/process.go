package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
)

const (
	processEvery = 24 * time.Hour
	// processLeast is the smallest number that is worth an issue.
	processLeast = 3
	processKey   = "process"
)

// troubles are the problems of a project's process that the counters show.
var troubles = []struct{ counter, label, title, text string }{
	{"dispatch_ci_class_total", "infra", "CI loses its runners", "CI runs ended because the runner was lost, not because of the change."},
	{"dispatch_ci_watchdog_total", "", "CI runs are missing or do not end", "A pushed commit got no CI run, or the run did not end in time."},
	{"dispatch_ci_class_total", "inherited", "Tasks wait for a red base branch", "The checks of a task failed because they already failed on the base branch."},
	{"dispatch_ci_class_total", "own", "CI finds what the local checks did not", "Finished work failed in CI. The commands in `.fedor/project.json` may check less than CI does, or the instructions leave something out."},
}

// processFile is state/process.json.
type processFile struct {
	At   time.Time          `json:"at"`
	Seen map[string]float64 `json:"seen"`
}

// stepProcess opens one issue a day at most about the largest problem of the
// project's process. It starts no session, and the issue starts no work.
func (s *Service) stepProcess(ctx context.Context, in stepInput) {
	if !in.layers.Service.ProcessIssues || !in.githubOK || s.marked == nil || !in.holds(claims.RoleGeneral, s.me()) {
		return
	}
	var file processFile
	data, err := os.ReadFile(s.Dir.Process())
	if err == nil {
		err = json.Unmarshal(data, &file)
	}
	known := err == nil
	if known && s.now().Sub(file.At) < processEvery {
		return
	}
	seen := map[string]float64{}
	worst, most := -1, 0.0
	for i, trouble := range troubles {
		key := trouble.counter + "/" + trouble.label
		seen[key] = s.counters[trouble.counter][trouble.label]
		// A counter that starts again says nothing about the last day.
		if grown := seen[key] - file.Seen[key]; known && grown >= processLeast && grown > most {
			worst, most = i, grown
		}
	}
	if worst >= 0 && s.marked[processKey] == 0 {
		trouble := troubles[worst]
		body := fmt.Sprintf("%s\n\nThis happened %.0f times since %s. Fedor starts no work on this issue by itself, and opens no other one like it while this one is open.\n\n%s",
			trouble.text, most, file.At.UTC().Format(time.DateOnly), ingress.Marker(ingress.Key(processKey, "largest")))
		if _, err := in.client.CreateIssue(ctx, trouble.title, body); err != nil {
			s.logFailure(err)
			return
		}
	}
	s.logFailure(durable.WriteJSON(s.Dir.Process(), processFile{At: s.now(), Seen: seen}))
}

// readMarks finds the open issues that Fedor opened about the repository
// itself: the kind of the problem, and the number of the issue.
func (s *Service) readMarks(open []github.Issue) {
	s.marked = map[string]int{}
	for _, issue := range open {
		if kind, _, ok := strings.Cut(ingress.KeyOf(issue, s.github.Account().Name), ":"); ok {
			s.marked[kind] = issue.Number
		}
	}
}
