// Package ghstate stands in for gh in tests. It keeps GitHub state in one JSON
// file and refuses the fields and flags the real program refuses.
package ghstate

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type comment struct {
	ID        int       `json:"id"`
	Issue     int       `json:"issue"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Path      string    `json:"path"`
}

func (c comment) kind() string {
	if c.Path != "" {
		return "pulls"
	}
	return "issues"
}

type event struct {
	Issue int       `json:"issue"`
	Event string    `json:"event"`
	Actor string    `json:"actor"`
	Label string    `json:"label"`
	At    time.Time `json:"at"`
	From  string    `json:"from"`
	To    string    `json:"to"`
}

// edit is one version of an issue text.
type edit struct {
	Editor string    `json:"editor"`
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
}

type issue struct {
	Number  int       `json:"number"`
	Title   string    `json:"title"`
	Body    string    `json:"body"`
	State   string    `json:"state"`
	Labels  []string  `json:"labels"`
	Updated time.Time `json:"updated"`
	Editor  string    `json:"editor"`
	// Edits is the history of the text. Without it, Editor made the last one.
	Edits   []edit    `json:"edits"`
	Created time.Time `json:"created"`
	Author  string    `json:"author"`
	// BlockedBy names issues. One that is not in the state is open and
	// cannot be read.
	Assignees []string `json:"assignees"`
	BlockedBy []int    `json:"blockedBy"`
	Linked    int      `json:"linked"`
	// Closed and Reason belong to a closed issue.
	Closed time.Time `json:"closed"`
	Reason string    `json:"reason"`
}

type pull struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Head     string `json:"head"`
	Base     string `json:"base"`
	Draft    bool   `json:"draft"`
	State    string `json:"state"`
	MergedAt string `json:"mergedAt"`
	HeadOid  string `json:"headOid"`
	// Merge and Decision answer mergeStateStatus and reviewDecision.
	Merge    string    `json:"merge"`
	Decision string    `json:"decision"`
	Fork     bool      `json:"fork"`
	Labels   []string  `json:"labels"`
	Author   string    `json:"author"`
	Editor   string    `json:"editor"`
	Updated  time.Time `json:"updated"`
}

type review struct {
	ID     int    `json:"id"`
	Pull   int    `json:"pull"`
	Author string `json:"author"`
	State  string `json:"state"`
	Body   string `json:"body"`
	Head   string `json:"head"`
}

type run struct {
	ID         int      `json:"id"`
	SHA        string   `json:"sha"`
	Branch     string   `json:"branch"`
	Workflow   string   `json:"workflow"`
	Status     string   `json:"status"`
	Conclusion string   `json:"conclusion"`
	Job        string   `json:"job"`
	Logs       string   `json:"logs"`
	Steps      []string `json:"steps"`
}

type release struct {
	Tag       string    `json:"tag"`
	Published time.Time `json:"published"`
	Withdrawn bool      `json:"withdrawn"`
	// Forged means that another workflow built the archive.
	Forged bool `json:"forged"`
}

type state struct {
	Login     string            `json:"login"`
	Default   string            `json:"default"`
	Origin    string            `json:"origin"`
	Perms     map[string]string `json:"perms"`
	Labels    []string          `json:"labels"`
	Workflows []string          `json:"workflows"`
	Issues    []issue           `json:"issues"`
	Comments  []comment         `json:"comments"`
	Events    []event           `json:"events"`
	Pulls     []pull            `json:"pulls"`
	Runs      []run             `json:"runs"`
	Calls     []string          `json:"calls"`
	NextID    int               `json:"nextId"`
	Reviews   []review          `json:"reviews"`
	// Rules is the raw answer about the rules of the base branch, and Passed
	// names the checks that passed on every commit.
	Rules        string   `json:"rules"`
	Passed       []string `json:"passed"`
	MergeCommits bool     `json:"mergeCommits"`
	MergeAnswer  string   `json:"mergeAnswer"`
	LoseAnswer   bool     `json:"loseAnswer"`
	NoAutoMerged bool     `json:"noAutoMerged"`
	// Remaining is what is left of 5000 requests of each kind. Without it
	// nearly everything is left.
	Remaining map[string]int `json:"remaining"`
	// Releases are those of the dispatcher. Their archives are in the
	// directory releases/<tag> beside the state.
	Releases []release `json:"releases"`
	// Latest is the release that a download without a tag gets.
	Latest string `json:"latest"`
	dir    string
}

// Serve answers one call of gh. dir holds github.json with the state. The
// lock is held for the whole call, so calls of several processes and of one
// process never mix.
func Serve(dir string, args []string) (string, int) {
	hold := must(os.OpenFile(filepath.Join(dir, "gh.lock"), os.O_CREATE|os.O_RDWR, 0o644))
	defer func() { _ = hold.Close() }()
	check(syscall.Flock(int(hold.Fd()), syscall.LOCK_EX))
	path := filepath.Join(dir, "github.json")
	st := state{dir: dir}
	check(json.Unmarshal(must(os.ReadFile(path)), &st))
	st.Calls = append(st.Calls, strings.Join(args, " "))
	// Only these calls show whether a pull request is merged.
	if len(args) > 1 && args[0] == "pr" {
		st.settle()
	}
	out, code := st.serve(args)
	data := must(json.MarshalIndent(st, "", " "))
	check(os.WriteFile(path+".tmp", data, 0o644))
	check(os.Rename(path+".tmp", path))
	return out, code
}

func must[T any](value T, err error) T {
	check(err)
	return value
}

func check(err error) {
	if err != nil {
		panic(fmt.Sprintf("fakegh: %v", err))
	}
}

func fail(format string, args ...any) (string, int) { return fmt.Sprintf(format, args...), 1 }

func (st *state) serve(args []string) (string, int) {
	if len(args) < 2 {
		return fail("fakegh: too few arguments")
	}
	commands := map[string]func([]string) (string, int){
		"issue view": st.issueView, "issue edit": st.issueEdit,
		"issue comment": st.issueComment, "issue create": st.issueCreate, "issue close": st.issueClose, "label create": st.labelCreate,
		"pr list": st.prList, "pr create": st.prCreate, "pr ready": st.prReady,
		"pr view": st.prView, "pr close": st.prClose, "pr comment": st.issueComment,
		"run list": st.runList, "run view": st.runView, "run rerun": st.runRerun, "workflow run": st.workflowRun,
		"release download": st.releaseDownload, "attestation verify": st.attestationVerify,
		"auth status": func([]string) (string, int) { return "Logged in\n", 0 },
	}
	if command, ok := commands[args[0]+" "+args[1]]; ok {
		return command(args)
	}
	if args[0] == "api" {
		return st.api(args)
	}
	return fail("unknown command %q for \"gh\"", strings.Join(args[:2], " "))
}

func flag(args []string, name string) string {
	for i, arg := range args {
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func has(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func refuseFields(args []string, known string) (string, int) {
	for _, field := range strings.Split(flag(args, "--json"), ",") {
		if !has(strings.Split(known, ","), field) {
			return fail("Unknown JSON field: %q", field)
		}
	}
	return "", 0
}

const issueFields = "assignees,author,body,closed,closedAt,comments,createdAt,id,labels,milestone,number,state,stateReason,title,updatedAt,url"

func (item issue) json() map[string]any {
	labels := []map[string]string{}
	for _, name := range item.Labels {
		labels = append(labels, map[string]string{"name": name})
	}
	return map[string]any{"number": item.Number, "title": item.Title, "body": item.Body, "state": item.State, "labels": labels, "updatedAt": item.Updated, "createdAt": item.Updated}
}

func encode(value any) (string, int) { return string(must(json.Marshal(value))) + "\n", 0 }

// items lists open issues and pull requests, as the issues of the REST
// interface do.
func (st *state) items(all bool, since time.Time) (string, int) {
	type entry struct {
		number int
		value  map[string]any
	}
	users := func(names ...string) []any {
		out := []any{}
		for _, name := range names {
			out = append(out, map[string]string{"login": name})
		}
		return out
	}
	var entries []entry
	for _, item := range st.Issues {
		if (all || item.State == "OPEN") && !item.Updated.Before(since) {
			member := "NONE"
			if perm := st.Perms[item.Author]; perm == "admin" || perm == "write" {
				member = "MEMBER"
			}
			entries = append(entries, entry{item.Number, map[string]any{
				"number": item.Number, "title": item.Title, "body": item.Body, "state": strings.ToLower(item.State), "labels": labelList(item.Labels), "author_association": member,
				"closed_at": item.Closed, "state_reason": item.Reason, "updated_at": item.Updated, "created_at": item.Created, "user": users(item.Author)[0], "assignees": users(item.Assignees...),
				"issue_dependencies_summary": map[string]int{"blocked_by": len(st.blockers(item, true))},
			}})
		}
	}
	for _, item := range st.Pulls {
		if item.State == "OPEN" {
			entries = append(entries, entry{item.Number, map[string]any{
				"number": item.Number, "title": item.Title, "body": item.Body, "state": "open", "labels": labelList(item.Labels),
				"updated_at": item.Updated, "user": users(item.Author)[0], "assignees": []any{}, "pull_request": map[string]string{}, "issue_dependencies_summary": nil,
			}})
		}
	}
	slices.SortFunc(entries, func(a, b entry) int { return a.number - b.number })
	out := []any{}
	for _, item := range entries {
		out = append(out, item.value)
	}
	return encode(out)
}

// blockers lists the open issues that block one, with or without those that
// the account cannot read.
func (st *state) blockers(item issue, hidden bool) []int {
	var out []int
	for _, number := range item.BlockedBy {
		if other := st.issue(strconv.Itoa(number)); other == nil && hidden || other != nil && other.State == "OPEN" {
			out = append(out, number)
		}
	}
	return out
}

func (st *state) graphql(query string) (string, int) {
	answer := func(name string, value any) (string, int) {
		return encode(map[string]any{"data": map[string]any{"repository": map[string]any{name: value}}})
	}
	number := numberIn.FindStringSubmatch(query)[1]
	item, pull := st.issue(number), st.pull(number)
	if strings.Contains(query, "linkedBranches") {
		return answer("issue", map[string]any{"linkedBranches": map[string]int{"totalCount": item.Linked}, "closedByPullRequestsReferences": map[string]int{"totalCount": 0}})
	}
	nodes := []any{}
	edited := func(at time.Time, editor, text string) {
		if editor != "" {
			nodes = append(nodes, map[string]any{"editedAt": at, "diff": text, "editor": map[string]string{"login": editor}})
		}
	}
	switch {
	case item != nil && len(item.Edits) > 0:
		for _, one := range item.Edits {
			edited(one.At, one.Editor, one.Text)
		}
	case item != nil:
		edited(item.Updated, item.Editor, item.Body)
	case pull != nil:
		edited(pull.Updated, pull.Editor, pull.Body)
	}
	return answer("issueOrPullRequest", map[string]any{"userContentEdits": map[string]any{"nodes": nodes}})
}

func (st *state) issue(text string) *issue {
	for i := range st.Issues {
		if strconv.Itoa(st.Issues[i].Number) == text {
			return &st.Issues[i]
		}
	}
	return nil
}

func (st *state) issueView(args []string) (string, int) {
	if text, code := refuseFields(args, issueFields); code != 0 {
		return text, code
	}
	if item := st.pull(args[2]); item != nil {
		return encode(issue{Number: item.Number, Title: item.Title, Body: item.Body, State: item.State, Labels: item.Labels, Updated: item.Updated}.json())
	}
	item := st.issue(args[2])
	if item == nil {
		return fail("could not resolve to an issue")
	}
	return encode(item.json())
}

func (st *state) issueEdit(args []string) (string, int) {
	labels, number := &[]string{}, 0
	if item := st.issue(args[2]); item != nil {
		labels, number = &item.Labels, item.Number
	} else if item := st.pull(args[2]); item != nil {
		labels, number = &item.Labels, item.Number
	} else {
		return fail("could not resolve to an issue")
	}
	if add := flag(args, "--add-label"); add != "" {
		if !has(st.Labels, add) {
			return fail("'%s' not found", add)
		}
		if !has(*labels, add) {
			*labels = append(*labels, add)
			st.Events = append(st.Events, event{Issue: number, Event: "labeled", Actor: st.Login, Label: add, At: time.Now()})
		}
	}
	if remove := flag(args, "--remove-label"); remove != "" {
		if !has(st.Labels, remove) {
			return fail("'%s' not found", remove)
		}
		kept := []string{}
		for _, name := range *labels {
			if name != remove {
				kept = append(kept, name)
			}
		}
		*labels = kept
	}
	return "", 0
}

func (st *state) issueComment(args []string) (string, int) {
	number, _ := strconv.Atoi(args[2])
	st.NextID++
	st.Comments = append(st.Comments, comment{ID: st.NextID, Issue: number, Author: st.Login, Body: flag(args, "--body"), CreatedAt: time.Now()})
	return "https://github.com/owner/example-app/issues/" + args[2] + "#issuecomment\n", 0
}

func (st *state) issueCreate(args []string) (string, int) {
	st.NextID++
	st.Issues = append(st.Issues, issue{Number: st.NextID, Title: flag(args, "--title"), Body: flag(args, "--body"), State: "OPEN", Labels: []string{}, Author: st.Login, Updated: time.Now(), Created: time.Now()})
	return fmt.Sprintf("https://github.com/owner/example-app/issues/%d\n", st.NextID), 0
}

func (st *state) issueClose(args []string) (string, int) {
	item := st.issue(args[2])
	if item == nil {
		return fail("could not resolve to an issue")
	}
	item.State, item.Reason, item.Closed, item.Updated = "CLOSED", "completed", time.Now(), time.Now()
	return "", 0
}

func (st *state) labelCreate(args []string) (string, int) {
	if has(st.Labels, args[2]) {
		return fail("label with name %q already exists; use `--force` to update its color and description", args[2])
	}
	st.Labels = append(st.Labels, args[2])
	return "", 0
}

const pullFields = "additions,assignees,author,baseRefName,body,changedFiles,closed,closedAt,createdAt,headRefName,headRefOid,id,isDraft,labels,mergeCommit,mergeStateStatus,mergeable,mergedAt,mergedBy,number,reviewDecision,state,title,updatedAt,url"

func (st *state) head(item pull) string {
	if item.State != "OPEN" && item.HeadOid != "" {
		return item.HeadOid
	}
	out, err := exec.Command("git", "-C", st.Origin, "rev-parse", "refs/heads/"+item.Head).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (st *state) prList(args []string) (string, int) {
	if text, code := refuseFields(args, pullFields); code != 0 {
		return text, code
	}
	out := []any{}
	for _, item := range st.Pulls {
		if head := flag(args, "--head"); head != "" && head != item.Head {
			continue
		}
		var merged any
		if item.MergedAt != "" {
			merged = item.MergedAt
		}
		out = append(out, map[string]any{"number": item.Number, "title": item.Title, "body": item.Body, "headRefName": item.Head, "headRefOid": st.head(item), "baseRefName": item.Base, "isDraft": item.Draft, "state": item.State, "mergedAt": merged, "labels": labelList(item.Labels)})
	}
	return encode(out)
}

func labelList(names []string) []any {
	out := []any{}
	for _, name := range names {
		out = append(out, map[string]string{"name": name})
	}
	return out
}

func (st *state) pull(text string) *pull {
	for i := range st.Pulls {
		if strconv.Itoa(st.Pulls[i].Number) == text {
			return &st.Pulls[i]
		}
	}
	return nil
}

// settle marks the pull requests whose head is in the base branch as merged,
// as GitHub does after a push.
func (st *state) settle() {
	for i := range st.Pulls {
		item := &st.Pulls[i]
		head := st.head(*item)
		if item.State != "OPEN" || head == "" || st.NoAutoMerged {
			continue
		}
		if exec.Command("git", "-C", st.Origin, "merge-base", "--is-ancestor", head, "refs/heads/"+item.Base).Run() == nil {
			item.State, item.MergedAt, item.HeadOid = "MERGED", "2026-01-01T00:00:00Z", head
		}
	}
}

func (st *state) prView(args []string) (string, int) {
	if text, code := refuseFields(args, pullFields+",isCrossRepository"); code != 0 {
		return text, code
	}
	item := st.pull(args[2])
	if item == nil {
		return fail("no pull requests found")
	}
	merge := item.Merge
	if merge == "" {
		merge = "CLEAN"
	}
	return encode(map[string]any{"state": item.State, "isDraft": item.Draft, "isCrossRepository": item.Fork, "headRefOid": st.head(*item), "headRefName": item.Head, "baseRefName": item.Base, "mergeStateStatus": merge, "reviewDecision": item.Decision})
}

func (st *state) prClose(args []string) (string, int) {
	item := st.pull(args[2])
	if item == nil {
		return fail("no pull requests found")
	}
	item.HeadOid, item.State = st.head(*item), "CLOSED"
	return "", 0
}

// merge answers the ordinary merge request. mergeAnswer makes it fail, and
// loseAnswer merges and then loses the answer.
func (st *state) merge(number string, args []string) (string, int) {
	item := st.pull(number)
	sent := map[string]string{}
	for i, arg := range args {
		if arg == "-f" {
			name, value, _ := strings.Cut(args[i+1], "=")
			sent[name] = value
		}
	}
	if st.MergeAnswer != "" {
		return fail("gh: %s", st.MergeAnswer)
	}
	if item == nil || item.State != "OPEN" || item.Draft {
		return fail("gh: Pull Request is not mergeable (HTTP 405)")
	}
	head := st.head(*item)
	if sent["sha"] != head {
		return fail("gh: Head branch was modified. Review and try the merge again. (HTTP 409)")
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", st.Origin}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=gh", "GIT_AUTHOR_EMAIL=gh@example.com", "GIT_COMMITTER_NAME=gh", "GIT_COMMITTER_EMAIL=gh@example.com")
		return strings.TrimSpace(string(must(cmd.Output())))
	}
	base := "refs/heads/" + item.Base
	tree := strings.Fields(git("merge-tree", "--write-tree", base, head))[0]
	commit := []string{"commit-tree", tree, "-m", sent["merge_method"] + " " + number, "-p", base}
	if sent["merge_method"] == "merge" {
		commit = append(commit, "-p", head)
	}
	git("update-ref", base, git(commit...))
	item.HeadOid, item.State, item.MergedAt = head, "MERGED", "2026-01-01T00:00:00Z"
	if st.LoseAnswer {
		return fail("gh: connection reset by peer")
	}
	return `{"merged":true}`, 0
}

func (st *state) dropLabel(number, label string) (string, int) {
	names := &[]string{}
	if item := st.issue(number); item != nil {
		names = &item.Labels
	} else if item := st.pull(number); item != nil {
		names = &item.Labels
	}
	if !has(*names, label) {
		return fail("gh: Label does not exist (HTTP 404)")
	}
	*names = slices.DeleteFunc(*names, func(name string) bool { return name == label })
	return "[]", 0
}

func (st *state) reviews(number string) (string, int) {
	out := []any{}
	for _, item := range st.Reviews {
		if strconv.Itoa(item.Pull) == number {
			out = append(out, map[string]any{"id": item.ID, "state": item.State, "body": item.Body, "commit_id": item.Head, "user": map[string]string{"login": item.Author}})
		}
	}
	return encode(out)
}

func (st *state) prCreate(args []string) (string, int) {
	head := flag(args, "--head")
	for _, item := range st.Pulls {
		if item.Head == head && item.State == "OPEN" {
			return fail("a pull request for branch %q into branch %q already exists", head, item.Base)
		}
	}
	item := pull{Title: flag(args, "--title"), Body: flag(args, "--body"), Head: head, Base: flag(args, "--base"), Draft: has(args, "--draft"), State: "OPEN"}
	if st.head(item) == "" {
		return fail("pull request create failed: Head sha can't be blank")
	}
	st.NextID++
	item.Number = st.NextID
	st.Pulls = append(st.Pulls, item)
	return fmt.Sprintf("https://github.com/owner/example-app/pull/%d\n", item.Number), 0
}

func (st *state) prReady(args []string) (string, int) {
	for i := range st.Pulls {
		if strconv.Itoa(st.Pulls[i].Number) == args[2] {
			st.Pulls[i].Draft = has(args, "--undo")
			return "", 0
		}
	}
	return fail("no pull requests found")
}

const runFields = "attempt,conclusion,createdAt,databaseId,displayTitle,event,headBranch,headSha,name,number,startedAt,status,updatedAt,url,workflowDatabaseId,workflowName"

func (st *state) runList(args []string) (string, int) {
	if text, code := refuseFields(args, runFields); code != 0 {
		return text, code
	}
	workflow := flag(args, "--workflow")
	if workflow != "" && !has(st.Workflows, workflow) {
		return fail("could not find any workflows named %s", workflow)
	}
	sha := flag(args, "--commit")
	branch := flag(args, "--branch")
	out := []any{}
	for i := len(st.Runs) - 1; i >= 0; i-- {
		item := st.Runs[i]
		if (sha != "" && item.SHA != sha) || (branch != "" && item.Branch != branch) || (workflow != "" && item.Workflow != workflow) {
			continue
		}
		out = append(out, map[string]any{"databaseId": item.ID, "attempt": 1, "headSha": item.SHA, "headBranch": item.Branch, "status": item.Status, "conclusion": item.Conclusion, "event": "push", "workflowName": item.Workflow})
	}
	return encode(out)
}

func (st *state) runRerun(args []string) (string, int) {
	for i := range st.Runs {
		if strconv.Itoa(st.Runs[i].ID) == args[2] {
			st.Runs[i].Status, st.Runs[i].Conclusion = "in_progress", ""
			return "", 0
		}
	}
	return fail("could not find any workflow run with ID %s", args[2])
}

func (st *state) workflowRun(args []string) (string, int) {
	if !has(st.Workflows, args[2]) {
		return fail("could not find any workflows named %s", args[2])
	}
	st.NextID++
	branch := flag(args, "--ref")
	st.Runs = append(st.Runs, run{ID: st.NextID, SHA: st.head(pull{Head: branch, State: "OPEN"}), Branch: branch, Workflow: args[2], Status: "queued", Job: "check"})
	return "", 0
}

func (st *state) runView(args []string) (string, int) {
	for _, item := range st.Runs {
		if strconv.Itoa(item.ID) != args[2] {
			continue
		}
		if has(args, "--log-failed") {
			return item.Logs, 0
		}
		steps := []any{}
		for _, step := range item.Steps {
			steps = append(steps, map[string]string{"conclusion": step})
		}
		return encode(map[string]any{"jobs": []any{map[string]any{"name": item.Job, "conclusion": item.Conclusion, "steps": steps}}})
	}
	return fail("failed to get run: HTTP 404: Not Found")
}

var (
	commentsPath = regexp.MustCompile(`/(issues|pulls)/(\d+)/comments$`)
	eventsPath   = regexp.MustCompile(`/issues/(\d+)/events$`)
	mergePath    = regexp.MustCompile(`^/pulls/(\d+)/merge$`)
	reviewsPath  = regexp.MustCompile(`^/pulls/(\d+)/reviews$`)
	labelPath    = regexp.MustCompile(`^/issues/(\d+)/labels/(.+)$`)
	checksPath   = regexp.MustCompile(`^/commits/(\w+)/(check-runs|status)`)
	accessPath   = regexp.MustCompile(`/collaborators/([^/]+)/permission$`)
	blockedPath  = regexp.MustCompile(`^/issues/(\d+)/dependencies/blocked_by$`)
	numberIn     = regexp.MustCompile(`\(number:(\d+)\)`)
	branchPath   = regexp.MustCompile(`/branches/([^/]+)$`)
)

func (st *state) api(args []string) (string, int) {
	path := args[1]
	if path == "graphql" {
		return st.graphql(flag(args, "-f"))
	}
	if path == "rate_limit" {
		left := map[string]any{}
		for _, kind := range []string{"core", "graphql"} {
			number, ok := st.Remaining[kind]
			if !ok {
				number = 4990
			}
			left[kind] = map[string]any{"limit": 5000, "remaining": number, "reset": time.Now().Add(time.Hour).Unix()}
		}
		return encode(map[string]any{"resources": left})
	}
	if path == "user" && flag(args, "--jq") == ".login" {
		return st.Login + "\n", 0
	}
	if path == "user" {
		return encode(map[string]string{"login": st.Login})
	}
	if strings.HasPrefix(path, "repos/hemantic/fedor-the-developer/releases") {
		return st.releaseList()
	}
	path = strings.TrimPrefix(path, "repos/owner/example-app")
	if path == "" {
		return encode(map[string]any{"id": 4242, "default_branch": st.Default, "allow_squash_merge": true, "allow_merge_commit": st.MergeCommits, "permissions": map[string]bool{"admin": false, "push": true}})
	}
	if path == "/labels" {
		out := []any{}
		for _, name := range st.Labels {
			out = append(out, map[string]string{"name": name})
		}
		return encode(out)
	}
	if path == "/actions/workflows" {
		out := []any{}
		for _, name := range st.Workflows {
			out = append(out, map[string]string{"name": name, "path": ".github/workflows/" + strings.ToLower(name) + ".yml"})
		}
		return encode(map[string]any{"workflows": out})
	}
	if out, code, ok := st.apiLanding(path, args); ok {
		return out, code
	}
	return st.apiItem(path, args)
}

func (st *state) releaseList() (string, int) {
	out := []any{}
	for _, item := range st.Releases {
		assets := []map[string]string{}
		for _, path := range must(filepath.Glob(filepath.Join(st.dir, "releases", item.Tag, "*"))) {
			assets = append(assets, map[string]string{"name": filepath.Base(path)})
		}
		out = append(out, map[string]any{"tag_name": item.Tag, "prerelease": item.Withdrawn, "published_at": item.Published, "assets": assets})
	}
	return encode(out)
}

func (st *state) releaseDownload(args []string) (string, int) {
	tag := args[2]
	if strings.HasPrefix(tag, "-") {
		tag = st.Latest
	}
	name := flag(args, "--pattern")
	data, err := os.ReadFile(filepath.Join(st.dir, "releases", tag, name))
	if err != nil {
		return fail("no assets match the file pattern")
	}
	check(os.WriteFile(filepath.Join(flag(args, "--dir"), name), data, 0o644))
	return "", 0
}

func (st *state) attestationVerify(args []string) (string, int) {
	data := string(must(os.ReadFile(args[2])))
	for _, item := range st.Releases {
		built, err := os.ReadFile(filepath.Join(st.dir, "releases", item.Tag, filepath.Base(args[2])))
		if err == nil && string(built) == data && !item.Forged && flag(args, "--source-ref") == "refs/heads/main" {
			return "", 0
		}
	}
	return fail("no attestations found")
}

func (st *state) apiItem(path string, args []string) (string, int) {
	if strings.HasPrefix(path, "/issues?state=open") {
		return st.items(false, time.Time{})
	}
	if _, query, ok := strings.Cut(path, "/issues?state=all"); ok {
		_, since, _ := strings.Cut(query, "since=")
		since, _, _ = strings.Cut(since, "&")
		at, _ := time.Parse(time.RFC3339, since)
		return st.items(true, at)
	}
	if m := blockedPath.FindStringSubmatch(path); m != nil {
		out := []any{}
		for _, number := range st.blockers(*st.issue(m[1]), false) {
			out = append(out, map[string]any{"number": number, "state": "open", "repository_url": "https://api.github.com/repos/owner/example-app"})
		}
		return encode(out)
	}
	if id, ok := strings.CutPrefix(path, "/issues/comments/"); ok {
		for i := range st.Comments {
			if strconv.Itoa(st.Comments[i].ID) == id {
				st.Comments[i].Body = strings.TrimPrefix(flag(args, "-f"), "body=")
				return "{}\n", 0
			}
		}
		return fail("gh: Not Found (HTTP 404)")
	}
	if m := commentsPath.FindStringSubmatch(path); m != nil {
		out := []any{}
		for _, item := range st.Comments {
			if m[1] == item.kind() && strconv.Itoa(item.Issue) == m[2] {
				out = append(out, map[string]any{"id": item.ID, "body": item.Body, "path": item.Path, "line": 7, "created_at": item.CreatedAt, "user": map[string]string{"login": item.Author}})
			}
		}
		return encode(out)
	}
	if m := eventsPath.FindStringSubmatch(path); m != nil {
		out := []any{}
		for _, item := range st.Events {
			if strconv.Itoa(item.Issue) == m[1] {
				out = append(out, map[string]any{"created_at": item.At, "event": item.Event, "actor": map[string]string{"login": item.Actor}, "label": map[string]string{"name": item.Label}, "rename": map[string]string{"from": item.From, "to": item.To}})
			}
		}
		return encode(out)
	}
	if m := accessPath.FindStringSubmatch(path); m != nil {
		perm, ok := st.Perms[m[1]]
		if !ok {
			return fail("gh: %s is not a user (HTTP 404)", m[1])
		}
		return encode(map[string]string{"permission": perm})
	}
	if file, ref, ok := strings.Cut(strings.TrimPrefix(path, "/contents/"), "?ref="); ok {
		out, err := exec.Command("git", "-C", st.Origin, "show", "refs/heads/"+ref+":"+file).Output()
		if err != nil {
			return fail("gh: Not Found (HTTP 404)")
		}
		return string(out), 0
	}
	if strings.Contains(path, "/rules/branches/") {
		if st.Rules != "" {
			return st.Rules, 0
		}
		return "[]", 0
	}
	if m := branchPath.FindStringSubmatch(path); m != nil {
		return encode(map[string]any{"name": m[1], "protected": false})
	}
	return fail("gh: Not Found (HTTP 404)")
}

// apiLanding answers the calls that a merge needs.
func (st *state) apiLanding(path string, args []string) (string, int, bool) {
	if m := mergePath.FindStringSubmatch(path); m != nil {
		out, code := st.merge(m[1], args)
		return out, code, true
	}
	if m := labelPath.FindStringSubmatch(path); m != nil {
		out, code := st.dropLabel(m[1], must(url.PathUnescape(m[2])))
		return out, code, true
	}
	if m := reviewsPath.FindStringSubmatch(path); m != nil {
		out, code := st.reviews(m[1])
		return out, code, true
	}
	if m := checksPath.FindStringSubmatch(path); m != nil {
		runs, statuses := []any{}, []any{}
		for _, name := range st.Passed {
			runs = append(runs, map[string]string{"name": name, "conclusion": "success"})
			statuses = append(statuses, map[string]string{"context": name, "state": "success"})
		}
		out, code := encode(map[string]any{"check_runs": runs, "statuses": statuses})
		return out, code, true
	}
	return "", 0, false
}
