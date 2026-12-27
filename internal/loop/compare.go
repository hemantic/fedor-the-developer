package loop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/rules"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
)

func (s *Service) compareDir() string {
	return filepath.Join(s.Dir.State(), "sdlc-compare")
}

func (s *Service) loadCheck() sdlc.Check {
	var check sdlc.Check
	data, err := os.ReadFile(s.Dir.SDLCCheck())
	if err != nil {
		return check
	}
	_ = json.Unmarshal(data, &check)
	return check
}

func (s *Service) saveCheck(check sdlc.Check) {
	_ = durable.WriteJSON(s.Dir.SDLCCheck(), check)
}

func (s *Service) readAgentCheck(digest string) (sdlc.Check, bool) {
	data, err := os.ReadFile(filepath.Join(s.compareDir(), ".dispatch", "sdlc-compare.json"))
	if err != nil {
		return sdlc.Check{}, false
	}
	return sdlc.ParseAgent(string(data), digest)
}

// startCompare starts one comparison. When it ends without a result, the next
// one waits for a growing pause.
func (s *Service) startCompare(layers config.Layers, digest, sdlcText, processText string) {
	if s.compareRunning() || s.now().Before(s.compareAt) || s.launchesPaused() {
		return
	}
	in := stepInput{layers: layers}
	if !s.place(in, machine.KindCompare, machine.KindCompare) {
		return
	}
	dir := s.compareDir()
	files := map[string]string{"SDLC.md": sdlcText, ".fedor/process.json": processText}
	for name, text := range files {
		if err := writeLive(filepath.Dir(filepath.Join(dir, name)), filepath.Base(name), text); err != nil {
			s.writeLog(err.Error())
			return
		}
	}
	_ = os.Remove(filepath.Join(dir, ".dispatch", "sdlc-compare.json"))
	session, err := s.startSession(in, machine.KindCompare, harness.Request{Worktree: dir, Prompt: sdlc.Prompt(digest, sdlcText, processText)})
	if err != nil {
		return
	}
	s.compare = session
	_ = registry.SaveRun(s.Dir.Compare(), registry.Run{PID: session.PID, Start: session.Started})
	s.compareTry++
	s.compareAt = s.now().Add(retry.Pause(retry.PolicyFor(layers.Service.Retries, retry.KindAgentRun), s.compareTry))
}

// compareRunning also finds a comparison that began before a restart.
func (s *Service) compareRunning() bool {
	if s.compare == nil {
		run := registry.LoadRun(s.Dir.Compare())
		s.compare = harness.Attach(run.PID, run.Start, s.compareDir())
	}
	return !s.compare.Ended()
}

// refreshRules reads the rules of the base branch once for each pair of
// SDLC.md and process.json. A failed read keeps the last report, and the next
// look tries again.
func (s *Service) refreshRules(ctx context.Context, layers config.Layers, digest string) {
	saved, err := rules.Load(s.Dir.BranchRules())
	if err == nil && saved.Digest == digest {
		return
	}
	github, err := rules.Read(ctx, s.Runner, s.gh(layers).GH, s.Owner, s.Repo, layers.Process.BaseBranch)
	if err != nil {
		return
	}
	report := rules.Combine(github, layers.Process.BaseBranchRules)
	report.BaseBranch = layers.Process.BaseBranch
	report.Digest = digest
	report.ReadAt = s.now()
	if err := durable.WriteJSON(s.Dir.BranchRules(), report); err != nil {
		s.writeLog(err.Error())
	}
}
