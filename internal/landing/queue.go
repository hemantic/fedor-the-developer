// Package landing decides what may be merged and in which order. It asks
// nobody: the loop reads GitHub and carries the decisions out.
package landing

import (
	"encoding/json"
	"os"
	"slices"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// Branch is where the queue pushes a candidate for CI.
const Branch = "merge-queue"

const (
	// BatchSize is how many tasks one candidate joins.
	BatchSize = 5
	// Rounds is how many failed batches in a row the queue takes apart before
	// it asks a person.
	Rounds = 3
)

// State is what a batch waits for.
type State string

const (
	// Building means the candidate is being merged and pushed for CI.
	Building State = "building"
	// Testing means CI runs on the candidate.
	Testing State = "testing"
	// Pushing means the candidate is on its way to the base branch.
	Pushing State = "pushing"
)

// Member is one task of a batch at the exact revision that is tested.
type Member struct {
	Issue  int    `json:"issue"`
	PR     int    `json:"pr"`
	Head   string `json:"head"`
	Branch string `json:"branch"`
	// Generation is the ownership that the claim had.
	Generation int `json:"generation"`
}

// Batch is one candidate and what it was built from.
type Batch struct {
	State     State     `json:"state"`
	Base      string    `json:"base"`
	Policy    string    `json:"policy"`
	Members   []Member  `json:"members"`
	Candidate string    `json:"candidate"`
	Since     time.Time `json:"since"`
	RunID     int       `json:"runId"`
	Tries     int       `json:"tries"`
}

// Issues names the tasks of the batch.
func (b Batch) Issues() []int {
	var out []int
	for _, member := range b.Members {
		out = append(out, member.Issue)
	}
	return out
}

// Trial looks for the cause of a failed batch. Its parts are tested on the
// same base, and nothing is pushed until it ends.
type Trial struct {
	Base    string  `json:"base"`
	Whole   []int   `json:"whole"`
	Pending [][]int `json:"pending"`
	Green   [][]int `json:"green"`
}

// Queue is the durable state of the merge queue. The tasks that wait are in
// the slot registry, so a lost file costs one batch and no request.
type Queue struct {
	Batch *Batch `json:"batch,omitempty"`
	Trial *Trial `json:"trial,omitempty"`
	// First is the part that goes ahead after its batch failed as a whole.
	First []int `json:"first,omitempty"`
	// Failed counts the batches taken apart since the last progress.
	Failed int `json:"failed,omitempty"`
	// Broken counts the attempts to build a candidate that did not work.
	Broken int `json:"broken,omitempty"`
}

// Read reads the queue without changing it, for a status. The second value
// says that the file is damaged.
func Read(path string) (Queue, bool, error) {
	var queue Queue
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return queue, false, nil
	}
	if err != nil {
		return queue, false, ferr.Wrap(ferr.KindIO, "read queue", err)
	}
	if json.Unmarshal(data, &queue) != nil {
		return Queue{}, true, nil
	}
	return queue, false, nil
}

// Load reads the queue. A damaged file is kept aside and reported, and the
// queue is built again from the tasks that wait.
func Load(path string) (Queue, bool, error) {
	queue, damaged, err := Read(path)
	if !damaged {
		return queue, false, err
	}
	if err := os.Rename(path, path+".damaged"); err != nil {
		return Queue{}, true, ferr.Wrap(ferr.KindIO, "keep damaged queue", err)
	}
	return Queue{}, true, nil
}

// Save writes the queue.
func Save(path string, queue Queue) error { return durable.WriteJSON(path, queue) }

// Pick names the tasks of the next batch. waiting is in the order of the
// requests.
func (q *Queue) Pick(waiting []int, base string) []int {
	stays := func(issue int) bool { return slices.Contains(waiting, issue) }
	if q.Trial != nil && (q.Trial.Base != base || !every(q.Trial.Whole, stays)) {
		q.Trial = nil
	}
	if q.Trial != nil {
		return q.Trial.Pending[0]
	}
	if len(q.First) > 0 && every(q.First, stays) {
		return q.First
	}
	q.First = nil
	return waiting[:min(len(waiting), BatchSize)]
}

func every(items []int, ok func(int) bool) bool {
	return !slices.ContainsFunc(items, func(item int) bool { return !ok(item) })
}

// Passed records green checks of the batch. push reports that the candidate
// may go to the base branch. interaction names the tasks that pass in parts
// and fail together.
func (q *Queue) Passed(issues []int) (push bool, interaction []int) {
	if q.Trial == nil {
		return true, nil
	}
	q.Trial.Green = append(q.Trial.Green, issues)
	q.Trial.Pending = q.Trial.Pending[1:]
	if len(q.Trial.Pending) > 0 {
		return false, nil
	}
	whole := q.Trial.Whole
	q.First = q.Trial.Green[0]
	q.Trial = nil
	return false, whole
}

// Split takes a failed batch of several tasks apart. It reports false when the
// queue failed too many times without progress.
func (q *Queue) Split(issues []int, base string) bool {
	q.First = nil
	half := (len(issues) + 1) / 2
	parts := [][]int{issues[:half], issues[half:]}
	if q.Trial != nil {
		// Only the smallest failing part can show an interaction.
		q.Trial = &Trial{Base: base, Whole: issues, Pending: parts}
		return true
	}
	q.Failed++
	if q.Failed > Rounds {
		return false
	}
	q.Trial = &Trial{Base: base, Whole: issues, Pending: parts}
	return true
}

// Progress forgets the failures, because a task landed or left the queue.
func (q *Queue) Progress() {
	q.Trial, q.First, q.Failed, q.Broken = nil, nil, 0, 0
}
