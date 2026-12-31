package loop

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/defaults"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/slot"
)

const outcomeRules = `When you stop, write .dispatch/outcome.json in this worktree:

{"status": "done", "summary": "What changed and how you checked it"}

Use one of these statuses:
- done: %s
- needs_input: you need an answer from a person. The summary is the question.
- blocked: you cannot continue. The summary says what stops you.
- no_change: nothing has to change. The summary says why.

Without this file the run counts as failed. The summary goes to GitHub as it is.
Do not push, do not open or merge a pull request, and do not wait for CI. The
dispatcher does that after you stop.`

// sessionPrompt tells the session what to do now. A new primary session gets
// its instructions in a fixed order and the approved text. A session for a
// narrow fix gets less, and a session that goes on gets only what is new.
func (s *Service) sessionPrompt(ctx context.Context, layers config.Layers, item registry.Slot, entry registry.Session, continues bool) (string, error) {
	bundle, err := s.instructions(layers, item)
	if err != nil {
		return "", err
	}
	work := s.fullTask(ctx, layers, item, bundle)
	switch {
	case continues:
		if err := writeSlotFile(item.Worktree, taskFile, strings.Join(work, "\n\n")+"\n"); err != nil {
			return "", err
		}
		parts := []string{phaseTask(item), "This session goes on. If you do not have its earlier messages, read .dispatch/" + taskFile + " first: it has the whole task."}
		if entry.Policy != item.Policy || entry.Phase != item.Phase {
			parts = append(parts, "A new phase begins, and these instructions replace the earlier ones.", bundle)
			parts = append(parts, planText(item)...)
		}
		work = parts
	case entry.Role == registry.RoleSide:
		work = []string{
			phaseTask(item), bundle,
			"Approved title: " + item.Stored.Title,
			"This session has one narrow job, which is described next. Do that and nothing else.",
		}
	}
	work = append(work, cmp.Or(item.Inbox, "Go on with the task from the state of this worktree."))
	if text := catalogText(item, entry.Name); text != "" {
		work = append(work, text)
	}
	done := "the work is finished and checked"
	if item.Phase == phasePlan {
		done = "the plan is written to .dispatch/plan.md"
	}
	work = append(work, fmt.Sprintf(outcomeRules, done), safety.PromptRules(),
		"After solving the problem that a task was stuck on, run fedor retry <issue> --reason \"...\".")
	return strings.Join(work, "\n\n") + "\n", nil
}

// instructions joins what the process, the repository, the operator, and
// self-heal say to every session.
func (s *Service) instructions(layers config.Layers, item registry.Slot) (string, error) {
	path := instanceInstructions(layers, s.Dir)
	instanceText, err := readOptional(path)
	if err != nil {
		return "", err
	}
	// Such a harness finds the instance's own file above the worktree. The
	// text itself would reach the session twice.
	if instanceText != "" && path == s.Dir.Agents() && harness.For(layers.Harness).Abilities().ParentInstructions {
		instanceText = "The operator's instructions for this instance are in " + path + ". Follow them after the rules above. Read the file if you do not have its text yet."
	}
	notes, _ := readOptional(s.Dir.Notes())
	return sdlc.Bundle(sdlc.Instructions{
		SDLC:       layers.SDLC,
		Repository: repositoryInstructions(layers, item.Worktree),
		Instance:   instanceText,
		Notes:      notes,
	}), nil
}

func (s *Service) fullTask(ctx context.Context, layers config.Layers, item registry.Slot, bundle string) []string {
	parts := []string{
		phaseTask(item),
		bundle,
		"Approved title: " + item.Stored.Title + "\n\nApproved text:\n" + approvedTextExcerpt(item.Issue, item.Stored.Body),
	}
	if item.Attempt > 1 && !item.Taken {
		parts = append(parts, "This is attempt "+registry.Key(item.Attempt)+". Earlier attempts used these branches: "+strings.Join(attemptBranches(item)[:item.Attempt-1], ", ")+".")
	}
	parts = append(parts, planText(item)...)
	if len(item.Sessions) > 0 {
		parts = append(parts, s.worktreeState(ctx, item, layers.Process.BaseBranch))
	}
	return parts
}

func planText(item registry.Slot) []string {
	if item.Phase != phaseImplement || item.Plan == "" {
		return nil
	}
	return []string{"Plan approved. Follow it:\n" + item.Plan}
}

func phaseTask(item registry.Slot) string {
	where := fmt.Sprintf("You are the dispatch harness agent for GitHub issue #%d. Work only in this worktree, on the branch %s. Every commit subject starts with \"#%d \".", item.Issue, item.Branch, item.Issue)
	if item.Taken {
		where = fmt.Sprintf("You are the dispatch harness agent for GitHub pull request #%d, which its author handed over. Work only in this worktree. Its branch %s belongs to the author: keep every commit of it and do not rewrite its history. Every commit subject starts with \"#%d \".", item.Issue, localBranch(item), item.Issue)
	}
	if item.Phase == phasePlan {
		return where + "\n\nYou are planning. Do not change the project. Study it, then write the plan to .dispatch/plan.md: what you will change, how you will check it, and what is unclear. A person approves the plan before the work starts."
	}
	return where + "\n\nYou are implementing. Leave the finished change in the worktree. The dispatcher commits what you did not commit."
}

func instanceInstructions(layers config.Layers, dir instance.Dir) string {
	if path := strings.TrimSpace(layers.Service.InstructionsFile); path != "" {
		return path
	}
	return dir.Agents()
}

// repositoryInstructions returns the repository's own files, or the product's
// fallback rules when there are none.
func repositoryInstructions(layers config.Layers, worktree string) string {
	var parts []string
	for _, name := range layers.Project.AgentsFiles {
		if data, err := os.ReadFile(filepath.Join(worktree, name)); err == nil {
			parts = append(parts, string(data))
		}
	}
	if len(parts) == 0 {
		data, _ := defaults.FS.ReadFile("prompts/base-agents.md")
		return string(data)
	}
	return strings.Join(parts, "\n\n")
}

func writeSlotFile(worktree, name, text string) error {
	if err := harness.Prepare(worktree); err != nil {
		return err
	}
	path := filepath.Join(worktree, ".dispatch", name)
	return cmp.Or(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644))
}

// writeOwner tells the people and agents in the worktree who holds the slot.
func writeOwner(item registry.Slot) {
	owner := cmp.Or(item.Owner, slot.OwnerHarness)
	text := fmt.Sprintf("{\"issue\": %d, \"phase\": %q, \"owner\": %q}\n", item.Issue, item.Phase, owner)
	_ = writeSlotFile(item.Worktree, "slot.json", text)
}
