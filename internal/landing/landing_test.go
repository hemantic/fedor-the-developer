package landing

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
)

func TestLoadAndSave(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "queue.json")
	if queue, damaged, err := Load(path); err != nil || damaged || queue.Batch != nil {
		t.Fatal("a missing file is an empty queue")
	}
	batch := &Batch{State: Testing, Members: []Member{{Issue: 12}, {Issue: 40}}}
	if err := Save(path, Queue{Batch: batch}); err != nil {
		t.Fatal(err)
	}
	queue, damaged, err := Load(path)
	if err != nil || damaged || fmt.Sprint(queue.Batch.Issues()) != "[12 40]" {
		t.Fatalf("%+v %v", queue, err)
	}
}

func TestLoadDamaged(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "queue.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if queue, damaged, err := Load(path); err != nil || !damaged || queue.Batch != nil {
		t.Fatal("damaged")
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(path+".damaged"), os.MkdirAll(filepath.Join(path+".damaged", "x"), 0o755)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(path); err == nil {
		t.Fatal("the damaged file cannot be kept")
	}
	if _, _, err := Load(filepath.Dir(path)); err == nil {
		t.Fatal("a directory is not a queue")
	}
}

func same(t *testing.T, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestQueueFindsAnInteraction(t *testing.T) {
	t.Parallel()
	var queue Queue
	waiting := []int{1, 2, 3, 4, 5, 6}
	same(t, queue.Pick(waiting, "base"), "[1 2 3 4 5]")
	if !queue.Split([]int{1, 2, 3, 4, 5}, "base") {
		t.Fatal("the first failure")
	}
	same(t, queue.Pick(waiting, "base"), "[1 2 3]")
	push, whole := queue.Passed([]int{1, 2, 3})
	same(t, []any{push, whole}, "[false []]")
	same(t, queue.Pick(waiting, "base"), "[4 5]")
	push, whole = queue.Passed([]int{4, 5})
	same(t, []any{push, whole}, "[false [1 2 3 4 5]]")
	same(t, queue.Pick(waiting, "base"), "[1 2 3]")
	push, _ = queue.Passed([]int{1, 2, 3})
	if !push {
		t.Fatal("the first part goes ahead")
	}
	queue.Progress()
	same(t, queue.Pick([]int{4, 5, 6}, "next"), "[4 5 6]")
}

func TestQueueNarrowsAndGivesUp(t *testing.T) {
	t.Parallel()
	var queue Queue
	queue.Split([]int{1, 2, 3, 4}, "base")
	if !queue.Split([]int{1, 2}, "base") || queue.Failed != 1 {
		t.Fatal("a failing part is taken apart in the same round")
	}
	same(t, queue.Pick([]int{1, 2, 3, 4}, "base"), "[1]")
	same(t, queue.Pick([]int{1, 2, 3, 4}, "moved"), "[1 2 3 4]")
	queue.Split([]int{1, 2}, "base")
	same(t, queue.Pick([]int{2}, "base"), "[2]")
	queue.First = []int{9}
	same(t, queue.Pick([]int{2}, "base"), "[2]")
	queue.Split([]int{1, 2}, "base")
	queue.Trial = nil
	if queue.Split([]int{1, 2}, "base") {
		t.Fatal("too many failures")
	}
}

func TestReadPush(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Answer{
		"remote: error: GH013: Repository rule violations":   Refused,
		"! [rejected] main (fetch first)":                    Moved,
		"fatal: the remote end hung up unexpectedly":         Uncertain,
		"tests failed\nerror: failed to push some refs to x": Refused,
		"": Uncertain,
	} {
		if got := ReadPush(text); got != want {
			t.Fatalf("%q: %s", text, got)
		}
	}
}

func TestReadMerge(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Answer{
		"API rate limit exceeded (HTTP 403)":          Uncertain,
		"Head branch was modified (HTTP 409)":         Moved,
		"Repository rule violations found (HTTP 405)": Refused,
		"Pull Request is not mergeable (HTTP 405)":    Moved,
		"connection reset by peer":                    Uncertain,
	} {
		if got := ReadMerge(errors.New(text)); got != want {
			t.Fatalf("%q: %s", text, got)
		}
	}
	if ReadMerge(nil) != Done {
		t.Fatal("done")
	}
}

func TestMergeMethod(t *testing.T) {
	t.Parallel()
	same(t, []string{MergeMethod([]string{"merge", "squash"}, false), MergeMethod([]string{"merge", "squash"}, true), MergeMethod([]string{"merge"}, true)}, "[merge squash ]")
}

func TestVerdicts(t *testing.T) {
	t.Parallel()
	got := Verdicts([]github.Review{{Author: "a", State: github.ReviewChanges}, {Author: "a", State: "COMMENTED"}, {Author: "b", State: github.ReviewChanges}, {Author: "b", State: github.ReviewApproved}})
	same(t, []string{got["a"].State, got["b"].State}, "[CHANGES_REQUESTED APPROVED]")
}

func TestGate(t *testing.T) {
	t.Parallel()
	ship := config.Ship{
		ForbiddenPathPrefixes: []string{"config/"}, ForbiddenPathExact: []string{"Makefile"}, ForbiddenPathSubstrings: []string{"secret"},
		UIPathPrefixes: []string{"web/"}, TestPathPrefixes: []string{"tests/"}, DependencyFiles: []string{"go.sum"},
	}
	if got := Gate(ship, []string{"tests/a", "lib/a"}); len(got) != 0 {
		t.Fatal(got)
	}
	got := strings.Join(Gate(ship, []string{"config/a", "Makefile", "lib/secrets", "web/a", "go.sum"}), "; ")
	for _, want := range []string{"config/a", "Makefile", "lib/secrets", "web/a", "`go.sum` changes the dependencies", "no test changed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %s in %s", want, got)
		}
	}
}
