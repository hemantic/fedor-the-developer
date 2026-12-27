package safety

import (
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/access"
)

const (
	// AgentMarker is the HTML marker every agent comment must carry.
	AgentMarker = "<!-- fedor-agent -->"
	// UnfinishedSubject marks a commit of unfinished work.
	UnfinishedSubject = "unfinished work"
)

// Verdict is whether a command, label, or remark has effect.
type Verdict string

const (
	// VerdictApply means the actor had write access.
	VerdictApply Verdict = "apply"
	// VerdictIgnore means the actor had no write access.
	VerdictIgnore Verdict = "ignore"
	// VerdictWait means GitHub did not answer, so the command waits.
	VerdictWait Verdict = "wait"
)

// Decide applies the write-access rule. Unknown access waits.
func Decide(answer access.Answer) Verdict {
	if !answer.Known {
		return VerdictWait
	}
	if answer.Write {
		return VerdictApply
	}
	return VerdictIgnore
}

// StoredText is the approved title and body of one attempt.
type StoredText struct {
	Title   string
	Body    string
	Attempt int
}

// StoreAtStart records the issue text as it was when the issue was marked ready.
func StoreAtStart(title, body string, attempt int) StoredText {
	return StoredText{Title: title, Body: body, Attempt: attempt}
}

// ApplyEdit updates stored text only for a writer. Any other edit is ignored.
func ApplyEdit(stored StoredText, title, body string, answer access.Answer) (StoredText, bool, Verdict) {
	verdict := Decide(answer)
	if verdict != VerdictApply {
		return stored, false, verdict
	}
	if stored.Title == title && stored.Body == body {
		return stored, false, VerdictApply
	}
	stored.Title = title
	stored.Body = body
	return stored, true, VerdictApply
}

// BranchName is the attempt branch. The first attempt has no suffix.
func BranchName(issue int, slug string, attempt int) string {
	name := itoa(issue) + "-" + slug
	if attempt > 1 {
		return name + "-" + itoa(attempt)
	}
	return name
}

// CommitSubject starts with the issue number, as every commit of a slot must.
func CommitSubject(issue int, text string) string {
	return "#" + itoa(issue) + " " + text
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}

// Pull is one pull request of an issue.
type Pull struct {
	Number  int
	Attempt int
	Head    string
	URL     string
	Draft   bool
	Merged  bool
	Open    bool
	Labels  []string
}

// CurrentPull returns the open pull request of the current attempt.
func CurrentPull(pulls []Pull, attempt int) (Pull, bool) {
	for _, pull := range pulls {
		if pull.Attempt == attempt && pull.Open {
			return pull, true
		}
	}
	return Pull{}, false
}

// MergedPull returns the merged pull request of the current attempt.
func MergedPull(pulls []Pull, attempt int) (Pull, bool) {
	for _, pull := range pulls {
		if pull.Attempt == attempt && pull.Merged {
			return pull, true
		}
	}
	return Pull{}, false
}

// EarlierMerged reports whether an earlier attempt already merged. That
// merge never completes the current attempt.
func EarlierMerged(pulls []Pull, attempt int) bool {
	for _, pull := range pulls {
		if pull.Attempt < attempt && pull.Merged {
			return true
		}
	}
	return false
}

// ReopenStarts reports whether leftover labels from an earlier attempt start
// work. They never do. A new start signal from a writer is required.
func ReopenStarts(startAfterReopen bool) bool {
	return startAfterReopen
}

// Outcome is the parsed .dispatch/outcome.json of one run.
type Outcome struct {
	Status  string
	Summary string
	Valid   bool
}

// MarksFinished reports whether the outcome may mark work ready. A missing
// or invalid outcome never does.
func MarksFinished(outcome *Outcome) bool {
	if outcome == nil || !outcome.Valid {
		return false
	}
	return outcome.Status == "done"
}

// PublishKind is what publication should do with the current diff.
type PublishKind string

const (
	// PublishNone means there is no publishable diff.
	PublishNone PublishKind = "none"
	// PublishDraft opens or updates a draft pull request.
	PublishDraft PublishKind = "draft"
	// PublishReady marks a successful outcome ready after publication checks.
	PublishReady PublishKind = "ready"
	// PublishSaveBranch keeps unfinished changes off a ready head.
	PublishSaveBranch PublishKind = "save-branch"
	// PublishKeepWorktree keeps the worktree when the save cannot reach GitHub.
	PublishKeepWorktree PublishKind = "keep-worktree"
)

// PublishInput is the publication decision for one attempt.
type PublishInput struct {
	HasDiff  bool
	Outcome  *Outcome
	Existing *Pull
	DraftOK  bool
	GitHubOK bool
	PushOK   bool
}

// PlanPublish decides draft publication. A ready head is never moved to
// unfinished changes. Drafts never land.
func PlanPublish(in PublishInput) PublishKind {
	if !in.HasDiff {
		return PublishNone
	}
	if MarksFinished(in.Outcome) {
		return PublishReady
	}
	if in.Existing == nil {
		if !in.GitHubOK || !in.PushOK {
			return PublishKeepWorktree
		}
		return PublishDraft
	}
	if in.Existing.Draft {
		if !in.GitHubOK || !in.PushOK {
			return PublishKeepWorktree
		}
		return PublishDraft
	}
	if in.DraftOK && in.GitHubOK && in.PushOK {
		return PublishDraft
	}
	if in.PushOK && in.GitHubOK {
		return PublishSaveBranch
	}
	return PublishKeepWorktree
}

// MayLand reports whether a pull request may enter a landing path. A draft
// never lands.
func MayLand(draft bool) bool {
	return !draft
}

// PromptRules is the instruction every commenting prompt must carry.
func PromptRules() string {
	return "When you comment on GitHub, include the marker " + AgentMarker +
		". Do not write dispatcher commands such as /land, /approve, /retry, or /go."
}

// UsesStoredText reports whether a prompt carries the stored attempt text.
func UsesStoredText(prompt string, stored StoredText) bool {
	return strings.Contains(prompt, stored.Title) && strings.Contains(prompt, stored.Body)
}
