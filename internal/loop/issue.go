package loop

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// syncIssue takes what people changed on GitHub since the last tick.
func (s *Service) syncIssue(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	issue, err := in.client.Issue(ctx, item.Issue)
	if err != nil {
		return item
	}
	if issue.State == "closed" {
		item.Closed = true
		return item
	}
	pulls, err := s.pullsOf(ctx, in, item)
	if err != nil {
		return item
	}
	if merged, ok := safety.MergedPull(pulls, item.Attempt); ok {
		return s.completeMerged(ctx, in, item, merged)
	}
	open, ok := safety.CurrentPull(pulls, item.Attempt)
	if ok {
		item.PR = open.Number
		s.pulls[item.PR] = item.Issue
	}
	item = s.followAuthor(ctx, in, item, open)
	if start := in.layers.Process.Labels.Go; !in.noLabels && github.HasLabel(issue.Labels, start) {
		s.dropLabel(ctx, in, item.Issue, start)
	}
	item = s.applyEdits(ctx, in, s.syncLabel(ctx, in, item), issue)
	item = s.syncLand(ctx, in, item, issue, open)
	item = s.applyComments(ctx, in, item)
	return s.noticeCommandLabels(ctx, in, item, issue)
}

// completeMerged ends the task, because a person merged its pull request.
// GitHub closes the issue by itself only for the default branch.
func (s *Service) completeMerged(ctx context.Context, in stepInput, item registry.Slot, merged safety.Pull) registry.Slot {
	if !item.Taken {
		if err := in.client.CloseIssue(ctx, item.Issue); err != nil {
			s.writeLog(fmt.Sprintf("issue %d: not closed after pull request %d merged: %v", item.Issue, merged.Number, err))
			return item
		}
	}
	item.PR = merged.Number
	item.Closed = true
	return item
}

func (s *Service) applyEdits(ctx context.Context, in stepInput, item registry.Slot, issue github.Issue) registry.Slot {
	if item.Update || issue.Title == item.Stored.Title && issue.Body == item.Stored.Body {
		return item
	}
	titles, bodies, err := s.versions(ctx, in, item.Issue)
	if err != nil {
		return item
	}
	title, titleVerdict := s.editedText(ctx, in, item.Stored.Title, issue.Title, titles)
	body, bodyVerdict := s.editedText(ctx, in, item.Stored.Body, issue.Body, bodies)
	ignored := titleVerdict == safety.VerdictIgnore || bodyVerdict == safety.VerdictIgnore
	if title != item.Stored.Title || body != item.Stored.Body {
		item.Stored.Title, item.Stored.Body = title, body
		item.EditNoticed = item.EditNoticed && ignored
		item = direct(item, "The approved text of the issue changed. It replaces the earlier one.\n\nTitle: "+title+"\n\nText:\n"+body)
	}
	if ignored && !item.EditNoticed {
		s.comment(ctx, in, item.Issue, "The issue was edited by somebody without write access, so the agent keeps the earlier text. A person with write access can edit the issue or repeat the change in a comment.")
		item.EditNoticed = true
	}
	return item
}

// direct gives a person's words to the agent. A task that waits continues at
// once. A running session gets them in its next run.
func direct(item registry.Slot, text string) registry.Slot {
	item = addInbox(item, text)
	if item.SessionPID == 0 {
		item.Side = ""
	}
	switch item.Wait {
	case retry.WaitRetry:
		if item.Next != registry.NextAgent {
			return item
		}
	case retry.WaitRunning, retry.WaitChat:
		return item
	case retry.WaitPerson, retry.WaitCI, retry.WaitBaseBroken, retry.WaitLanding:
	}
	item.Wait = retry.WaitRunning
	item.Next = registry.NextAgent
	item.Problem = ""
	return item
}

func (s *Service) applyComments(ctx context.Context, in stepInput, item registry.Slot) registry.Slot {
	for _, comment := range s.newComments(ctx, in, item) {
		if strings.Contains(comment.Body, safety.AgentMarker) {
			item.SeenComments = append(item.SeenComments, comment.ID)
			continue
		}
		switch s.writer(ctx, in, comment.Author) {
		case safety.VerdictWait:
			return item
		case safety.VerdictIgnore:
		case safety.VerdictApply:
			if !isTransfer(comment.Body) {
				item = s.applyWriterComment(ctx, in, item, comment)
			} else if !s.transfer(ctx, in, item.Issue, comment) {
				// The command is read again on the next tick.
				return item
			}
		}
		item.SeenComments = append(item.SeenComments, comment.ID)
	}
	return item
}

func (s *Service) newComments(ctx context.Context, in stepInput, item registry.Slot) []github.Comment {
	comments, _ := in.client.Comments(ctx, item.Issue)
	if item.PR > 0 {
		inline, _ := in.client.ReviewComments(ctx, item.PR)
		if !item.Taken {
			general, _ := in.client.Comments(ctx, item.PR)
			comments = append(comments, general...)
		}
		comments = append(append(comments, inline...), s.reviewTexts(ctx, in, item.PR)...)
	}
	return slices.DeleteFunc(comments, func(comment github.Comment) bool {
		return slices.Contains(item.SeenComments, comment.ID)
	})
}

// reviewTexts are the summaries of reviews. A review has a number of its own
// kind, so it gets a negative one. The text of an approval is not a remark.
func (s *Service) reviewTexts(ctx context.Context, in stepInput, pull int) []github.Comment {
	reviews, _ := in.client.Reviews(ctx, pull)
	var out []github.Comment
	for _, review := range reviews {
		if strings.TrimSpace(review.Body) != "" && review.State != github.ReviewApproved && review.State != github.ReviewDismissed {
			out = append(out, github.Comment{ID: -review.ID, Author: review.Author, Body: review.Body})
		}
	}
	return out
}

func (s *Service) applyWriterComment(ctx context.Context, in stepInput, item registry.Slot, comment github.Comment) registry.Slot {
	switch body := strings.TrimSpace(comment.Body); body {
	case "/retry":
		in.retries.Tasks[registry.Key(item.Issue)] = retry.NewTask()
		return continueNow(item)
	case "/approve":
		item.Approved = item.Plan != ""
		return item
	case takeCommand:
		return s.handOver(ctx, in, item)
	case landCommand:
		if !in.layers.Process.CI.Enabled {
			s.comment(ctx, in, item.Issue, CIOffAnswer)
			return item
		}
		return requestLand(item)
	case "", strings.TrimSpace(in.layers.Process.StartCommand):
		return item
	default:
		if item.Update {
			// People talk to the bot here.
			return item
		}
		item.Unread = append(item.Unread, comment.ID)
		return direct(item, remark(comment))
	}
}

func remark(comment github.Comment) string {
	where := ""
	if comment.Inline {
		where = fmt.Sprintf(" about %s, line %d", comment.Path, comment.Line)
	}
	return "Operator comment from @" + comment.Author + where + ":\n" + strings.TrimSpace(comment.Body)
}

// noticeCommandLabels says once that a command label from a person without
// write access has no effect.
func (s *Service) noticeCommandLabels(ctx context.Context, in stepInput, item registry.Slot, issue github.Issue) registry.Slot {
	if in.noLabels {
		return item
	}
	for _, label := range []string{in.layers.Process.Labels.Land, in.layers.Process.Labels.Approved} {
		if !github.HasLabel(issue.Labels, label) || slices.Contains(item.NoticedLabels, label) {
			continue
		}
		if s.labelVerdict(ctx, in, item.Issue, label) != safety.VerdictIgnore {
			continue
		}
		s.comment(ctx, in, item.Issue, "The label `"+label+"` was set by somebody without write access and has no effect.")
		item.NoticedLabels = append(item.NoticedLabels, label)
	}
	return item
}

func (s *Service) labelVerdict(ctx context.Context, in stepInput, issue int, label string) safety.Verdict {
	events, err := in.client.Events(ctx, issue)
	if err != nil {
		return safety.VerdictWait
	}
	return s.writer(ctx, in, access.LastLabeling(events, label).Actor)
}

func (s *Service) approvedByLabel(ctx context.Context, in stepInput, item registry.Slot) bool {
	if in.noLabels || !in.githubOK {
		return false
	}
	issue, err := in.client.Issue(ctx, item.Issue)
	label := in.layers.Process.Labels.Approved
	return err == nil && github.HasLabel(issue.Labels, label) && s.labelVerdict(ctx, in, item.Issue, label) == safety.VerdictApply
}
