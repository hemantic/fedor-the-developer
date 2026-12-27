// Package release chooses the commit and the number of the next release of the
// dispatcher. The release workflow builds and publishes it.
package release

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

const first = "0.1.0"

// Input is what the workflow knows.
type Input struct {
	Repository string
	// Workflow is the one whose green run a release needs.
	Workflow string
	Branch   string
	// Raise is the part of the number that grows: patch, minor, or major.
	Raise string
	// Paths are what goes into a release. Other changes start none.
	Paths []string
}

// Plan is the next release. Without a version, nothing is released and Reason
// says why.
type Plan struct {
	Version  string
	Commit   string
	Previous string
	Reason   string
}

// Next chooses the newest commit of the branch whose checks passed.
func Next(ctx context.Context, runner proc.Runner, in Input) (Plan, error) {
	previous, err := newest(ctx, runner, in.Repository)
	if err != nil {
		return Plan{}, err
	}
	commit, err := green(ctx, runner, in)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Commit: commit, Previous: previous}
	if commit == "" {
		plan.Reason = "no commit of " + in.Branch + " has passed its checks"
		return plan, nil
	}
	if previous == "" {
		plan.Version = first
		return plan, nil
	}
	tag := "v" + previous
	if _, err := runner.Run(ctx, "", "git", "merge-base", "--is-ancestor", tag, commit); err != nil {
		plan.Reason = "the newest commit that passed its checks is older than " + tag
		return plan, nil
	}
	changed, err := runner.Run(ctx, "", "git", append([]string{"diff", "--name-only", tag, commit, "--"}, in.Paths...)...)
	if err != nil {
		return Plan{}, err
	}
	if strings.TrimSpace(changed.Stdout) == "" {
		plan.Reason = "nothing that a release contains has changed since " + tag
		return plan, nil
	}
	plan.Version = raise(previous, in.Raise)
	return plan, nil
}

// newest is the highest number that was ever released. A withdrawn release
// counts, so its number is not used again.
func newest(ctx context.Context, runner proc.Runner, repository string) (string, error) {
	var list []struct {
		Tag string `json:"tag_name"`
	}
	if err := read(ctx, runner, &list, "api", "repos/"+repository+"/releases?per_page=100"); err != nil {
		return "", err
	}
	found := ""
	for _, item := range list {
		version := strings.TrimPrefix(item.Tag, "v")
		if update.IsRelease(version) && (found == "" || update.Older(found, version)) {
			found = version
		}
	}
	return found, nil
}

func green(ctx context.Context, runner proc.Runner, in Input) (string, error) {
	var runs []struct {
		SHA string `json:"headSha"`
	}
	if err := read(ctx, runner, &runs, "run", "list", "--repo", in.Repository, "--workflow", in.Workflow, "--branch", in.Branch, "--event", "push", "--status", "success", "--limit", "1", "--json", "headSha"); err != nil {
		return "", err
	}
	if len(runs) == 0 {
		return "", nil
	}
	return runs[0].SHA, nil
}

func read(ctx context.Context, runner proc.Runner, dest any, args ...string) error {
	result, err := runner.Run(ctx, "", "gh", args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(result.Stdout), dest); err != nil {
		return ferr.Wrap(ferr.KindConfig, "the answer of gh "+args[0], err)
	}
	return nil
}

func raise(version, part string) string {
	var numbers [3]int
	for i, text := range strings.Split(version, ".") {
		numbers[i], _ = strconv.Atoi(text)
	}
	switch part {
	case "major":
		numbers = [3]int{numbers[0] + 1}
	case "minor":
		numbers = [3]int{numbers[0], numbers[1] + 1}
	default:
		numbers[2]++
	}
	return fmt.Sprintf("%d.%d.%d", numbers[0], numbers[1], numbers[2])
}

// Run prints the plan as the outputs of a workflow step.
func Run(args []string, runner proc.Runner, stdout, stderr io.Writer) int {
	in := Input{}
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&in.Repository, "repo", "", "owner and name of the repository")
	flags.StringVar(&in.Workflow, "workflow", "", "workflow whose green run a release needs")
	flags.StringVar(&in.Branch, "branch", "main", "branch that is released")
	flags.StringVar(&in.Raise, "raise", "patch", "part of the number that grows: patch, minor, or major")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	in.Paths = flags.Args()
	if in.Repository == "" || in.Workflow == "" || len(in.Paths) == 0 || in.Raise != "patch" && in.Raise != "minor" && in.Raise != "major" {
		_, _ = fmt.Fprintln(stderr, "release needs --repo, --workflow, the paths of a release, and a known --raise")
		return 2
	}
	plan, err := Next(context.Background(), runner, in)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if plan.Version == "" {
		_, _ = fmt.Fprintln(stderr, "No release: "+plan.Reason)
	}
	_, _ = fmt.Fprintf(stdout, "version=%s\ncommit=%s\nprevious=%s\n", plan.Version, plan.Commit, plan.Previous)
	return 0
}
