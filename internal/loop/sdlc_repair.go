package loop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

const repairBranch = "fedor-sdlc-repair"

// RepairFile is the saved state of one .fedor/ repair pull request.
type RepairFile struct {
	Digest   string `json:"digest"`
	Branch   string `json:"branch"`
	Worktree string `json:"worktree"`
	Status   string `json:"status"`
	PR       int    `json:"pr,omitempty"`
	// PID and Start find the session again after a restart.
	PID   int       `json:"pid,omitempty"`
	Start time.Time `json:"start"`
}

// offerRepair starts one session that brings .fedor/ to an SDLC.md that no
// longer matches it.
func (s *Service) offerRepair(ctx context.Context, in stepInput, policy registry.PolicyFile) {
	digest := s.loadCheck().Digest
	if !in.githubOK || s.loadRepair().Digest == digest || s.repairRunning() {
		return
	}
	base := in.layers.Process.BaseBranch
	sdlcText, processText, ok := s.readProcessPair(ctx, base)
	if !ok {
		return
	}
	if !s.place(in, machine.KindRepair, machine.KindRepair) {
		return
	}
	worktree := filepath.Join(s.Dir.Worktrees(), repairBranch)
	if err := s.prepareRepairTree(ctx, base, worktree); err != nil {
		s.writeLog("no worktree to repair .fedor/: " + err.Error())
		return
	}
	session, err := s.startSession(in, machine.KindRepair, harness.Request{Worktree: worktree, Prompt: repairPrompt(digest, sdlcText, processText, policy.Mismatch)})
	if err != nil {
		return
	}
	s.repair = session
	s.saveRepair(RepairFile{Digest: digest, Branch: repairBranch, Worktree: worktree, Status: "running", PID: session.PID, Start: session.Started})
}

func (s *Service) collectRepair(ctx context.Context, in stepInput, policy registry.PolicyFile) {
	saved := s.loadRepair()
	if saved.Status != "running" || s.repairRunning() || !in.githubOK {
		return
	}
	saved.Status = "stale"
	if policy.Validation == sdlc.StatusMismatch && s.loadCheck().Digest == saved.Digest {
		saved.Status, saved.PR = s.publishRepair(ctx, in, saved)
	}
	s.saveRepair(saved)
	s.writeLog("the repair of .fedor/ ended: " + saved.Status)
}

// publishRepair opens a pull request when the session changed .fedor/ and
// nothing else. It returns how the repair ended.
func (s *Service) publishRepair(ctx context.Context, in stepInput, saved RepairFile) (string, int) {
	base := in.layers.Process.BaseBranch
	if err := commitAll(ctx, s.Runner, saved.Worktree, "Repair .fedor/ to match SDLC.md", false); err != nil {
		return "failed: " + err.Error(), 0
	}
	diff, err := git(ctx, s.Runner, saved.Worktree, "diff", "--name-only", remoteBase(base)+"...HEAD")
	if err != nil {
		return "failed: " + err.Error(), 0
	}
	if diff == "" {
		return "the session changed nothing", 0
	}
	for path := range strings.SplitSeq(diff, "\n") {
		if !strings.HasPrefix(path, ".fedor/") {
			return "refused, because the session changed " + path, 0
		}
	}
	if err := pushTo(ctx, s.Runner, saved.Worktree, saved.Branch); err != nil {
		return "failed: " + err.Error(), 0
	}
	pr, err := s.openRepairPR(ctx, in.layers, in.client, saved)
	if err != nil {
		return "failed: " + err.Error(), 0
	}
	return "opened", pr
}

func (s *Service) openRepairPR(ctx context.Context, layers config.Layers, client github.Client, saved RepairFile) (int, error) {
	pulls, err := client.Pulls(ctx, []string{saved.Branch})
	if err != nil {
		return 0, err
	}
	if open, ok := safety.CurrentPull(pulls, 1); ok {
		return open.Number, nil
	}
	body := "This pull request updates `.fedor/` to match `SDLC.md`. It does not change `SDLC.md`."
	return client.CreatePR(ctx, "Repair .fedor/ to match SDLC.md", body, saved.Branch, layers.Process.BaseBranch, false)
}

func (s *Service) prepareRepairTree(ctx context.Context, base, worktree string) error {
	_, _ = git(ctx, s.Runner, s.Checkout, "worktree", "remove", "--force", worktree)
	_, err := git(ctx, s.Runner, s.Checkout, "worktree", "add", "-B", repairBranch, worktree, remoteBase(base))
	return err
}

func (s *Service) repairRunning() bool {
	if s.repair != nil {
		return !s.repair.Ended()
	}
	saved := s.loadRepair()
	return !harness.Attach(saved.PID, saved.Start, saved.Worktree).Ended()
}

func (s *Service) loadRepair() RepairFile {
	var saved RepairFile
	data, err := os.ReadFile(s.Dir.Repair())
	if err != nil {
		return saved
	}
	_ = json.Unmarshal(data, &saved)
	return saved
}

func (s *Service) saveRepair(saved RepairFile) {
	_ = durable.WriteJSON(s.Dir.Repair(), saved)
}

func repairPrompt(digest, sdlcText, processText, notice string) string {
	var b strings.Builder
	b.WriteString("Repair .fedor/ so it matches SDLC.md. Do not edit SDLC.md. Change only files under .fedor/.\n")
	b.WriteString("digest ")
	b.WriteString(digest)
	b.WriteString("\nMismatch: ")
	b.WriteString(notice)
	b.WriteString("\n\nSDLC.md:\n")
	b.WriteString(sdlcText)
	b.WriteString("\n\nprocess.json:\n")
	b.WriteString(processText)
	return b.String()
}
