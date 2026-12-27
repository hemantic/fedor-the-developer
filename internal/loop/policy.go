package loop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

// refreshPolicy activates the pair on the base branch once SDLC.md and
// process.json agree. Until then the last matched pair stays active.
func (s *Service) refreshPolicy(ctx context.Context, layers config.Layers, policy registry.PolicyFile) (config.Layers, registry.PolicyFile, error) {
	sdlcText, processText, ok := s.readProcessPair(ctx, layers.Process.BaseBranch)
	if !ok {
		return applyActive(layers, policy), policy, nil
	}
	digest := sdlc.DigestPair(sdlcText, processText)
	if digest == policy.Digest && policy.Active.ID != "" && policy.Validation == sdlc.StatusValid {
		policy.Active = s.markRevision(ctx, layers.Process.BaseBranch, policy.Active)
		policy.Snapshots[policy.Active.ID] = policy.Active
		return applyActive(layers, policy), policy, nil
	}
	process, err := config.ParseProcess(processText)
	if err != nil {
		return s.keepPending(layers, policy, digest, sdlc.StatusInvalid, "process.json is invalid: "+err.Error(), "")
	}
	if isDefaultPair(sdlcText, processText) {
		process.BaseBranch = layers.Process.BaseBranch
		return s.activatePair(ctx, layers, policy, digest, sdlcText, processText, process)
	}
	script := sdlc.ScriptCheck(sdlcText, process)
	if script.Status == sdlc.StatusMismatch {
		return s.keepPending(layers, policy, digest, sdlc.StatusMismatch, script.Sentence, script.Setting)
	}
	return s.finishCompare(ctx, layers, policy, digest, sdlcText, processText, process)
}

// isDefaultPair reports the product's own pair. It needs no comparison, and its
// base branch is the default branch of the repository.
func isDefaultPair(sdlcText, processText string) bool {
	defaultSDLC, defaultProcess, err := config.DefaultPair()
	return err == nil && sdlcText == defaultSDLC && processText == defaultProcess
}

func (s *Service) keepPending(layers config.Layers, policy registry.PolicyFile, digest, status, sentence, setting string) (config.Layers, registry.PolicyFile, error) {
	policy.Validation = status
	notice := mismatchNotice(sentence, setting)
	if policy.Mismatch != notice {
		policy.Reported = false
	}
	policy.Mismatch = notice
	s.saveCheck(sdlc.Check{Digest: digest, Status: status, Sentence: sentence, Setting: setting})
	_ = registry.SavePolicy(s.Dir.Policy(), policy)
	return applyActive(layers, policy), policy, nil
}

// finishCompare uses a saved result, or starts the comparison of this pair.
func (s *Service) finishCompare(ctx context.Context, layers config.Layers, policy registry.PolicyFile, digest, sdlcText, processText string, process config.Process) (config.Layers, registry.PolicyFile, error) {
	if check, ok := s.readAgentCheck(digest); ok {
		s.saveCheck(check)
		if check.Status == sdlc.StatusValid {
			return s.activatePair(ctx, layers, policy, digest, sdlcText, processText, process)
		}
		return s.keepPending(layers, policy, digest, check.Status, check.Sentence, check.Setting)
	}
	saved := s.loadCheck()
	if saved.Digest != digest {
		s.compareTry, s.compareAt = 0, time.Time{}
	}
	if saved.Digest == digest && saved.Status == sdlc.StatusValid {
		return s.activatePair(ctx, layers, policy, digest, sdlcText, processText, process)
	}
	policy.Validation = sdlc.StatusPending
	s.saveCheck(sdlc.Check{Digest: digest, Status: sdlc.StatusPending})
	s.startCompare(layers, digest, sdlcText, processText)
	_ = registry.SavePolicy(s.Dir.Policy(), policy)
	return applyActive(layers, policy), policy, nil
}

func (s *Service) activatePair(ctx context.Context, layers config.Layers, policy registry.PolicyFile, digest, sdlcText, processText string, process config.Process) (config.Layers, registry.PolicyFile, error) {
	version := s.markRevision(ctx, process.BaseBranch, sdlc.Version{ID: digest[:12], SDLC: sdlcText, Digest: digest})
	policy.Active = version
	policy.Text = processText
	policy.Process = process
	policy.Digest = digest
	policy.Validation = sdlc.StatusValid
	policy.Mismatch = ""
	policy.Snapshots[version.ID] = version
	policy.Processes[version.ID] = process
	if err := errors.Join(
		writeLive(s.Dir.LiveProcess(), "SDLC.md", sdlcText),
		writeLive(filepath.Join(s.Dir.LiveProcess(), ".fedor"), "process.json", processText),
		registry.SavePolicy(s.Dir.Policy(), policy),
	); err != nil {
		return layers, policy, err
	}
	s.saveCheck(sdlc.Check{Digest: digest, Status: sdlc.StatusValid})
	layers.SDLC = sdlcText
	layers.Process = process
	return layers, policy, nil
}

// markRevision names a commit from which another instance can read the pair.
func (s *Service) markRevision(ctx context.Context, branch string, version sdlc.Version) sdlc.Version {
	if version.Revision == "" {
		version.Revision, _ = git(ctx, s.Runner, s.Checkout, "rev-parse", remoteBase(branch))
	}
	return version
}

// readProcessPair reads the pair from branch. When its process.json names
// another base branch, that branch holds the live pair.
func (s *Service) readProcessPair(ctx context.Context, branch string) (string, string, bool) {
	sdlcText, processText, ok := config.ReadBasePair(ctx, s.Runner, s.Checkout, branch)
	if !ok {
		return "", "", false
	}
	process, err := config.ParseProcess(processText)
	if err != nil || process.BaseBranch == branch || isDefaultPair(sdlcText, processText) {
		return sdlcText, processText, true
	}
	if fetchBranch(ctx, s.Runner, s.Checkout, process.BaseBranch) != nil {
		return sdlcText, processText, true
	}
	return config.ReadBasePair(ctx, s.Runner, s.Checkout, process.BaseBranch)
}

func mismatchNotice(sentence, setting string) string {
	if setting == "" || strings.Contains(sentence, setting) {
		return sentence
	}
	if sentence == "" {
		return setting
	}
	return sentence + " (" + setting + ")"
}

func reportMismatch(policy registry.PolicyFile) registry.PolicyFile {
	policy.Reported = policy.Mismatch != ""
	return policy
}

func applyActive(layers config.Layers, policy registry.PolicyFile) config.Layers {
	if policy.Active.ID == "" {
		return layers
	}
	layers.SDLC = policy.Active.SDLC
	if policy.Process.BaseBranch != "" {
		layers.Process = policy.Process
	}
	return layers
}

func processFor(policy registry.PolicyFile, version string, fallback config.Process) config.Process {
	if process, ok := policy.Processes[version]; ok && process.BaseBranch != "" {
		return process
	}
	return fallback
}

func releaseSnapshots(policy registry.PolicyFile, slots registry.File) registry.PolicyFile {
	used := map[string]struct{}{}
	if policy.Active.ID != "" {
		used[policy.Active.ID] = struct{}{}
	}
	for _, item := range slots.Slots {
		if item.Policy != "" {
			used[item.Policy] = struct{}{}
		}
	}
	for id := range policy.Snapshots {
		if _, ok := used[id]; !ok {
			delete(policy.Snapshots, id)
			delete(policy.Processes, id)
		}
	}
	return policy
}
