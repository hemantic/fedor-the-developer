package setup

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/landing"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/rules"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

const firstRunFile = registry.FirstRunFile

var writeJSON = durable.WriteJSON

// labelAbout describes the nine labels in the order of ConfiguredLabels.
var labelAbout = []string{
	"The ticket can be taken into work",
	"Plan first, then the work",
	"The plan is accepted",
	"Merge the finished work",
	"Fedor took the ticket",
	"Fedor waits for the approval of the plan",
	"The pull request waits for a person",
	"Fedor needs an answer from a person",
	"Fedor cannot continue without a person",
}

func defaultProcess() config.Process {
	_, text, _ := config.DefaultPair()
	process, _ := config.ParseProcess(text)
	return process
}

// normal drops case, numbers, and punctuation, so "1. Claimed" is "claimed".
func normal(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// mapLabels keeps the repository's own spelling of a label.
func mapLabels(labels config.Labels, present []string) config.Labels {
	own := func(name string) string {
		if slices.Contains(present, name) {
			return name
		}
		for _, candidate := range present {
			if normal(candidate) == normal(name) {
				return candidate
			}
		}
		return name
	}
	return config.Labels{
		Go: own(labels.Go), PlanRequired: own(labels.PlanRequired), Approved: own(labels.Approved),
		Land: own(labels.Land), Claimed: own(labels.Claimed), Plan: own(labels.Plan),
		Review: own(labels.Review), NeedsInput: own(labels.NeedsInput), Blocked: own(labels.Blocked),
	}
}

// files returns the files and labels the repository still needs. A file that
// is already on the base branch is not rewritten.
func (m Machine) files(ctx context.Context, offer Offer, takeCI bool) (map[string]string, []string, []string) {
	defaults := defaultProcess()
	process := defaults
	process.BaseBranch = offer.BaseBranch
	process.Labels = mapLabels(defaults.Labels, offer.present)
	if takeCI {
		process.CI = config.CI{Enabled: true, Workflow: offer.CI.Workflow, Job: offer.CI.Job}
	}
	out := map[string]string{}
	var warnings []string
	existing, hasProcess := m.baseFile(ctx, offer, ".fedor/process.json")
	if own, err := config.ParseProcess(existing); hasProcess && err == nil {
		process = own
	} else {
		out[".fedor/process.json"] = processText(process, defaults)
	}
	text, hasSDLC := m.baseFile(ctx, offer, "SDLC.md")
	if !hasSDLC {
		text = m.sdlcText(ctx, offer, process, defaults)
		out["SDLC.md"] = text
	}
	if check := sdlc.ScriptCheck(text, process); check.Status == sdlc.StatusMismatch {
		warnings = append(warnings, check.Sentence+". Name it in SDLC.md; until then the dispatcher takes no tickets")
	}
	warnings = append(warnings, m.landingWarnings(ctx, offer, process)...)
	if _, ok := m.baseFile(ctx, offer, ".fedor/project.json"); !ok {
		out[".fedor/project.json"] = m.projectText(ctx, offer)
	}
	halt := sdlc.EvaluateHalt(sdlc.ConfiguredLabels(process.Labels), offer.present, sdlc.LabelsKnown)
	return out, halt.Missing, warnings
}

// landingWarnings says what will keep ready work from landing. Rules that
// GitHub does not show now are read again by the service.
func (m Machine) landingWarnings(ctx context.Context, offer Offer, process config.Process) []string {
	if !process.CI.Enabled {
		return nil
	}
	owner, repo, _ := strings.Cut(offer.Repository, "/")
	read, err := rules.Read(ctx, m.Runner, "gh", owner, repo, process.BaseBranch)
	if err != nil {
		return nil
	}
	text := ""
	if offer.CI != nil && offer.CI.Workflow == process.CI.Workflow {
		text = offer.CI.text
	}
	var out []string
	for _, found := range landing.Obstacles(process, rules.Combine(read, process.BaseBranchRules), text) {
		out = append(out, found.Detail+". "+found.Fix)
	}
	return out
}

func processText(process, defaults config.Process) string {
	if process.BaseBranch == defaults.BaseBranch && process.Labels == defaults.Labels && process.CI == defaults.CI {
		_, text, _ := config.DefaultPair()
		return text
	}
	return encode(process)
}

func encode(value any) string {
	data, _ := json.MarshalIndent(value, "", "  ")
	return string(data) + "\n"
}

// projectText names the instruction files the repository already has. The
// commands stay empty until a person or an agent fills them in.
func (m Machine) projectText(ctx context.Context, offer Offer) string {
	project := config.Project{AgentsFiles: []string{}}
	for _, path := range []string{"AGENTS.md", "CLAUDE.md"} {
		if _, ok := m.baseFile(ctx, offer, path); ok {
			project.AgentsFiles = append(project.AgentsFiles, path)
		}
	}
	if len(project.AgentsFiles) == 0 {
		project.AgentsFiles = []string{"AGENTS.md"}
	}
	return encode(project)
}

// sdlcText writes the default process with the names of this repository.
func (m Machine) sdlcText(ctx context.Context, offer Offer, process, defaults config.Process) string {
	text, _, _ := config.DefaultPair()
	pairs := []string{"`" + defaults.BaseBranch + "`", "`" + process.BaseBranch + "`"}
	names := sdlc.ConfiguredLabels(process.Labels)
	for i, name := range sdlc.ConfiguredLabels(defaults.Labels) {
		pairs = append(pairs, "`"+name+"`", "`"+names[i]+"`")
	}
	if process.CI.Enabled {
		pairs = append(pairs, "CI is off until the repository turns it on. With CI off, a person merges on\nGitHub.",
			"CI is the workflow `"+process.CI.Workflow+"`. A pull request is ready for review when its job\n`"+process.CI.Job+"` passes.")
	}
	text = strings.NewReplacer(pairs...).Replace(text)
	for _, path := range []string{"CONTRIBUTING.md", ".github/CONTRIBUTING.md"} {
		if _, ok := m.baseFile(ctx, offer, path); ok {
			text += "\nThe rules in `" + path + "` also apply to every pull request.\n"
		}
	}
	return text
}
