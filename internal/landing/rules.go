package landing

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/github"
)

// Answer is what a write to the base branch led to.
type Answer string

const (
	// Done means GitHub accepted the write.
	Done Answer = "done"
	// Moved means the base branch or the pull request changed meanwhile.
	Moved Answer = "moved"
	// Refused means a rule or a hook forbids the write.
	Refused Answer = "refused"
	// Uncertain means the write may or may not have happened.
	Uncertain Answer = "uncertain"
)

func hasAny(text string, needles ...string) bool {
	return slices.ContainsFunc(needles, func(needle string) bool { return strings.Contains(text, needle) })
}

// ReadPush says what the output of a failed push means.
func ReadPush(text string) Answer {
	switch {
	case hasAny(text, "GH006", "GH013", "protected branch", "rule violations", "hook declined"):
		return Refused
	case hasAny(text, "non-fast-forward", "fetch first", "stale info", "cannot lock ref"):
		return Moved
	case hasAny(text, "hung up", "disconnect", "unable to access", "Could not read from remote", "timed out", "RPC failed"):
		return Uncertain
	case strings.Contains(text, "failed to push some refs"):
		// The project's own hook stopped the push.
		return Refused
	default:
		return Uncertain
	}
}

// ReadMerge says what the answer to a merge request means.
func ReadMerge(err error) Answer {
	if err == nil {
		return Done
	}
	text := err.Error()
	switch {
	case strings.Contains(text, "rate limit"):
		return Uncertain
	case hasAny(text, "HTTP 409", "was modified", "not mergeable", "out of date", "not up to date"):
		return Moved
	case hasAny(text, "HTTP 403", "HTTP 404", "HTTP 405", "HTTP 422"):
		return Refused
	default:
		return Uncertain
	}
}

// MergeMethod picks the first allowed method that keeps the history the
// repository wants. It is empty when there is none.
func MergeMethod(allowed []string, linear bool) string {
	for _, method := range allowed {
		if method != "merge" || !linear {
			return method
		}
	}
	return ""
}

// Verdicts keeps the last decision of each reviewer. A comment is no decision.
func Verdicts(reviews []github.Review) map[string]github.Review {
	last := map[string]github.Review{}
	for _, review := range reviews {
		switch review.State {
		case github.ReviewApproved, github.ReviewChanges, github.ReviewDismissed:
			last[review.Author] = review
		}
	}
	return last
}

// Gate says why a change may not land without a person. An empty answer lets
// it land.
func Gate(ship config.Ship, files []string) []string {
	var out []string
	tests := false
	for _, file := range files {
		tests = tests || startsWithAny(file, ship.TestPathPrefixes)
		switch {
		case slices.Contains(ship.DependencyFiles, file):
			out = append(out, fmt.Sprintf("`%s` changes the dependencies", file))
		case forbidden(ship, file):
			out = append(out, fmt.Sprintf("`%s` is on the list for a person", file))
		}
	}
	if !tests {
		out = append(out, "no test changed")
	}
	return out
}

// GateUpdate says why a dependency update may not land without a person. It
// brings no tests of its own, and CI is its evidence.
func GateUpdate(ship config.Ship, files []string) []string {
	var out []string
	for _, file := range files {
		switch {
		case !slices.Contains(ship.DependencyFiles, file):
			out = append(out, fmt.Sprintf("`%s` is not a dependency file", file))
		case ship.DependabotLockfileOnly && !lockFile(file):
			out = append(out, fmt.Sprintf("`%s` is not a lock file", file))
		}
	}
	return out
}

// lockFile goes by what names of such files have in common in any stack.
func lockFile(file string) bool {
	name := strings.ToLower(path.Base(file))
	return strings.Contains(name, "lock") || strings.HasSuffix(name, ".sum")
}

func forbidden(ship config.Ship, file string) bool {
	return slices.Contains(ship.ForbiddenPathExact, file) ||
		startsWithAny(file, ship.ForbiddenPathPrefixes) ||
		startsWithAny(file, ship.UIPathPrefixes) ||
		hasAny(file, ship.ForbiddenPathSubstrings...)
}

func startsWithAny(file string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(file, prefix) })
}
