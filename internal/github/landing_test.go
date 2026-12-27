package github

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// calls records the requests and answers each with one refusal.
type calls struct {
	fakeGH
	refusal string
	seen    *[]string
}

func (c calls) Run(_ context.Context, _, _ string, args ...string) (proc.Result, error) {
	*c.seen = append(*c.seen, strings.Join(args, " "))
	if c.refusal != "" {
		return proc.Result{}, ferr.New(ferr.KindProcess, c.refusal)
	}
	return proc.Result{}, nil
}

func TestPullStateAndReviews(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := client(fakeGH{bodies: map[string]string{
		"pr view 30":           `{"state":"OPEN","isDraft":true,"headRefOid":"h","mergeStateStatus":"BEHIND"}`,
		"pulls/30/reviews":     `[{"id":5,"state":"APPROVED","body":"ok","commit_id":"h","user":{"login":"a"}}]`,
		"commits/h/check-runs": `{"check_runs":[{"name":"check","conclusion":"success"},{"name":"lint","conclusion":"failure"}]}`,
		"commits/h/status":     `{"statuses":[{"context":"deploy","state":"success"}]}`,
	}})
	view, err := c.PullState(ctx, 30)
	if err != nil || view.State != "OPEN" || !view.Draft || view.Merge != MergeBehind {
		t.Fatalf("%+v %v", view, err)
	}
	reviews, err := c.Reviews(ctx, 30)
	if err != nil || len(reviews) != 1 || reviews[0] != (Review{ID: 5, Author: "a", State: ReviewApproved, Body: "ok", Head: "h"}) {
		t.Fatalf("%+v %v", reviews, err)
	}
	passed, err := c.PassedChecks(ctx, "h")
	if err != nil || !passed["check"] || passed["lint"] || !passed["deploy"] {
		t.Fatalf("%v %v", passed, err)
	}
}

func TestChecksThatCountAsPassed(t *testing.T) {
	t.Parallel()
	c := client(fakeGH{bodies: map[string]string{
		"check-runs": `{"check_runs":[{"id":9,"name":"again","conclusion":"success"},{"id":1,"name":"again","conclusion":"failure"},{"id":2,"name":"docs","conclusion":"skipped"},{"id":3,"name":"size","conclusion":"neutral"},{"id":4,"name":"both","conclusion":"failure"}]}
{"check_runs":[{"id":5,"name":"second page","conclusion":"success"},{"id":6,"name":"running","conclusion":null}]}`,
		"/status": `{"statuses":[{"context":"both","state":"success"},{"context":"deploy","state":"success"}]}`,
	}})
	passed, err := c.PassedChecks(context.Background(), "h")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"again": true, "docs": true, "size": true, "both": false, "second page": true, "running": false, "deploy": true} {
		if passed[name] != want {
			t.Errorf("%s: %v", name, passed[name])
		}
	}
}

func TestLandingReadsThatFail(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runs := `{"check_runs":[]}`
	for name, c := range map[string]Client{
		"down":         client(fakeGH{fail: true}),
		"not JSON":     client(fakeGH{bodies: map[string]string{"": "", "pr view": "{", "reviews": "{", "check-runs": "{"}}),
		"bad statuses": client(fakeGH{bodies: map[string]string{"pr view": "{", "reviews": "{", "check-runs": runs, "/status": "{"}}),
	} {
		_, stateErr := c.PullState(ctx, 30)
		_, reviewsErr := c.Reviews(ctx, 30)
		_, checksErr := c.PassedChecks(ctx, "h")
		if stateErr == nil || reviewsErr == nil || checksErr == nil {
			t.Fatalf("%s: %v %v %v", name, stateErr, reviewsErr, checksErr)
		}
	}
	if _, err := client(fakeGH{}).PassedChecks(ctx, "h"); err == nil {
		t.Fatal("a list is not an answer")
	}
	noStatus := Client{Runner: onlyRuns{}, GH: "gh", Owner: "owner", Repo: "example-app"}
	if _, err := noStatus.PassedChecks(ctx, "h"); err == nil {
		t.Fatal("statuses were not read")
	}
}

type onlyRuns struct{ fakeGH }

func (onlyRuns) Run(_ context.Context, _, _ string, args ...string) (proc.Result, error) {
	if strings.Contains(args[1], "check-runs") {
		return proc.Result{Stdout: `{"check_runs":[]}`}, nil
	}
	return proc.Result{}, errors.New("down")
}

func TestLandingWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var seen []string
	c := Client{Runner: calls{seen: &seen}, GH: "gh", Owner: "owner", Repo: "example-app"}
	if err := errors.Join(c.MergePull(ctx, 30, "h", "squash"), c.ClosePull(ctx, 30), c.CommentPull(ctx, 30, "Look."), c.DropLabel(ctx, 30, "3. review")); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"pulls/30/merge -X PUT -f sha=h -f merge_method=squash", "pr close 30", "Look.", "issues/30/labels/3.%20review -X DELETE"} {
		if !strings.Contains(seen[i], want) {
			t.Fatalf("no %s in %s", want, seen[i])
		}
	}
	c.Runner = calls{seen: &seen, refusal: "Label does not exist (HTTP 404)"}
	if err := c.DropLabel(ctx, 30, "land"); err != nil {
		t.Fatal("the label is gone already")
	}
	c.Runner = calls{seen: &seen, refusal: "down"}
	if c.DropLabel(ctx, 30, "land") == nil {
		t.Fatal("down")
	}
}

func TestGuardDecidesAboutWrites(t *testing.T) {
	t.Parallel()
	refused := errors.New("another instance owns the task")
	number := 0
	client := Client{Runner: noFile{}, Owner: "o", Repo: "r", Guard: func(_ context.Context, about int, _ func() error) error {
		number = about
		return refused
	}}
	if err := client.Comment(context.Background(), 12, "text"); !errors.Is(err, refused) || number != 12 {
		t.Fatalf("%v %d", err, number)
	}
}
