package github

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

type fakeGH struct {
	fail   bool
	bodies map[string]string
}

func (f fakeGH) LookPath(string) (string, error) { return "gh", nil }

func (f fakeGH) Run(_ context.Context, _, name string, args ...string) (proc.Result, error) {
	if f.fail {
		return proc.Result{}, ferr.New(ferr.KindProcess, "down")
	}
	key := name + " " + strings.Join(args, " ")
	best := ""
	body := ""
	for prefix, candidate := range f.bodies {
		if strings.Contains(key, prefix) && len(prefix) >= len(best) {
			best = prefix
			body = candidate
		}
	}
	if best != "" {
		return proc.Result{Stdout: body}, nil
	}
	return proc.Result{Stdout: "[]"}, nil
}

func client(f fakeGH) Client {
	return Client{Runner: f, GH: "gh", Owner: "owner", Repo: "example-app"}
}

func TestReachableAndLabels(t *testing.T) {
	t.Parallel()

	ok := fakeGH{bodies: map[string]string{
		"repos/owner/example-app/labels": `[{"name":"go"},{"name":"blocked"}]`,
		"repos/owner/example-app":        `{"ok":true}`,
	}}
	c := client(ok)
	if !c.Reachable(context.Background()) {
		t.Fatal("reachable")
	}
	labels, err := c.Labels(context.Background())
	if err != nil || len(labels) != 2 || labels[0] != "go" {
		t.Fatalf("labels %v %v", labels, err)
	}
	down := client(fakeGH{fail: true})
	if down.Reachable(context.Background()) {
		t.Fatal("down")
	}
	if _, err := down.Labels(context.Background()); err == nil {
		t.Fatal("labels down")
	}
	bad := client(fakeGH{bodies: map[string]string{"labels": "not-json"}})
	if _, err := bad.Labels(context.Background()); err == nil {
		t.Fatal("bad labels")
	}
	empty := Client{}
	if empty.Reachable(context.Background()) {
		t.Fatal("no runner")
	}
	if (Client{GH: ""}).gh() != "gh" {
		t.Fatal("default gh")
	}
}

func TestIssuesAndIssue(t *testing.T) {
	t.Parallel()

	body := `[{"number":12,"title":"Fix login","body":"broken","state":"open","updated_at":"2026-12-25T00:00:00Z","created_at":"2026-12-24T00:00:00Z","labels":[{"name":"go"}],
		"user":{"login":"writer"},"assignees":[{"login":"operator"}],"issue_dependencies_summary":{"blocked_by":2}},
		{"number":30,"title":"Bump","body":null,"state":"open","user":{"login":"dependabot[bot]"},"pull_request":{"url":"x"},"issue_dependencies_summary":null}]`
	c := client(fakeGH{bodies: map[string]string{
		"issues?state=open": body,
		"issue view":        `{"number":12,"title":"Fix login","body":"broken","state":"OPEN","labels":[{"name":"go"}]}`,
	}})
	issues, err := c.Open(context.Background())
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	want := []Issue{
		{Number: 12, Title: "Fix login", Body: "broken", State: "open", Labels: []string{"go"}, UpdatedAt: at, CreatedAt: at.Add(-24 * time.Hour), Author: "writer", Assignees: []string{"operator"}, Blockers: 2},
		{Number: 30, Title: "Bump", State: "open", Author: Dependabot, Pull: true},
	}
	if err != nil || fmt.Sprint(issues) != fmt.Sprint(want) {
		t.Fatalf("issues %#v %v", issues, err)
	}
	issue, err := c.Issue(context.Background(), 12)
	if err != nil || issue.Title != "Fix login" {
		t.Fatalf("issue %#v %v", issue, err)
	}
	if _, err := client(fakeGH{fail: true}).Open(context.Background()); err == nil {
		t.Fatal("list down")
	}
	if _, err := client(fakeGH{bodies: map[string]string{"issues?state=open": "nope"}}).Open(context.Background()); err == nil {
		t.Fatal("bad list")
	}
	if _, err := (Client{}).Open(context.Background()); err == nil {
		t.Fatal("no runner list")
	}
	if _, err := client(fakeGH{fail: true}).Issue(context.Background(), 12); err == nil {
		t.Fatal("view down")
	}
	if _, err := client(fakeGH{bodies: map[string]string{"issue view": "nope"}}).Issue(context.Background(), 12); err == nil {
		t.Fatal("bad view")
	}
	if _, err := (Client{}).Issue(context.Background(), 12); err == nil {
		t.Fatal("no runner view")
	}
	if HasLabel([]string{"go"}, "land") {
		t.Fatal("missing label")
	}
}

func TestCommentsEventsEdits(t *testing.T) {
	t.Parallel()

	c := client(fakeGH{bodies: map[string]string{
		"issues/12/comments": `[{"id":1,"body":"/go","created_at":"2026-12-25T00:00:00Z","user":{"login":"writer"}}]`,
		"pulls/9/comments":   `[{"id":2,"body":"nit","created_at":"2026-12-25T00:00:00Z","user":{"login":"writer"}}]`,
		"issues/12/events":   `[{"event":"labeled","actor":{"login":"writer"},"label":{"name":"go"}},{"event":"renamed","actor":{"login":"writer"},"rename":{"from":"One","to":"Two"}}]`,
	}})
	comments, err := c.Comments(context.Background(), 12)
	if err != nil || len(comments) != 1 || comments[0].Author != "writer" {
		t.Fatalf("comments %#v %v", comments, err)
	}
	review, err := c.ReviewComments(context.Background(), 9)
	if err != nil || len(review) != 1 || !review[0].Inline {
		t.Fatalf("review %#v %v", review, err)
	}
	events, err := c.Events(context.Background(), 12)
	if err != nil || len(events) != 2 || events[0].Actor != "writer" || events[1].From != "One" || events[1].To != "Two" {
		t.Fatalf("events %#v %v", events, err)
	}
}

func TestEditsAndLongTexts(t *testing.T) {
	t.Parallel()

	c := client(fakeGH{bodies: map[string]string{
		"graphql": `{"data":{"repository":{"issueOrPullRequest":{"userContentEdits":{"nodes":[{"editedAt":"2026-12-25T00:00:00Z","diff":"text","editor":{"login":"writer"}},{"editedAt":"2026-12-24T00:00:00Z","diff":null,"editor":null}]}}}}}`,
	}})
	if text := cut("ошибка", 3); text != "оши…" || cut("ошибка", 6) != "ошибка" {
		t.Fatal(text)
	}
	edits, err := c.Edits(context.Background(), 12)
	if err != nil || len(edits) != 2 || edits[0].Editor != "writer" || edits[0].Text != "text" || edits[0].Lost || !edits[1].Lost {
		t.Fatalf("edits %#v %v", edits, err)
	}
}

func TestCommentsEventsEditsErrors(t *testing.T) {
	t.Parallel()

	down := client(fakeGH{fail: true})
	mustErr(t, func() error { _, err := down.Comments(context.Background(), 12); return err })
	mustErr(t, func() error { _, err := down.ReviewComments(context.Background(), 9); return err })
	mustErr(t, func() error { _, err := down.Events(context.Background(), 12); return err })
	mustErr(t, func() error { _, err := down.Edits(context.Background(), 12); return err })
	mustErr(t, func() error { _, err := (Client{}).Edits(context.Background(), 12); return err })
	bad := client(fakeGH{bodies: map[string]string{
		"comments": "nope",
		"events":   "nope",
		"graphql":  "nope",
	}})
	mustErr(t, func() error { _, err := bad.Comments(context.Background(), 12); return err })
	mustErr(t, func() error { _, err := bad.ReviewComments(context.Background(), 9); return err })
	mustErr(t, func() error { _, err := bad.Events(context.Background(), 12); return err })
	mustErr(t, func() error { _, err := bad.Edits(context.Background(), 12); return err })
}

func TestBranchRunsLeaveOutForks(t *testing.T) {
	t.Parallel()
	c := client(fakeGH{bodies: map[string]string{"--branch main": `[{"databaseId":3,"event":"pull_request"},{"databaseId":2,"event":"pull_request_target"},{"databaseId":1,"event":"push"}]`}})
	runs, err := c.BranchRuns(context.Background(), "main", "Quality")
	if err != nil || len(runs) != 1 || runs[0].RunID != 1 {
		t.Fatalf("%+v %v", runs, err)
	}
}

func mustErr(t *testing.T, fn func() error) {
	t.Helper()
	if err := fn(); err == nil {
		t.Fatal("expected error")
	}
}

func TestWritesAndPulls(t *testing.T) {
	t.Parallel()

	c := client(fakeGH{bodies: map[string]string{
		"pr list":   `[{"number":9,"headRefName":"12-fix-login","headRefOid":"abc","isDraft":true,"merged":false,"state":"OPEN","body":"Fixes #12"}]`,
		"pr create": "https://github.com/owner/example-app/pull/9\n",
		"run list":  `[{"databaseId":3,"attempt":1,"headSha":"abc","status":"completed","conclusion":"success","event":"pull_request","workflowName":"Quality"}]`,
	}})
	ctx := context.Background()
	if err := c.AddLabel(ctx, 12, "1. claimed"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveLabel(ctx, 12, "go"); err != nil {
		t.Fatal(err)
	}
	if err := c.Comment(ctx, 12, "hello"); err != nil {
		t.Fatal(err)
	}
}

func TestPullsCreateAndRuns(t *testing.T) {
	t.Parallel()
	c := client(fakeGH{bodies: map[string]string{
		"pr list":   `[{"number":9,"headRefName":"12-fix-login","headRefOid":"abc","labels":[{"name":"land"}],"isDraft":true,"merged":false,"state":"OPEN","body":"Fixes #12"}]`,
		"pr create": "https://github.com/owner/example-app/pull/9\n",
		"run list":  `[{"databaseId":3,"attempt":1,"headSha":"abc","status":"completed","conclusion":"success","event":"pull_request","workflowName":"Quality"}]`,
	}})
	ctx := context.Background()
	pulls, err := c.Pulls(ctx, []string{"12-fix-login"})
	if err != nil || len(pulls) != 1 || !pulls[0].Draft || pulls[0].Attempt != 1 || !slices.Equal(pulls[0].Labels, []string{"land"}) {
		t.Fatalf("pulls %#v %v", pulls, err)
	}
	skipped, err := c.Pulls(ctx, []string{"other-branch"})
	if err != nil || len(skipped) != 0 {
		t.Fatalf("skipped %#v %v", skipped, err)
	}
	n, err := c.CreatePR(ctx, "t", "b", "12-fix-login", "main", true)
	if err != nil || n != 9 {
		t.Fatalf("create %d %v", n, err)
	}
	if err := c.SetDraft(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkReady(ctx, 9); err != nil {
		t.Fatal(err)
	}
	runs, err := c.Runs(ctx, "abc", "Quality")
	if err != nil || len(runs) != 1 || runs[0].Conclusion != "success" {
		t.Fatalf("runs %#v %v", runs, err)
	}
}

func TestParsePRNumber(t *testing.T) {
	t.Parallel()
	if parsePRNumber("12") != 12 {
		t.Fatal("numeric pr")
	}
}

func TestRerunAndDispatch(t *testing.T) {
	t.Parallel()
	c := client(fakeGH{bodies: map[string]string{}})
	ctx := context.Background()
	if err := c.Rerun(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if err := c.Dispatch(ctx, "Quality", "12-fix-login"); err != nil {
		t.Fatal(err)
	}
	if err := (Client{}).Rerun(ctx, 3); err == nil {
		t.Fatal("rerun runner")
	}
	if err := (Client{}).Dispatch(ctx, "Quality", "main"); err == nil {
		t.Fatal("dispatch runner")
	}
}

func TestWritesAndPullsErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	down := client(fakeGH{fail: true})
	mustClientDown(t, down, ctx)
	mustClientDown(t, Client{}, ctx)
	bad := client(fakeGH{bodies: map[string]string{"pr list": "nope", "run list": "nope"}})
	mustErr(t, func() error { _, err := bad.Pulls(ctx, []string{"x"}); return err })
	mustErr(t, func() error { _, err := bad.Runs(ctx, "abc", "Quality"); return err })
}

func TestMergedPullAndPendingRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	merged := client(fakeGH{bodies: map[string]string{
		"pr list":  `[{"number":8,"headRefName":"12-fix-login","headRefOid":"def","isDraft":false,"merged":true,"state":"MERGED"}]`,
		"run list": `[{"databaseId":1,"attempt":1,"headSha":"abc","status":"in_progress","conclusion":"","event":"push","workflowName":""}]`,
	}})
	pulls, err := merged.Pulls(ctx, []string{"12-fix-login", "other"})
	if err != nil || len(pulls) != 1 || !pulls[0].Merged || pulls[0].Open {
		t.Fatalf("merged %#v %v", pulls, err)
	}
	runs, err := merged.Runs(ctx, "abc", "Quality")
	if err != nil || runs[0].Workflow != "Quality" || runs[0].Conclusion != "in_progress" {
		t.Fatalf("pending %#v %v", runs, err)
	}
	n, err := client(fakeGH{bodies: map[string]string{"pr create": "11"}}).CreatePR(ctx, "t", "b", "h", "main", false)
	if err != nil || n != 11 {
		t.Fatalf("plain create %d %v", n, err)
	}
}

func TestCanWriteAndBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ok := client(fakeGH{bodies: map[string]string{
		"repos/owner/example-app":               `{"permissions":{"admin":false,"push":true}}`,
		"repos/owner/example-app/branches/main": `{"protected":false}`,
	}})
	can, err := ok.CanWrite(ctx)
	if err != nil || !can {
		t.Fatalf("write %v %v", can, err)
	}
	exists, err := ok.BranchExists(ctx, "main")
	if err != nil || !exists {
		t.Fatalf("branch %v %v", exists, err)
	}
	admin := client(fakeGH{bodies: map[string]string{"repos/owner/example-app": `{"permissions":{"admin":true,"push":false}}`}})
	can, err = admin.CanWrite(ctx)
	if err != nil || !can {
		t.Fatalf("admin %v %v", can, err)
	}
	if _, err := (Client{}).CanWrite(ctx); err == nil {
		t.Fatal("write runner")
	}
	if _, err := (Client{}).BranchExists(ctx, "main"); err == nil {
		t.Fatal("branch runner")
	}
	if _, err := ok.BranchExists(ctx, ""); err == nil {
		t.Fatal("empty branch")
	}
}

func TestWorkflowsRunsAndJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ok := client(fakeGH{bodies: map[string]string{
		"repos/owner/example-app/actions/workflows":                                   `{"workflows":[{"name":"CI","path":".github/workflows/ci.yml"}]}`,
		"run list --repo owner/example-app --workflow CI --limit 1 --json databaseId": `[{"databaseId":9}]`,
		"--json jobs": `{"jobs":[{"name":"check"}]}`,
	}})
	flows, err := ok.Workflows(ctx)
	if err != nil || len(flows) != 1 || flows[0].Name != "CI" {
		t.Fatalf("workflows %#v %v", flows, err)
	}
	id, err := ok.LatestRunID(ctx, "CI")
	if err != nil || id != 9 {
		t.Fatalf("run %d %v", id, err)
	}
	jobs, err := ok.JobNames(ctx, 9)
	if err != nil || len(jobs) != 1 || jobs[0] != "check" {
		t.Fatalf("jobs %#v %v", jobs, err)
	}
	empty := client(fakeGH{bodies: map[string]string{
		"repos/owner/example-app/actions/workflows":                                   "[]",
		"run list --repo owner/example-app --workflow CI --limit 1 --json databaseId": `[]`,
	}})
	flows, err = empty.Workflows(ctx)
	if err != nil || len(flows) != 0 {
		t.Fatalf("empty workflows %#v %v", flows, err)
	}
	id, err = empty.LatestRunID(ctx, "CI")
	if err != nil || id != 0 {
		t.Fatalf("no run %d %v", id, err)
	}
}

func TestWriteWorkflowErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	if _, err := (Client{}).Workflows(ctx); err == nil {
		t.Fatal("workflows runner")
	}
	if _, err := (Client{}).LatestRunID(ctx, "CI"); err == nil {
		t.Fatal("run runner")
	}
	if _, err := (Client{}).JobNames(ctx, 1); err == nil {
		t.Fatal("jobs runner")
	}
	bad := client(fakeGH{bodies: map[string]string{
		"repos/owner/example-app":                   "nope",
		"repos/owner/example-app/actions/workflows": "nope",
		"run list":    "nope",
		"--json jobs": "nope",
	}})
	mustErr(t, func() error { _, err := bad.CanWrite(ctx); return err })
	mustErr(t, func() error { _, err := bad.Workflows(ctx); return err })
	mustErr(t, func() error { _, err := bad.LatestRunID(ctx, "CI"); return err })
	mustErr(t, func() error { _, err := bad.JobNames(ctx, 1); return err })
	down := client(fakeGH{fail: true})
	mustErr(t, func() error { _, err := down.CanWrite(ctx); return err })
	mustErr(t, func() error { _, err := down.BranchExists(ctx, "main"); return err })
	mustErr(t, func() error { _, err := down.Workflows(ctx); return err })
	mustErr(t, func() error { _, err := down.LatestRunID(ctx, "CI"); return err })
	mustErr(t, func() error { _, err := down.JobNames(ctx, 1); return err })
}

func mustClientDown(t *testing.T, c Client, ctx context.Context) {
	t.Helper()
	mustErr(t, func() error { _, err := c.BranchRuns(ctx, "main", "Quality"); return err })
	mustErr(t, func() error { return c.AddLabel(ctx, 12, "go") })
	mustErr(t, func() error { return c.RemoveLabel(ctx, 12, "go") })
	mustErr(t, func() error { return c.Comment(ctx, 12, "x") })
	mustErr(t, func() error { _, err := c.Pulls(ctx, []string{"x"}); return err })
	mustErr(t, func() error { _, err := c.CreatePR(ctx, "t", "b", "h", "main", false); return err })
	mustErr(t, func() error { _, err := c.CreateIssue(ctx, "t", "b"); return err })
	mustErr(t, func() error { return c.SetDraft(ctx, 9) })
	mustErr(t, func() error { return c.MarkReady(ctx, 9) })
	mustErr(t, func() error { _, err := c.Runs(ctx, "abc", "Quality"); return err })
	mustErr(t, func() error { return c.Rerun(ctx, 3) })
	mustErr(t, func() error { return c.Dispatch(ctx, "Quality", "main") })
}

func TestJobsAndLogs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := client(fakeGH{bodies: map[string]string{
		"run view 3 --repo owner/example-app --json jobs":  `{"jobs":[{"name":"check","conclusion":"failure","steps":[{"conclusion":"failure"}]},{"name":"lint","conclusion":"failure","steps":[{"conclusion":"success"},{"conclusion":"cancelled"}]}]}`,
		"run view 3 --repo owner/example-app --log-failed": "format failed",
	}})
	jobs, err := c.Jobs(ctx, 3)
	if err != nil || len(jobs) != 2 || jobs[0].LostRunner || !jobs[1].LostRunner {
		t.Fatalf("jobs %v %v", jobs, err)
	}
	if names, err := c.JobNames(ctx, 3); err != nil || len(names) != 2 || names[1] != "lint" {
		t.Fatalf("names %v %v", names, err)
	}
	if logs, err := c.FailedLogs(ctx, 3); err != nil || logs != "format failed" {
		t.Fatalf("logs %q %v", logs, err)
	}
	for name, broken := range map[string]Client{"no runner": {}, "down": client(fakeGH{fail: true}), "bad": client(fakeGH{bodies: map[string]string{"--json jobs": "nope"}})} {
		if _, err := broken.Jobs(ctx, 3); err == nil {
			t.Fatal(name)
		}
		if _, err := broken.JobNames(ctx, 3); err == nil {
			t.Fatal(name)
		}
	}
	if _, err := (Client{}).FailedLogs(ctx, 3); err == nil {
		t.Fatal("no runner logs")
	}
	if _, err := client(fakeGH{fail: true}).FailedLogs(ctx, 3); err == nil {
		t.Fatal("logs down")
	}
}

func TestRepositoryFactsAndWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := client(fakeGH{bodies: map[string]string{
		"api repos/owner/example-app": `{"id":42,"default_branch":"trunk"}`,
	}})
	if id, err := c.RepositoryID(ctx); err != nil || id != "42" {
		t.Fatalf("id %q %v", id, err)
	}
	if branch, err := c.DefaultBranch(ctx); err != nil || branch != "trunk" {
		t.Fatalf("branch %q %v", branch, err)
	}
	if c.CreateLabel(ctx, "go", "5319e7", "") != nil || c.CloseIssue(ctx, 12) != nil {
		t.Fatal("writes")
	}
	for name, broken := range map[string]Client{"down": client(fakeGH{fail: true}), "bad": client(fakeGH{bodies: map[string]string{"api": "nope"}}), "empty": client(fakeGH{bodies: map[string]string{"api": "{}"}})} {
		if _, err := broken.RepositoryID(ctx); err == nil {
			t.Fatal(name + " id")
		}
		if _, err := broken.DefaultBranch(ctx); err == nil {
			t.Fatal(name + " branch")
		}
	}
	if (Client{}).CloseIssue(ctx, 12) == nil {
		t.Fatal("no runner")
	}
}

func TestWorkflowMatches(t *testing.T) {
	t.Parallel()
	workflow := Workflow{Name: "Tests", Path: ".github/workflows/ci.yml"}
	for name, want := range map[string]bool{"Tests": true, "ci.yml": true, "ci": true, "i.yml": false, "": false} {
		if workflow.Matches(name) != want {
			t.Fatal(name)
		}
	}
}

type missingLabel struct{ fakeGH }

func (missingLabel) Run(context.Context, string, string, ...string) (proc.Result, error) {
	return proc.Result{}, ferr.New(ferr.KindProcess, "failed to update: 'go' not found")
}

func TestRemovingUnknownLabelIsDone(t *testing.T) {
	t.Parallel()
	c := Client{Runner: missingLabel{}, Owner: "owner", Repo: "example-app"}
	if err := c.RemoveLabel(context.Background(), 12, "go"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveLabel(context.Background(), 12, "land"); err == nil {
		t.Fatal("another label is a failure")
	}
}

func TestCreateIssue(t *testing.T) {
	t.Parallel()
	created := client(fakeGH{bodies: map[string]string{"issue create": "https://github.com/owner/example-app/issues/14\n"}})
	if number, err := created.CreateIssue(context.Background(), "t", "b"); err != nil || number != 14 {
		t.Fatalf("issue %d %v", number, err)
	}
}

func TestFile(t *testing.T) {
	t.Parallel()
	c := client(fakeGH{bodies: map[string]string{"contents/docs/a%20b.md?ref=release%2F1": "text"}})
	if text, ok, err := c.File(context.Background(), "release/1", "docs/a b.md"); text != "text" || !ok || err != nil {
		t.Fatal(text, ok, err)
	}
	if _, ok, err := (Client{Runner: noFile{}}).File(context.Background(), "main", "x"); ok || err != nil {
		t.Fatal("a missing file is an answer")
	}
	if _, ok, err := client(fakeGH{fail: true}).File(context.Background(), "main", "x"); ok || err == nil {
		t.Fatal("no answer is an error")
	}
}

type noFile struct{ fakeGH }

func (noFile) Run(context.Context, string, string, ...string) (proc.Result, error) {
	return proc.Result{}, ferr.New(ferr.KindProcess, "gh failed: gh: Not Found (HTTP 404)")
}

func TestBlockedBy(t *testing.T) {
	t.Parallel()
	body := `[{"number":5,"state":"open","repository_url":"https://api.github.com/repos/owner/example-app"},
		{"number":6,"state":"closed","repository_url":"https://api.github.com/repos/owner/example-app"},
		{"number":7,"state":"open","repository_url":"https://api.github.com/repos/owner/other"}]`
	names, err := client(fakeGH{bodies: map[string]string{"issues/12/dependencies/blocked_by": body}}).BlockedBy(context.Background(), 12)
	if err != nil || strings.Join(names, " ") != "#5 owner/other#7" {
		t.Fatalf("%v %v", names, err)
	}
	for _, runner := range []fakeGH{{fail: true}, {bodies: map[string]string{"blocked_by": "nope"}}} {
		if _, err := client(runner).BlockedBy(context.Background(), 12); err == nil {
			t.Fatal("no answer")
		}
	}
}

func TestLinked(t *testing.T) {
	t.Parallel()
	answer := func(branches, pulls int) fakeGH {
		return fakeGH{bodies: map[string]string{"graphql": fmt.Sprintf(`{"data":{"repository":{"issue":{"linkedBranches":{"totalCount":%d},"closedByPullRequestsReferences":{"totalCount":%d}}}}}`, branches, pulls)}}
	}
	for want, runners := range map[bool][]fakeGH{true: {answer(1, 0), answer(0, 2)}, false: {answer(0, 0)}} {
		for _, runner := range runners {
			if got, err := client(runner).Linked(context.Background(), 12); err != nil || got != want {
				t.Fatalf("%v %v", got, err)
			}
		}
	}
	for _, runner := range []fakeGH{{fail: true}, {bodies: map[string]string{"graphql": "{}"}}} {
		if _, err := client(runner).Linked(context.Background(), 12); err == nil {
			t.Fatal("an unknown answer passed")
		}
	}
}

func TestAMergedPullRequestIsClosed(t *testing.T) {
	t.Parallel()
	issue, err := client(fakeGH{bodies: map[string]string{"issue view": `{"number":30,"state":"MERGED"}`}}).Issue(context.Background(), 30)
	if err != nil || issue.State != "closed" {
		t.Fatalf("%+v %v", issue, err)
	}
}

func TestHasLabel(t *testing.T) {
	t.Parallel()
	if !HasLabel([]string{"a", "go"}, "go") || HasLabel(nil, "go") {
		t.Fatal("wrong labels")
	}
}

func TestChangedAndStart(t *testing.T) {
	t.Parallel()
	c := client(fakeGH{bodies: map[string]string{
		"state=all":                  `[{"number":1,"state":"closed","state_reason":"not_planned","closed_at":"2026-12-25T00:00:00Z","author_association":"MEMBER"}]`,
		"since=2026-12-24T00:00:00Z": `[]`,
	}})
	issues, err := c.Changed(context.Background(), time.Time{})
	if err != nil || len(issues) != 1 || !issues[0].Member || issues[0].Reason != "not_planned" || issues[0].ClosedAt.IsZero() {
		t.Fatal(issues, err)
	}
	if issues, err := c.Changed(context.Background(), time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)); err != nil || len(issues) != 0 {
		t.Fatal(issues, err)
	}
	if c.EditComment(context.Background(), 5, "x") != nil || c.Start(context.Background(), 1, "/go") != nil {
		t.Fatal("write")
	}
}
