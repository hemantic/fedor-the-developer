package loop

import (
	"context"
	"errors"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// versions returns the titles and the texts that an issue had. Something that
// nobody changed has no versions.
func (s *Service) versions(ctx context.Context, in stepInput, issue int) (titles, bodies []access.Edit, err error) {
	events, err := in.client.Events(ctx, issue)
	if err != nil {
		return nil, nil, err
	}
	bodies, err = in.client.Edits(ctx, issue)
	return access.NewestFirst(access.TitleEdits(events)), access.NewestFirst(bodies), err
}

// approvedText returns the issue as it was at the start signal, with the later
// edits of people with write access. Anybody else could change it between the
// signal and the start.
func (s *Service) approvedText(ctx context.Context, in stepInput, issue github.Issue, signal time.Time) (github.Issue, error) {
	titles, bodies, err := s.versions(ctx, in, issue.Number)
	if err != nil {
		return issue, err
	}
	title, err := s.approvedVersion(ctx, in, issue.Title, titles, signal)
	if err != nil {
		return issue, err
	}
	body, err := s.approvedVersion(ctx, in, issue.Body, bodies, signal)
	issue.Title, issue.Body = title, body
	return issue, err
}

func (s *Service) approvedVersion(ctx context.Context, in stepInput, current string, versions []access.Edit, signal time.Time) (string, error) {
	if len(versions) == 0 {
		return current, nil
	}
	for _, version := range versions {
		if !version.At.Before(signal) {
			if version.Editor == "" {
				// The account does not exist any more.
				continue
			}
			switch s.writer(ctx, in, version.Editor) {
			case safety.VerdictIgnore:
				continue
			case safety.VerdictWait:
				return "", errors.New("it is not known who edited the issue after the start signal")
			case safety.VerdictApply:
			}
		}
		if version.Lost {
			break
		}
		return version.Text, nil
	}
	return "", errors.New("somebody without write access edited the issue after the start signal, and GitHub does not show the approved text any more; edit the issue or give the signal again")
}

// editedText returns the text that the agent works from after an edit.
func (s *Service) editedText(ctx context.Context, in stepInput, stored, now string, versions []access.Edit) (string, safety.Verdict) {
	if now == stored {
		return stored, safety.VerdictApply
	}
	if len(versions) == 0 || versions[0].Lost {
		return stored, safety.VerdictWait
	}
	verdict := s.writer(ctx, in, versions[0].Editor)
	if verdict != safety.VerdictApply {
		return stored, verdict
	}
	return versions[0].Text, verdict
}
