package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/diagnose"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// Client talks to one GitHub repository through gh.
type Client struct {
	Runner proc.Runner
	GH     string
	Owner  string
	Repo   string
	// Guard runs every write to an issue or a pull request, so an instance
	// changes only what it owns.
	Guard func(ctx context.Context, number int, write func() error) error
}

// Issue is one GitHub issue the dispatcher observes.
type Issue struct {
	Number    int
	Title     string
	Body      string
	Labels    []string
	State     string
	UpdatedAt time.Time
	CreatedAt time.Time
	Author    string
	Assignees []string
	// Blockers counts the open issues that block this one.
	Blockers int
	// Pull means that the number belongs to a pull request.
	Pull bool
	// Member means that its author works on the repository. ClosedAt and Reason
	// say when and why it was closed.
	Member   bool
	ClosedAt time.Time
	Reason   string
}

// Dependabot is the account that opens dependency updates.
const Dependabot = "dependabot[bot]"

// Comment is one issue or pull-request comment.
type Comment struct {
	ID        int
	Author    string
	Body      string
	CreatedAt time.Time
	Inline    bool
	Path      string
	Line      int
}

func (c Client) gh() string {
	if strings.TrimSpace(c.GH) == "" {
		return "gh"
	}
	return c.GH
}

func (c Client) repo() string {
	return c.Owner + "/" + c.Repo
}

// edit runs one gh command that changes the issue or pull request number.
func (c Client) edit(ctx context.Context, number int, args ...string) error {
	if c.Runner == nil {
		return ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	write := func() error {
		_, err := c.Runner.Run(ctx, "", c.gh(), args...)
		return err
	}
	if c.Guard == nil {
		return write()
	}
	return c.Guard(ctx, number, write)
}

func (c Client) api(ctx context.Context, path string, args ...string) (string, error) {
	if c.Runner == nil {
		return "", ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	all := append([]string{"api", path}, args...)
	result, err := c.Runner.Run(ctx, "", c.gh(), all...)
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// Reachable reports whether GitHub answered a cheap request.
func (c Client) Reachable(ctx context.Context) bool {
	_, err := c.api(ctx, "repos/"+c.repo())
	return err == nil
}

// Labels returns the repository label names. A failed request is an error.
func (c Client) Labels(ctx context.Context) ([]string, error) {
	body, err := c.api(ctx, "repos/"+c.repo()+"/labels", "--paginate")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "labels", err)
	}
	names := make([]string, 0, len(raw))
	for _, item := range raw {
		names = append(names, item.Name)
	}
	return names, nil
}

type user struct {
	Login string `json:"login"`
}

// Open lists every open issue and pull request, the oldest first.
func (c Client) Open(ctx context.Context) ([]Issue, error) {
	return c.issues(ctx, "state=open&sort=created&direction=asc")
}

// Changed lists the open and the closed ones that changed since a moment, or
// all of them.
func (c Client) Changed(ctx context.Context, since time.Time) ([]Issue, error) {
	query := "state=all&sort=created&direction=asc"
	if !since.IsZero() {
		query += "&since=" + since.UTC().Format(time.RFC3339)
	}
	return c.issues(ctx, query)
}

func (c Client) issues(ctx context.Context, query string) ([]Issue, error) {
	body, err := c.api(ctx, "repos/"+c.repo()+"/issues?"+query+"&per_page=100", "--paginate")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		issueJSON
		UpdatedAt    time.Time `json:"updated_at"`
		CreatedAt    time.Time `json:"created_at"`
		User         user      `json:"user"`
		Assignees    []user    `json:"assignees"`
		Pull         *struct{} `json:"pull_request"`
		Association  string    `json:"author_association"`
		ClosedAt     time.Time `json:"closed_at"`
		Reason       string    `json:"state_reason"`
		Dependencies struct {
			BlockedBy int `json:"blocked_by"`
		} `json:"issue_dependencies_summary"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "issues", err)
	}
	out := make([]Issue, 0, len(raw))
	for _, item := range raw {
		issue := item.issue()
		issue.UpdatedAt, issue.CreatedAt, issue.Author = item.UpdatedAt, item.CreatedAt, item.User.Login
		issue.Blockers, issue.Pull = item.Dependencies.BlockedBy, item.Pull != nil
		issue.ClosedAt, issue.Reason = item.ClosedAt, item.Reason
		issue.Member = slices.Contains([]string{"OWNER", "MEMBER", "COLLABORATOR"}, item.Association)
		for _, person := range item.Assignees {
			issue.Assignees = append(issue.Assignees, person.Login)
		}
		out = append(out, issue)
	}
	return out, nil
}

// BlockedBy names the open issues that block one issue, as far as this
// account can read them.
func (c Client) BlockedBy(ctx context.Context, number int) ([]string, error) {
	body, err := c.api(ctx, fmt.Sprintf("repos/%s/issues/%d/dependencies/blocked_by", c.repo(), number), "--paginate")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number     int    `json:"number"`
		State      string `json:"state"`
		Repository string `json:"repository_url"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "blocking issues", err)
	}
	var out []string
	for _, item := range raw {
		_, repo, _ := strings.Cut(item.Repository, "/repos/")
		if repo == c.repo() {
			repo = ""
		}
		if item.State == "open" {
			out = append(out, fmt.Sprintf("%s#%d", repo, item.Number))
		}
	}
	return out, nil
}

// Linked reports whether GitHub links a branch or a pull request to an issue.
func (c Client) Linked(ctx context.Context, number int) (bool, error) {
	query := fmt.Sprintf(`query { repository(owner:%q, name:%q) { issue(number:%d) { linkedBranches(first:1) { totalCount } closedByPullRequestsReferences(first:1, includeClosedPrs:true) { totalCount } } } }`, c.Owner, c.Repo, number)
	body, err := c.api(ctx, "graphql", "-f", "query="+query)
	if err != nil {
		return false, err
	}
	type count struct {
		Total *int `json:"totalCount"`
	}
	var raw struct {
		Data struct {
			Repository struct {
				Issue struct {
					Branches count `json:"linkedBranches"`
					Pulls    count `json:"closedByPullRequestsReferences"`
				} `json:"issue"`
			} `json:"repository"`
		} `json:"data"`
	}
	err = json.Unmarshal([]byte(body), &raw)
	branches, pulls := raw.Data.Repository.Issue.Branches.Total, raw.Data.Repository.Issue.Pulls.Total
	if err != nil || branches == nil || pulls == nil {
		return false, ferr.New(ferr.KindProcess, "GitHub did not say what is linked to the issue")
	}
	return *branches+*pulls > 0, nil
}

// RepositoryID is the identity of the repository, which survives a rename.
func (c Client) RepositoryID(ctx context.Context) (string, error) {
	body, err := c.api(ctx, "repos/"+c.repo())
	if err != nil {
		return "", err
	}
	var raw struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil || raw.ID == 0 {
		return "", ferr.New(ferr.KindProcess, "GitHub returned no repository id")
	}
	return strconv.FormatInt(raw.ID, 10), nil
}

// CreateLabel adds one label to the repository.
func (c Client) CreateLabel(ctx context.Context, name, color, about string) error {
	_, err := c.Runner.Run(ctx, "", c.gh(), "label", "create", name, "--repo", c.repo(), "--color", color, "--description", about)
	return err
}

// CloseIssue closes one issue. GitHub closes it by itself only when the pull
// request merges into the default branch.
func (c Client) CloseIssue(ctx context.Context, number int) error {
	return c.edit(ctx, number, "issue", "close", strconv.Itoa(number), "--repo", c.repo())
}

// DefaultBranch returns the repository's default branch on GitHub.
func (c Client) DefaultBranch(ctx context.Context) (string, error) {
	body, err := c.api(ctx, "repos/"+c.repo())
	if err != nil {
		return "", err
	}
	var raw struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return "", ferr.Wrap(ferr.KindProcess, "repository", err)
	}
	if raw.DefaultBranch == "" {
		return "", ferr.New(ferr.KindProcess, "GitHub returned no default branch")
	}
	return raw.DefaultBranch, nil
}

type issueJSON struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	State     string    `json:"state"`
	UpdatedAt time.Time `json:"updatedAt"`
	Labels    []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

func (item issueJSON) issue() Issue {
	labels := make([]string, 0, len(item.Labels))
	for _, label := range item.Labels {
		labels = append(labels, label.Name)
	}
	return Issue{
		Number:    item.Number,
		Title:     item.Title,
		Body:      item.Body,
		Labels:    labels,
		State:     strings.ToLower(item.State),
		UpdatedAt: item.UpdatedAt,
	}
}

// Issue reads one issue.
func (c Client) Issue(ctx context.Context, number int) (Issue, error) {
	if c.Runner == nil {
		return Issue{}, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	result, err := c.Runner.Run(ctx, "", c.gh(), "issue", "view", strconv.Itoa(number), "--repo", c.repo(), "--json", "number,title,body,labels,state,updatedAt")
	if err != nil {
		return Issue{}, err
	}
	var raw issueJSON
	if err := json.Unmarshal([]byte(result.Stdout), &raw); err != nil {
		return Issue{}, ferr.Wrap(ferr.KindProcess, "issue", err)
	}
	issue := raw.issue()
	if issue.State == "merged" {
		// The number belongs to a pull request.
		issue.State = "closed"
	}
	return issue, nil
}

// Comments lists issue comments.
func (c Client) Comments(ctx context.Context, number int) ([]Comment, error) {
	body, err := c.api(ctx, fmt.Sprintf("repos/%s/issues/%d/comments", c.repo(), number), "--paginate")
	if err != nil {
		return nil, err
	}
	return parseComments(body, false)
}

// ReviewComments lists inline review comments of a pull request.
func (c Client) ReviewComments(ctx context.Context, number int) ([]Comment, error) {
	body, err := c.api(ctx, fmt.Sprintf("repos/%s/pulls/%d/comments", c.repo(), number), "--paginate")
	if err != nil {
		return nil, err
	}
	return parseComments(body, true)
}

func parseComments(body string, inline bool) ([]Comment, error) {
	var raw []struct {
		ID        int       `json:"id"`
		Path      string    `json:"path"`
		Line      int       `json:"line"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"created_at"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "comments", err)
	}
	out := make([]Comment, 0, len(raw))
	for _, item := range raw {
		out = append(out, Comment{ID: item.ID, Author: item.User.Login, Body: item.Body, CreatedAt: item.CreatedAt, Inline: inline, Path: item.Path, Line: item.Line})
	}
	return out, nil
}

// Events lists the events of an issue: labels, renames, and reopenings.
func (c Client) Events(ctx context.Context, number int) ([]access.Event, error) {
	body, err := c.api(ctx, fmt.Sprintf("repos/%s/issues/%d/events", c.repo(), number), "--paginate")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Event     string    `json:"event"`
		CreatedAt time.Time `json:"created_at"`
		Actor     struct {
			Login string `json:"login"`
		} `json:"actor"`
		Label struct {
			Name string `json:"name"`
		} `json:"label"`
		Rename struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"rename"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "events", err)
	}
	out := make([]access.Event, 0, len(raw))
	for _, item := range raw {
		out = append(out, access.Event{Kind: item.Event, Actor: item.Actor.Login, Label: item.Label.Name, At: item.CreatedAt, From: item.Rename.From, To: item.Rename.To})
	}
	return out, nil
}

// Edits returns the last versions of an issue text. The field that GitHub calls
// diff holds the whole text of a version. An edited issue also has its first
// version there, and one that nobody edited has none.
func (c Client) Edits(ctx context.Context, number int) ([]access.Edit, error) {
	if c.Runner == nil {
		return nil, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	query := fmt.Sprintf(`query { repository(owner:%q, name:%q) { issueOrPullRequest(number:%d) { ... on Issue { %[4]s } ... on PullRequest { %[4]s } } } }`, c.Owner, c.Repo, number, "userContentEdits(first:100) { nodes { editedAt diff editor { login } } }")
	result, err := c.Runner.Run(ctx, "", c.gh(), "api", "graphql", "-f", "query="+query)
	if err != nil {
		return nil, err
	}
	return parseEdits(result.Stdout)
}

func parseEdits(body string) ([]access.Edit, error) {
	var raw struct {
		Data struct {
			Repository struct {
				Issue struct {
					UserContentEdits struct {
						Nodes []struct {
							EditedAt time.Time `json:"editedAt"`
							Diff     *string   `json:"diff"`
							Editor   struct {
								Login string `json:"login"`
							} `json:"editor"`
						} `json:"nodes"`
					} `json:"userContentEdits"`
				} `json:"issueOrPullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "edits", err)
	}
	nodes := raw.Data.Repository.Issue.UserContentEdits.Nodes
	out := make([]access.Edit, 0, len(nodes))
	for _, node := range nodes {
		edit := access.Edit{Editor: node.Editor.Login, At: node.EditedAt, Lost: node.Diff == nil}
		if node.Diff != nil {
			edit.Text = *node.Diff
		}
		out = append(out, edit)
	}
	return out, nil
}

// AddLabel puts a label on an issue.
func (c Client) AddLabel(ctx context.Context, number int, label string) error {
	return c.edit(ctx, number, "issue", "edit", strconv.Itoa(number), "--repo", c.repo(), "--add-label", label)
}

// RemoveLabel removes a label from an issue.
func (c Client) RemoveLabel(ctx context.Context, number int, label string) error {
	err := c.edit(ctx, number, "issue", "edit", strconv.Itoa(number), "--repo", c.repo(), "--remove-label", label)
	if err != nil && strings.Contains(err.Error(), "'"+label+"' not found") {
		return nil
	}
	return err
}

// Comment posts a comment on an issue or pull request. Every comment of the
// dispatcher carries the agent marker, because it shares the operator's
// account and must not read its own text as an instruction.
func (c Client) Comment(ctx context.Context, number int, body string) error {
	body = cut(body, maxBody)
	if !strings.Contains(body, safety.AgentMarker) {
		body += "\n\n" + safety.AgentMarker
	}
	return c.edit(ctx, number, "issue", "comment", strconv.Itoa(number), "--repo", c.repo(), "--body", body)
}

// GitHub refuses a longer title and a longer text.
const (
	maxTitle = 250
	maxBody  = 60_000
)

func cut(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}

// EditComment replaces the text of one comment.
func (c Client) EditComment(ctx context.Context, id int, body string) error {
	_, err := c.api(ctx, fmt.Sprintf("repos/%s/issues/comments/%d", c.repo(), id), "--method", "PATCH", "-f", "body="+body+"\n\n"+safety.AgentMarker)
	return err
}

// Start gives the start command for a collected issue, because its repository
// lets the source start work. It is the only command that the dispatcher
// writes, so it carries no agent marker.
func (c Client) Start(ctx context.Context, number int, command string) error {
	return c.edit(ctx, number, "issue", "comment", strconv.Itoa(number), "--repo", c.repo(), "--body", command)
}

type pullJSON struct {
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Number  int    `json:"number"`
	HeadRef string `json:"headRefName"`
	HeadSHA string `json:"headRefOid"`
	Draft   bool   `json:"isDraft"`
	State   string `json:"state"`
	Title   string `json:"title"`
	URL     string `json:"url"`
}

// Pulls lists the pull requests of the named branches. The position of a
// branch in the list is its attempt number.
func (c Client) Pulls(ctx context.Context, branches []string) ([]safety.Pull, error) {
	if c.Runner == nil {
		return nil, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	var out []safety.Pull
	for i, branch := range branches {
		pulls, err := c.pullsOf(ctx, branch, i+1)
		if err != nil {
			return nil, err
		}
		out = append(out, pulls...)
	}
	return out, nil
}

func (c Client) pullsOf(ctx context.Context, branch string, attempt int) ([]safety.Pull, error) {
	result, err := c.Runner.Run(ctx, "", c.gh(), "pr", "list", "--repo", c.repo(), "--head", branch, "--state", "all", "--limit", "100", "--json", "number,title,url,headRefName,headRefOid,isDraft,state,labels")
	if err != nil {
		return nil, err
	}
	var raw []pullJSON
	if err := json.Unmarshal([]byte(result.Stdout), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "pulls", err)
	}
	var out []safety.Pull
	for _, item := range raw {
		if item.HeadRef != branch {
			continue
		}
		var labels []string
		for _, label := range item.Labels {
			labels = append(labels, label.Name)
		}
		out = append(out, safety.Pull{
			Labels:  labels,
			Number:  item.Number,
			Attempt: attempt,
			Head:    item.HeadSHA,
			URL:     item.URL,
			Draft:   item.Draft,
			Merged:  strings.EqualFold(item.State, "MERGED"),
			Open:    strings.EqualFold(item.State, "OPEN"),
		})
	}
	return out, nil
}

// CreateIssue opens an issue without labels, so it starts no work. It
// carries the agent marker, as a comment does.
func (c Client) CreateIssue(ctx context.Context, title, body string) (int, error) {
	if c.Runner == nil {
		return 0, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	result, err := c.Runner.Run(ctx, "", c.gh(), "issue", "create", "--repo", c.repo(), "--title", cut(title, maxTitle), "--body", body+"\n\n"+safety.AgentMarker)
	if err != nil {
		return 0, err
	}
	return parsePRNumber(result.Stdout), nil
}

// CreatePR opens a pull request. Draft is set when unfinished.
func (c Client) CreatePR(ctx context.Context, title, body, head, base string, draft bool) (int, error) {
	if c.Runner == nil {
		return 0, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	args := []string{"pr", "create", "--repo", c.repo(), "--title", cut(title, maxTitle), "--body", body, "--head", head, "--base", base}
	if draft {
		args = append(args, "--draft")
	}
	result, err := c.Runner.Run(ctx, "", c.gh(), args...)
	if err != nil {
		return 0, err
	}
	return parsePRNumber(result.Stdout), nil
}

func parsePRNumber(text string) int {
	text = strings.TrimSpace(text)
	if n, err := strconv.Atoi(text); err == nil {
		return n
	}
	parts := strings.Split(text, "/")
	n, _ := strconv.Atoi(parts[len(parts)-1])
	return n
}

// SetDraft converts a pull request to draft. Failure leaves the head alone.
func (c Client) SetDraft(ctx context.Context, number int) error {
	return c.edit(ctx, number, "pr", "ready", strconv.Itoa(number), "--repo", c.repo(), "--undo")
}

// MarkReady marks a finished pull request ready for review.
func (c Client) MarkReady(ctx context.Context, number int) error {
	return c.edit(ctx, number, "pr", "ready", strconv.Itoa(number), "--repo", c.repo())
}

// Rerun starts the identified workflow run again.
func (c Client) Rerun(ctx context.Context, runID int) error {
	if c.Runner == nil {
		return ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	_, err := c.Runner.Run(ctx, "", c.gh(), "run", "rerun", strconv.Itoa(runID), "--repo", c.repo())
	return err
}

// Dispatch starts the configured workflow on one ref.
func (c Client) Dispatch(ctx context.Context, workflow, ref string) error {
	if c.Runner == nil {
		return ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	_, err := c.Runner.Run(ctx, "", c.gh(), "workflow", "run", workflow, "--repo", c.repo(), "--ref", ref)
	return err
}

// Job is one job of a workflow run.
type Job struct {
	Name       string
	Conclusion string
	// LostRunner means the job failed although none of its steps did, so the
	// failure belongs to the provider and not to the tested code.
	LostRunner bool
}

// Jobs returns the jobs of one run with their conclusions.
func (c Client) Jobs(ctx context.Context, runID int) ([]Job, error) {
	if c.Runner == nil {
		return nil, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	result, err := c.Runner.Run(ctx, "", c.gh(), "run", "view", strconv.Itoa(runID), "--repo", c.repo(), "--json", "jobs")
	if err != nil {
		return nil, err
	}
	return parseJobs(result.Stdout)
}

func parseJobs(body string) ([]Job, error) {
	var raw struct {
		Jobs []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
			Steps      []struct {
				Conclusion string `json:"conclusion"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "jobs", err)
	}
	jobs := make([]Job, 0, len(raw.Jobs))
	for _, item := range raw.Jobs {
		failedSteps := 0
		for _, step := range item.Steps {
			if step.Conclusion == "failure" || step.Conclusion == "timed_out" {
				failedSteps++
			}
		}
		jobs = append(jobs, Job{
			Name:       item.Name,
			Conclusion: item.Conclusion,
			LostRunner: item.Conclusion == "failure" && len(item.Steps) > 0 && failedSteps == 0,
		})
	}
	return jobs, nil
}

// FailedLogs returns the failed-step logs of one run.
func (c Client) FailedLogs(ctx context.Context, runID int) (string, error) {
	if c.Runner == nil {
		return "", ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	result, err := c.Runner.Run(ctx, "", c.gh(), "run", "view", strconv.Itoa(runID), "--repo", c.repo(), "--log-failed")
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// Runs lists workflow runs for one SHA, newest first.
func (c Client) Runs(ctx context.Context, sha, workflow string) ([]diagnose.Run, error) {
	return c.runs(ctx, "--commit", sha, workflow)
}

// BranchRuns lists workflow runs of one branch, newest first. GitHub finds runs
// by the name of the branch alone, so the pull request of a fork whose branch
// has the same name is there too. Such a run says nothing about this branch.
func (c Client) BranchRuns(ctx context.Context, branch, workflow string) ([]diagnose.Run, error) {
	runs, err := c.runs(ctx, "--branch", branch, workflow, "--limit", "100")
	return slices.DeleteFunc(runs, func(run diagnose.Run) bool { return strings.HasPrefix(run.Event, "pull_request") }), err
}

func (c Client) runs(ctx context.Context, by, value, workflow string, more ...string) ([]diagnose.Run, error) {
	if c.Runner == nil {
		return nil, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	args := append([]string{"run", "list", "--repo", c.repo(), by, value, "--workflow", workflow, "--json", "databaseId,attempt,headSha,status,conclusion,event"}, more...)
	result, err := c.Runner.Run(ctx, "", c.gh(), args...)
	if err != nil {
		return nil, err
	}
	return parseRuns(result.Stdout, workflow)
}

func parseRuns(body, workflow string) ([]diagnose.Run, error) {
	var raw []struct {
		DatabaseID int    `json:"databaseId"`
		Attempt    int    `json:"attempt"`
		HeadSHA    string `json:"headSha"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Event      string `json:"event"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "runs", err)
	}
	var out []diagnose.Run
	for _, item := range raw {
		conclusion := item.Conclusion
		if conclusion == "" {
			conclusion = item.Status
		}
		out = append(out, diagnose.Run{
			SHA:        item.HeadSHA,
			Workflow:   workflow,
			Event:      item.Event,
			RunID:      item.DatabaseID,
			AttemptID:  item.Attempt,
			Conclusion: conclusion,
		})
	}
	return out, nil
}

// CanWrite reports whether the logged-in account may push to the repository.
func (c Client) CanWrite(ctx context.Context) (bool, error) {
	body, err := c.api(ctx, "repos/"+c.repo())
	if err != nil {
		return false, err
	}
	var raw struct {
		Permissions struct {
			Admin bool `json:"admin"`
			Push  bool `json:"push"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return false, ferr.Wrap(ferr.KindProcess, "repository", err)
	}
	return raw.Permissions.Push || raw.Permissions.Admin, nil
}

// BranchExists reports whether the named branch is on GitHub.
func (c Client) BranchExists(ctx context.Context, branch string) (bool, error) {
	if strings.TrimSpace(branch) == "" {
		return false, ferr.New(ferr.KindProcess, "base branch is empty")
	}
	_, err := c.api(ctx, "repos/"+c.repo()+"/branches/"+branch)
	if err != nil {
		return false, err
	}
	return true, nil
}

// Workflow is one GitHub Actions workflow.
type Workflow struct {
	Name string
	Path string
}

// Matches reports whether name is the workflow's name or its file name.
func (w Workflow) Matches(name string) bool {
	file := w.Path[strings.LastIndex(w.Path, "/")+1:]
	return name == w.Name || name == file || name+".yml" == file || name+".yaml" == file
}

// Workflows lists Actions workflows. An empty list means the repository has none.
func (c Client) Workflows(ctx context.Context) ([]Workflow, error) {
	body, err := c.api(ctx, "repos/"+c.repo()+"/actions/workflows")
	if err != nil {
		return nil, err
	}
	return parseWorkflows(body)
}

func parseWorkflows(body string) ([]Workflow, error) {
	body = strings.TrimSpace(body)
	if body == "" || body == "[]" {
		return nil, nil
	}
	var wrap struct {
		Workflows []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"workflows"`
	}
	if err := json.Unmarshal([]byte(body), &wrap); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "workflows", err)
	}
	out := make([]Workflow, 0, len(wrap.Workflows))
	for _, item := range wrap.Workflows {
		out = append(out, Workflow{Name: item.Name, Path: item.Path})
	}
	return out, nil
}

// LatestRunID returns the newest run of one workflow, or 0 when none exist.
func (c Client) LatestRunID(ctx context.Context, workflow string) (int, error) {
	if c.Runner == nil {
		return 0, ferr.New(ferr.KindProcess, "gh runner is missing")
	}
	result, err := c.Runner.Run(ctx, "", c.gh(), "run", "list", "--repo", c.repo(), "--workflow", workflow, "--limit", "1", "--json", "databaseId")
	if err != nil {
		return 0, err
	}
	var raw []struct {
		DatabaseID int `json:"databaseId"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &raw); err != nil {
		return 0, ferr.Wrap(ferr.KindProcess, "runs", err)
	}
	if len(raw) == 0 {
		return 0, nil
	}
	return raw[0].DatabaseID, nil
}

// JobNames returns the job names of one run.
func (c Client) JobNames(ctx context.Context, runID int) ([]string, error) {
	jobs, err := c.Jobs(ctx, runID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(jobs))
	for _, job := range jobs {
		names = append(names, job.Name)
	}
	return names, nil
}

// HasLabel reports whether labels contains name.
func HasLabel(labels []string, name string) bool {
	for _, label := range labels {
		if label == name {
			return true
		}
	}
	return false
}

// File reads one file of a branch without a local copy. A missing file is not
// ok, and only another failure is an error.
func (c Client) File(ctx context.Context, branch, path string) (string, bool, error) {
	place := (&url.URL{Path: "repos/" + c.repo() + "/contents/" + path}).EscapedPath()
	text, err := c.api(ctx, place+"?ref="+url.QueryEscape(branch), "-H", "Accept: application/vnd.github.raw")
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		return "", false, nil
	}
	return text, err == nil, err
}
