package loop

import (
	"cmp"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/access"
	"github.com/hemantic/fedor-the-developer/internal/claims"
	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/github"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/lock"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/metrics"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/retry"
	"github.com/hemantic/fedor-the-developer/internal/safety"
	"github.com/hemantic/fedor-the-developer/internal/sdlc"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

// Service is one dispatcher instance loop.
type Service struct {
	Home       home.Paths
	Record     instance.Record
	Dir        instance.Dir
	Checkout   string
	Owner      string
	Repo       string
	Runner     proc.Runner
	Now        func() time.Time
	Access     *access.Cache
	Sessions   map[int]*harness.Session
	Hold       *lock.Hold
	compare    *harness.Session
	compareTry int
	compareAt  time.Time
	repair     *harness.Session
	healing    *harness.Session
	ticks      int
	jobs       *jobBoard
	jobCtx     context.Context
	wake       chan struct{}
	scanned    map[int]look
	// collects marks the collectors' service. marked are the open issues that
	// Fedor opened about the repository itself.
	collects bool
	marked   map[string]int
	// gitFailures counts failed looks at a worktree in a row.
	gitMu       sync.Mutex
	gitFailures map[string]int
	claims      *claims.Store
	// sent says for each kind of write in this tick whether it got an answer.
	sent map[sentKey]bool
	// pulls finds the ticket of a pull request.
	pulls     map[int]int
	sharedErr string
	// github watches the budget that all instances of the account share.
	github *machine.GitHub
	// waiting says that a session of this tick got no place on the machine.
	waiting  bool
	placeErr string
	// The rest is what the metrics need. step is where the tick is now.
	counters metrics.Values
	gauges   metrics.Values
	step     string
	lastTick time.Time
	tickTook time.Duration
	maxSlots int
	blocked  string
	// version is the installed version that runs, or empty for a build of a
	// developer. The rest belongs to a switch of the version.
	version     string
	stopJobs    context.CancelFunc
	updateTried time.Time
	// outdated are the earlier names of settings that the log has named.
	outdated string
	// valid are the last settings without a mistake.
	valid       *config.Layers
	settingsErr string
	holdPoll    time.Duration
	settleLimit time.Duration
}

// Open loads one instance for the loop.
func Open(paths home.Paths, name, cwd string, runner proc.Runner) (*Service, error) {
	rec, dir, err := instance.Select(paths, name, cwd)
	if err != nil {
		return nil, err
	}
	owner, repo, ok := strings.Cut(rec.Repository, "/")
	if !ok {
		return nil, ferr.New(ferr.KindConfig, "repository must be owner/name")
	}
	budget := &machine.GitHub{Runner: runner, Home: paths}
	svc := &Service{
		github:   budget,
		counters: metrics.Load(dir.Counters()),
		Home:     paths,
		Record:   rec,
		Dir:      dir,
		Checkout: rec.Checkout,
		Owner:    owner,
		Repo:     repo,
		Runner:   budget,
		Now:      time.Now,
		Access:   access.NewCache(),
		Sessions: map[int]*harness.Session{},
		jobs:     newJobBoard(),
		jobCtx:   context.Background(),
		wake:     make(chan struct{}, 1),
		scanned:  map[int]look{},

		gitFailures: map[string]int{},
		claims:      &claims.Store{Runner: runner, Checkout: rec.Checkout, Name: rec.Name},
		sent:        map[sentKey]bool{},
		pulls:       map[int]int{},
		holdPoll:    updatePoll,
		settleLimit: jobsLimit,
	}
	program, _ := os.Executable()
	svc.version = update.Running(paths, program)
	budget.Now = svc.now
	return svc, nil
}

func (s *Service) now() time.Time {
	return s.Now()
}

func (s *Service) gh(layers config.Layers) github.Client {
	name := cmp.Or(layers.Harness.GHCommand, "gh")
	s.github.Use(name)
	return github.Client{Runner: s.Runner, GH: name, Owner: s.Owner, Repo: s.Repo}
}

// Tick runs one heartbeat. It makes no LLM call to read the process.
func (s *Service) Tick(ctx context.Context) error {
	started := s.now()
	err := s.heartbeat(ctx)
	s.record(ctx, started, err)
	return err
}

func (s *Service) heartbeat(ctx context.Context) error {
	s.step = "tick"
	hold, err := lock.Shared(s.Dir.StateLock())
	if err != nil {
		return err
	}
	defer func() { _ = hold.Close() }()
	s.waiting, s.placeErr = false, ""
	s.step = "fetch"
	in, err := s.observe(ctx)
	if err != nil {
		return err
	}
	in = s.readShared(ctx, in)
	s.maxSlots, s.blocked = in.layers.Service.MaxSlots, in.layers.Process.Labels.Blocked
	s.step = "reconcile"
	slots, err := registry.LoadSlots(s.Dir.Slots())
	if err != nil {
		return err
	}
	retries, err := retry.Load(s.Dir.Retries())
	if err != nil {
		return err
	}
	in.retries = &retries
	s.finishSetup(ctx, in)
	if err := s.reconcile(ctx, in, &slots); err != nil {
		return err
	}
	s.step = "service"
	if err := s.stepSlots(ctx, in, &slots); err != nil {
		return err
	}
	s.step = "merge-queue"
	damaged, err := s.stepLanding(ctx, in, &slots)
	if err != nil {
		return err
	}
	s.step = "claim"
	s.receive(ctx, in)
	if err := s.adoptOwned(ctx, in, &slots); err != nil {
		return err
	}
	if err := s.claimReady(ctx, in, &slots); err != nil {
		return err
	}
	s.step = "gc"
	s.watchSilent(ctx, in)
	s.syncClaims(ctx, in, slots)
	s.cleanupOrphans(ctx, in, slots)
	s.stepHeal(ctx, in, slots)
	s.stepRecovery(ctx, in, &slots)
	s.stepImprove(ctx, in)
	s.stepProcess(ctx, in)
	s.stepUpdate()
	policy := releaseSnapshots(in.policy, slots)
	policy = s.finishMismatch(ctx, in, policy)
	if err := registry.SavePolicy(s.Dir.Policy(), policy); err != nil {
		return err
	}
	if err := s.saveState(slots, retries); err != nil {
		return err
	}
	if err := s.pool(in.layers).Settle(s.waiting); err != nil {
		s.placeErr = err.Error()
	}
	return s.saveBeat(in, policy, damaged)
}

// observe reads the settings, the base branch, and GitHub once per tick.
func (s *Service) observe(ctx context.Context) (stepInput, error) {
	policy, err := registry.LoadPolicy(s.Dir.Policy())
	if err != nil {
		return stepInput{}, err
	}
	own, err := s.ownSettings()
	if err != nil {
		return stepInput{}, err
	}
	in := stepInput{client: s.gh(own)}
	s.github.Refresh(ctx)
	branch, branchErr := in.client.DefaultBranch(ctx)
	in.githubOK = branchErr == nil && !s.limited()
	switch {
	case !in.githubOK || !isDefaultPair(policy.Active.SDLC, policy.Text):
		if policy.Process.BaseBranch != "" {
			branch = policy.Process.BaseBranch
		}
	case policy.Process.BaseBranch != "":
		policy.Process.BaseBranch = branch
	}
	in.baseRead = in.githubOK && s.readBase(ctx, branch)
	layers, err := s.settings(ctx, branch)
	if err != nil {
		return stepInput{}, err
	}
	s.noteOutdated(layers.Outdated)
	layers.Process.BaseBranch = branch
	in.layers, in.policy, err = s.refreshPolicy(ctx, layers, policy)
	if err != nil {
		return stepInput{}, err
	}
	if in.githubOK && in.policy.Active.ID != "" {
		s.refreshRules(ctx, in.layers, in.policy.Digest)
	}
	in.noLabels = s.Record.NoLabels()
	if !in.noLabels && in.policy.Active.ID != "" {
		in.halt = s.checkLabels(ctx, in.client, in.layers, in.githubOK)
	}
	return in, nil
}

// noteOutdated says once which settings of the repository have a new name.
func (s *Service) noteOutdated(names []string) {
	notes := strings.Join(names, "; ")
	if notes != "" && notes != s.outdated {
		s.writeLog("these settings in .fedor/ need a pull request; nothing is broken yet: " + notes)
	}
	s.outdated = notes
}

// ownSettings reads only the files of the instance, or gives the last valid
// settings.
func (s *Service) ownSettings() (config.Layers, error) {
	layers, err := config.Load(config.Source{Instance: s.Dir, Base: s.noBase})
	if err != nil && s.valid != nil {
		return *s.valid, nil
	}
	return layers, err
}

// settings reads the files of the instance and of the base branch. A mistake in
// them does not stop a service that works already. The last valid settings stay
// in effect until the file is right again.
func (s *Service) settings(ctx context.Context, branch string) (config.Layers, error) {
	layers, err := config.Load(config.Source{Instance: s.Dir, Base: func(path string) (string, bool, error) {
		return config.ReadBaseFile(ctx, s.Runner, s.Checkout, branch, path)
	}})
	if err == nil {
		s.valid, s.settingsErr = &layers, ""
		return layers, nil
	}
	if s.valid == nil {
		return config.Layers{}, err
	}
	problem := err.Error() + "; the last valid settings stay in effect"
	if problem != s.settingsErr {
		s.writeLog(problem)
	}
	s.settingsErr = problem
	return *s.valid, nil
}

func (s *Service) readBase(ctx context.Context, branch string) bool {
	err := fetchBranch(ctx, s.Runner, s.Checkout, branch)
	if err != nil {
		s.writeLog("the base branch was not read: " + err.Error())
	}
	return err == nil
}

// finishSetup turns claiming on when the setup pull request is merged and the
// merged process is the active one. Until then the first ticket would run
// under the defaults. A pause that a person asked for stays.
func (s *Service) finishSetup(ctx context.Context, in stepInput) {
	setup, err := registry.LoadSetup(s.Dir.Setup())
	if err != nil || setup.Done || setup.PR == 0 || !in.githubOK {
		return
	}
	if !setup.Merged {
		if s.setupMerged(ctx, in, setup.PR) {
			setup.Merged = true
			_ = registry.SaveSetup(s.Dir.Setup(), setup)
			s.writeLog("the setup pull request is merged; claiming starts when its process is active")
			s.wakeUp()
		}
		return
	}
	if !in.baseRead || in.policy.Validation != sdlc.StatusValid {
		return
	}
	setup.Done = true
	claiming, _ := registry.LoadClaiming(s.Dir.Claiming())
	if claiming.Setup {
		_ = registry.SaveClaiming(s.Dir.Claiming(), registry.Claiming{})
	}
	_ = registry.SaveSetup(s.Dir.Setup(), setup)
	s.writeLog("the process of the setup pull request is active; claiming is on")
}

func (s *Service) setupMerged(ctx context.Context, in stepInput, number int) bool {
	pulls, err := in.client.Pulls(ctx, []string{registry.SetupBranch(s.Dir.Name)})
	return err == nil && slices.ContainsFunc(pulls, func(pull safety.Pull) bool {
		return pull.Number == number && pull.Merged
	})
}

// noBase leaves the repository files out while only the instance settings are
// known.
func (s *Service) noBase(string) (string, bool, error) { return "", false, nil }

// stepSlots moves every task once. The state is saved after each one, so a
// crash does not forget a session that has just started.
func (s *Service) stepSlots(ctx context.Context, in stepInput, slots *registry.File) error {
	for _, key := range slices.Sorted(maps.Keys(slots.Slots)) {
		if !s.owns(in, slots.Slots[key]) {
			continue
		}
		item := s.stepOwned(ctx, in, slots.Slots[key])
		slots.Slots[key] = item
		if item.Closed && item.Phase == "" && s.endClaim(ctx, in, item) {
			slots.StartSeen[key] = max(slots.StartSeen[key], lastID(item.SeenComments))
			delete(slots.Slots, key)
			delete(in.retries.Tasks, key)
		}
		if err := s.saveState(*slots, *in.retries); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) saveState(slots registry.File, retries retry.File) error {
	slots.Slots = maps.Clone(slots.Slots)
	maps.DeleteFunc(slots.Slots, func(_ string, item registry.Slot) bool { return item.Holder != "" })
	if err := registry.SaveSlots(s.Dir.Slots(), slots); err != nil {
		return err
	}
	return retry.Save(s.Dir.Retries(), retries)
}

func (s *Service) finishMismatch(ctx context.Context, in stepInput, policy registry.PolicyFile) registry.PolicyFile {
	if policy.Mismatch != "" && !policy.Reported {
		s.writeLog(policy.Mismatch)
	}
	s.collectRepair(ctx, in, policy)
	if policy.Validation == sdlc.StatusMismatch && in.holds(claims.RoleGeneral, s.me()) {
		s.offerRepair(ctx, in, policy)
	}
	return reportMismatch(policy)
}

func (s *Service) saveBeat(in stepInput, policy registry.PolicyFile, damaged bool) error {
	beat := registry.Heartbeat{At: s.now()}
	pause, _ := registry.LoadHarnessPause(s.Dir.HarnessPause())
	switch {
	case s.limited():
		api, until := s.github.Account().Used(s.now())
		beat.Error = "the GitHub budget for " + api + " requests is used up until " + until.UTC().Format(time.RFC3339)
	case !in.githubOK:
		beat.Error = "GitHub did not answer"
	case s.settingsErr != "":
		beat.Error = s.settingsErr
	case policy.Active.ID == "" && policy.Mismatch == "":
		beat.Error = "SDLC.md and .fedor/ are being compared; work starts when they agree"
	case s.sharedErr != "":
		beat.Error = s.sharedErr
	case in.halt.Halted:
		beat.Error = "missing labels: " + strings.Join(in.halt.Missing, ", ")
	case policy.Mismatch != "":
		beat.Error = policy.Mismatch
	case !harness.Available(s.Runner, in.layers.Harness):
		beat.Error = "the harness " + in.layers.Harness.Kind + " is not found from inside the service"
	case pause.Reason != "" && retry.HarnessBlocked(pause, s.now()):
		beat.Error = pause.Reason
	case s.placeErr != "":
		beat.Error = s.placeErr
	case damaged:
		beat.Error = "the file of the merge queue was damaged and kept aside; the queue is built again"
	}
	return registry.SaveHeartbeat(s.Dir.Heartbeat(), beat)
}

func (s *Service) checkLabels(ctx context.Context, client github.Client, layers config.Layers, githubOK bool) sdlc.Halt {
	configured := sdlc.ConfiguredLabels(layers.Process.Labels)
	read := sdlc.LabelsUnknown
	var present []string
	if githubOK {
		labels, err := client.Labels(ctx)
		if err == nil {
			read = sdlc.LabelsKnown
			present = labels
		}
	}
	halt := sdlc.EvaluateHalt(configured, present, read)
	prev, _ := registry.LoadHalt(s.Dir.Halt())
	file := registry.HaltFile{Halted: halt.Halted, Missing: halt.Missing, Notice: prev.Notice}
	if halt.Halted && !prev.Notice {
		file.Notice = true
		s.writeLog("missing labels: " + strings.Join(halt.Missing, ", "))
	}
	if !halt.Halted {
		file.Notice = false
	}
	_ = registry.SaveHalt(s.Dir.Halt(), file)
	return halt
}

func (s *Service) writeLog(text string) {
	_ = os.MkdirAll(s.Dir.Logs(), 0o755)
	line := s.now().UTC().Format(time.RFC3339) + " " + text + "\n"
	path := filepath.Join(s.Dir.Logs(), "dispatcher.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = file.WriteString(line)
	_ = file.Close()
}

// Run holds the lock and ticks until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	defer s.writeMetrics(false)
	return s.keepRunning(ctx, s.Dir.LockHold(), s.Dir.Lock(), func() {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.writeLog(err.Error())
			_ = registry.SaveHeartbeat(s.Dir.Heartbeat(), registry.Heartbeat{At: s.now(), Error: err.Error()})
		}
	}, func(service config.Service) int { return service.TickIntervalMs })
}

// keepRunning holds a lock and calls tick until ctx ends, or sooner when
// something wakes it.
func (s *Service) keepRunning(ctx context.Context, holdFile, lockFile string, tick func(), interval func(config.Service) int) error {
	hold, err := lock.Acquire(holdFile, lockFile)
	if err != nil {
		return err
	}
	s.Hold = hold
	defer func() { _ = hold.Close() }()
	jobCtx, stopJobs := context.WithCancel(context.Background())
	s.jobCtx, s.stopJobs = jobCtx, stopJobs
	defer s.jobs.wait.Wait()
	defer stopJobs()
	for {
		if err := s.admitted(ctx); err != nil || ctx.Err() != nil {
			return err
		}
		s.noteVersion()
		tick()
		timer := time.NewTimer(s.interval(interval))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-s.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// interval is read each time, so a change needs no restart.
func (s *Service) interval(pick func(config.Service) int) time.Duration {
	layers, err := config.Load(config.Source{Instance: s.Dir, Base: s.noBase})
	if err != nil || pick(layers.Service) <= 0 {
		return time.Minute
	}
	return time.Duration(pick(layers.Service)) * time.Millisecond
}

type stepInput struct {
	layers   config.Layers
	policy   registry.PolicyFile
	client   github.Client
	githubOK bool
	baseRead bool
	halt     sdlc.Halt
	noLabels bool
	retries  *retry.File
	// view is what the instances of the repository share. It is nil while
	// GitHub does not answer.
	view *claims.View
}
