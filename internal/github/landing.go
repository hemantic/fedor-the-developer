package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/safety"
)

// The decisions of a pull request review.
const (
	ReviewApproved  = "APPROVED"
	ReviewChanges   = "CHANGES_REQUESTED"
	ReviewDismissed = "DISMISSED"
	// ReviewRequired is the state of a pull request that lacks an approval.
	ReviewRequired = "REVIEW_REQUIRED"
)

// The merge states of a pull request that the dispatcher acts on.
const (
	MergeBehind  = "BEHIND"
	MergeDirty   = "DIRTY"
	MergeBlocked = "BLOCKED"
	MergeUnknown = "UNKNOWN"
)

// PullState is what decides whether one pull request may land.
type PullState struct {
	State    string `json:"state"`
	Draft    bool   `json:"isDraft"`
	Fork     bool   `json:"isCrossRepository"`
	Head     string `json:"headRefOid"`
	Branch   string `json:"headRefName"`
	Base     string `json:"baseRefName"`
	Merge    string `json:"mergeStateStatus"`
	Decision string `json:"reviewDecision"`
}

// PullState reads one pull request now.
func (c Client) PullState(ctx context.Context, number int) (PullState, error) {
	var out PullState
	result, err := c.Runner.Run(ctx, "", c.gh(), "pr", "view", strconv.Itoa(number), "--repo", c.repo(), "--json", "state,isDraft,isCrossRepository,headRefOid,headRefName,baseRefName,mergeStateStatus,reviewDecision")
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(result.Stdout), &out); err != nil {
		return out, ferr.Wrap(ferr.KindProcess, "pull request", err)
	}
	return out, nil
}

// Review is one submitted review of a pull request.
type Review struct {
	ID     int
	Author string
	State  string
	Body   string
	Head   string
}

// Reviews lists the submitted reviews, the oldest first.
func (c Client) Reviews(ctx context.Context, number int) ([]Review, error) {
	body, err := c.api(ctx, fmt.Sprintf("repos/%s/pulls/%d/reviews", c.repo(), number), "--paginate")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID     int    `json:"id"`
		State  string `json:"state"`
		Body   string `json:"body"`
		Commit string `json:"commit_id"`
		User   struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindProcess, "reviews", err)
	}
	var out []Review
	for _, item := range raw {
		out = append(out, Review{ID: item.ID, Author: item.User.Login, State: item.State, Body: item.Body, Head: item.Commit})
	}
	return out, nil
}

// PassedChecks names the checks and statuses that passed on one commit. A
// check that was skipped or is neutral counts as passed, as it does on GitHub.
// Of several checks with one name the newest counts. A check and a status with
// one name must both pass.
func (c Client) PassedChecks(ctx context.Context, sha string) (map[string]bool, error) {
	out, newest := map[string]bool{}, map[string]int{}
	commit := "repos/" + c.repo() + "/commits/" + sha
	err := c.pages(ctx, commit+"/check-runs?per_page=100", func(page checksPage) {
		for _, item := range page.Runs {
			if item.ID >= newest[item.Name] {
				newest[item.Name] = item.ID
				out[item.Name] = slices.Contains([]string{"success", "skipped", "neutral"}, item.Conclusion)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	err = c.pages(ctx, commit+"/status?per_page=100", func(page checksPage) {
		for _, item := range page.Statuses {
			passed, known := out[item.Name]
			out[item.Name] = item.State == "success" && (passed || !known)
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// checksPage is one page of the check runs or of the statuses.
type checksPage struct {
	Runs []struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		Conclusion string `json:"conclusion"`
	} `json:"check_runs"`
	Statuses []struct {
		Name  string `json:"context"`
		State string `json:"state"`
	} `json:"statuses"`
}

// pages reads every page of an answer. gh writes one object after another.
func (c Client) pages(ctx context.Context, path string, each func(checksPage)) error {
	body, err := c.api(ctx, path, "--paginate")
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(body))
	for first := true; first || dec.More(); first = false {
		var page checksPage
		if err := dec.Decode(&page); err != nil {
			return ferr.Wrap(ferr.KindProcess, "checks", err)
		}
		each(page)
	}
	return nil
}

// MergePull merges one pull request at the expected head. This request never
// puts it into GitHub's own queue and never turns auto-merge on.
func (c Client) MergePull(ctx context.Context, number int, head, method string) error {
	_, err := c.api(ctx, fmt.Sprintf("repos/%s/pulls/%d/merge", c.repo(), number), "-X", "PUT", "-f", "sha="+head, "-f", "merge_method="+method)
	return err
}

// CommentPull posts a comment of the dispatcher on a pull request.
func (c Client) CommentPull(ctx context.Context, number int, body string) error {
	return c.edit(ctx, number, "pr", "comment", strconv.Itoa(number), "--repo", c.repo(), "--body", body+"\n\n"+safety.AgentMarker)
}

// ClosePull closes one pull request without a merge.
func (c Client) ClosePull(ctx context.Context, number int) error {
	return c.edit(ctx, number, "pr", "close", strconv.Itoa(number), "--repo", c.repo())
}

// DropLabel removes a label from an issue or a pull request.
func (c Client) DropLabel(ctx context.Context, number int, label string) error {
	err := c.edit(ctx, number, "api", fmt.Sprintf("repos/%s/issues/%d/labels/%s", c.repo(), number, url.PathEscape(label)), "-X", "DELETE")
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		return nil
	}
	return err
}
