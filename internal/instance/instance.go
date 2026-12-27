package instance

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
)

var (
	randRead  = rand.Read
	writeJSON = writeJSONFile
)

// DeclinedLabels in instance.json records an explicit choice to use no labels.
const DeclinedLabels = "labels"

const (
	hashBytes     = 3
	instanceFile  = "instance.json"
	agentsFile    = "AGENTS.md"
	notesFile     = "notes.md"
	secretsFile   = "secrets.env"
	settingsDir   = "settings"
	historyDir    = "history"
	stateDir      = "state"
	logsDir       = "logs"
	worktreesDir  = "worktrees"
	metricsDir    = "metrics"
	metricsFile   = "current.prom"
	serviceFile   = "service.json"
	harnessFile   = "harness.json"
	ingressFile   = "ingress.json"
	rulesFile     = "branch-rules.json"
	sdlcCheckFile = "sdlc-check.json"
	retriesFile   = "retries.json"
	lockFile      = "lock.json"
	queueFile     = "queue.json"
	slotsFile     = "slots.json"
	policyFile    = "policy.json"
	haltFile      = "halt.json"
	heartbeatFile = "heartbeat.json"
	claimingFile  = "claiming.json"
	harnessFileSt = "harness-pause.json"
	liveDir       = "live-process"
	stateLockFile = "state.lock"
	repairFile    = "sdlc-repair.json"
	healFile      = "self-heal.json"
	compareFile   = "sdlc-compare.json"
	skippedFile   = "skipped.json"
	countersFile  = "metrics.json"
	recoveryFile  = "recovery.json"
	inventoryFile = "inventory.json"
	setupFile     = "setup.json"
	ingressHold   = "ingress.hold"
	ingressLock   = "ingress-lock.json"
	processFile   = "process.json"
	serviceState  = "service.json"
	lockHoldFile  = "lock.hold"
)

// Record is the identity stored in instance.json.
type Record struct {
	Name              string   `json:"name"`
	Repository        string   `json:"repository"`
	Checkout          string   `json:"checkout"`
	DispatcherVersion string   `json:"dispatcherVersion"`
	Declined          []string `json:"declined"`
}

// NoLabels reports that the operator chose to work without labels. Then work
// starts only by the start command, and the dispatcher sets no label.
func (r Record) NoLabels() bool { return slices.Contains(r.Declined, DeclinedLabels) }

// Dir is one instance directory under the Fedor home.
type Dir struct {
	Home home.Paths
	Name string
}

// Root is ~/.fedor/<name>.
func (d Dir) Root() string { return d.Home.Instance(d.Name) }

// InstanceJSON is instance.json.
func (d Dir) InstanceJSON() string { return filepath.Join(d.Root(), instanceFile) }

// Settings is settings/.
func (d Dir) Settings() string { return filepath.Join(d.Root(), settingsDir) }

// ServiceJSON is settings/service.json.
func (d Dir) ServiceJSON() string { return filepath.Join(d.Settings(), serviceFile) }

// HarnessJSON is settings/harness.json.
func (d Dir) HarnessJSON() string { return filepath.Join(d.Settings(), harnessFile) }

// IngressJSON is settings/ingress.json.
func (d Dir) IngressJSON() string { return filepath.Join(d.Settings(), ingressFile) }

// Agents is the instance AGENTS.md.
func (d Dir) Agents() string { return filepath.Join(d.Root(), agentsFile) }

// Notes is notes.md.
func (d Dir) Notes() string { return filepath.Join(d.Root(), notesFile) }

// Secrets is secrets.env.
func (d Dir) Secrets() string { return filepath.Join(d.Root(), secretsFile) }

// History is history/.
func (d Dir) History() string { return filepath.Join(d.Root(), historyDir) }

// State is state/.
func (d Dir) State() string { return filepath.Join(d.Root(), stateDir) }

// Logs is logs/.
func (d Dir) Logs() string { return filepath.Join(d.Root(), logsDir) }

// Worktrees is worktrees/.
func (d Dir) Worktrees() string { return filepath.Join(d.Root(), worktreesDir) }

// Metrics is metrics/current.prom.
func (d Dir) Metrics() string { return filepath.Join(d.Root(), metricsDir, metricsFile) }

// BranchRules is state/branch-rules.json.
func (d Dir) BranchRules() string { return filepath.Join(d.State(), rulesFile) }

// SDLCCheck is state/sdlc-check.json.
func (d Dir) SDLCCheck() string { return filepath.Join(d.State(), sdlcCheckFile) }

// Retries is state/retries.json.
func (d Dir) Retries() string { return filepath.Join(d.State(), retriesFile) }

// Lock is state/lock.json.
func (d Dir) Lock() string { return filepath.Join(d.State(), lockFile) }

// Queue is state/queue.json.
func (d Dir) Queue() string { return filepath.Join(d.State(), queueFile) }

// Slots is state/slots.json.
func (d Dir) Slots() string { return filepath.Join(d.State(), slotsFile) }

// Policy is state/policy.json.
func (d Dir) Policy() string { return filepath.Join(d.State(), policyFile) }

// Halt is state/halt.json.
func (d Dir) Halt() string { return filepath.Join(d.State(), haltFile) }

// Heartbeat is state/heartbeat.json.
func (d Dir) Heartbeat() string { return filepath.Join(d.State(), heartbeatFile) }

// Claiming is state/claiming.json.
func (d Dir) Claiming() string { return filepath.Join(d.State(), claimingFile) }

// HarnessPause is state/harness-pause.json.
func (d Dir) HarnessPause() string { return filepath.Join(d.State(), harnessFileSt) }

// LiveProcess is state/live-process, the last matched pair from the base branch.
func (d Dir) LiveProcess() string { return filepath.Join(d.State(), liveDir) }

// StateLock is state/state.lock. The tick and the commands that change slots
// or retries take it, so neither overwrites the other.
func (d Dir) StateLock() string { return filepath.Join(d.State(), stateLockFile) }

// Repair is state/sdlc-repair.json.
func (d Dir) Repair() string { return filepath.Join(d.State(), repairFile) }

// Heal is state/self-heal.json.
func (d Dir) Heal() string { return filepath.Join(d.State(), healFile) }

// Inventory is state/inventory.json.
func (d Dir) Inventory() string { return filepath.Join(d.State(), inventoryFile) }

// Recovery is state/recovery.json.
func (d Dir) Recovery() string { return filepath.Join(d.State(), recoveryFile) }

// Counters is state/metrics.json, the counters that survive a restart.
func (d Dir) Counters() string { return filepath.Join(d.State(), countersFile) }

// Skipped is state/skipped.json.
func (d Dir) Skipped() string { return filepath.Join(d.State(), skippedFile) }

// Compare is state/sdlc-compare.json, the running comparison of SDLC.md and
// .fedor/.
func (d Dir) Compare() string { return filepath.Join(d.State(), compareFile) }

// Setup is state/setup.json, how far the connection of the repository got.
func (d Dir) Setup() string { return filepath.Join(d.State(), setupFile) }

// ServiceState is state/service.json, whether the service starts at login.
func (d Dir) ServiceState() string { return filepath.Join(d.State(), serviceState) }

// Ingress is state/ingress.json, which the collectors' service writes.
func (d Dir) Ingress() string { return filepath.Join(d.State(), ingressFile) }

// SourceDir is where the sessions that read an outside source run. It stays
// the same, because a harness may keep the login of an MCP server by directory.
func (d Dir) SourceDir(source string) string { return filepath.Join(d.State(), "ingress", source) }

// IngressHold is state/ingress.hold, the flock file of the collectors' service.
func (d Dir) IngressHold() string { return filepath.Join(d.State(), ingressHold) }

// IngressLock is state/ingress-lock.json.
func (d Dir) IngressLock() string { return filepath.Join(d.State(), ingressLock) }

// Process is state/process.json, the last look at the project's process.
func (d Dir) Process() string { return filepath.Join(d.State(), processFile) }

// LockHold is state/lock.hold, the flock file for the service.
func (d Dir) LockHold() string { return filepath.Join(d.State(), lockHoldFile) }

// NewName returns <repo>-<hash>. The hash is random and created once.
func NewName(repo string) (string, error) {
	slug := repoSlug(repo)
	if slug == "" {
		return "", ferr.New(ferr.KindConfig, "repository name is empty")
	}
	buf := make([]byte, hashBytes)
	if _, err := randRead(buf); err != nil {
		return "", ferr.Wrap(ferr.KindIO, "instance hash", err)
	}
	return slug + "-" + hex.EncodeToString(buf), nil
}

func repoSlug(repo string) string {
	repo = strings.TrimSpace(repo)
	repo = strings.TrimSuffix(repo, ".git")
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		repo = repo[i+1:]
	}
	repo = strings.ToLower(repo)
	var b strings.Builder
	for _, r := range repo {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('-')
	}
	return strings.Trim(b.String(), "-")
}

// Create writes a new instance directory with empty specialization files.
func Create(paths home.Paths, rec Record) (Dir, error) {
	if rec.Name == "" {
		return Dir{}, ferr.New(ferr.KindConfig, "instance name is empty")
	}
	if home.Reserved(rec.Name) {
		return Dir{}, ferr.Configf("instance name %q is reserved", rec.Name)
	}
	dir := Dir{Home: paths, Name: rec.Name}
	if err := paths.EnsureRoot(); err != nil {
		return Dir{}, err
	}
	if _, err := os.Stat(dir.InstanceJSON()); err == nil {
		return Dir{}, ferr.New(ferr.KindConflict, "instance already exists")
	}
	for _, path := range []string{dir.Root(), dir.Settings(), dir.History(), dir.State(), dir.Logs(), dir.Worktrees(), filepath.Dir(dir.Metrics())} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return Dir{}, ferr.Wrap(ferr.KindIO, "create instance directory", err)
		}
	}
	if rec.Declined == nil {
		rec.Declined = []string{}
	}
	if err := writeJSON(dir.InstanceJSON(), rec); err != nil {
		return Dir{}, err
	}
	if err := writeEmpty(dir.Agents()); err != nil {
		return Dir{}, err
	}
	if err := writeEmpty(dir.Notes()); err != nil {
		return Dir{}, err
	}
	if err := os.WriteFile(dir.Secrets(), []byte(""), 0o600); err != nil {
		return Dir{}, ferr.Wrap(ferr.KindIO, "create secrets.env", err)
	}
	return dir, nil
}

// Save rewrites instance.json of an existing instance.
func Save(dir Dir, rec Record) error { return writeJSON(dir.InstanceJSON(), rec) }

// Load reads instance.json.
func Load(paths home.Paths, name string) (Record, Dir, error) {
	dir := Dir{Home: paths, Name: name}
	data, err := os.ReadFile(dir.InstanceJSON())
	if err != nil {
		if os.IsNotExist(err) {
			return Record{}, Dir{}, ferr.Wrap(ferr.KindNotFound, "instance "+name, err)
		}
		return Record{}, Dir{}, ferr.Wrap(ferr.KindIO, "read instance.json", err)
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return Record{}, Dir{}, ferr.Wrap(ferr.KindConfig, "instance.json", err)
	}
	if rec.Name == "" {
		rec.Name = name
	}
	return rec, dir, nil
}

// List returns every directory that has an instance.json.
func List(paths home.Paths) ([]Record, error) {
	entries, err := os.ReadDir(paths.Root)
	if err != nil {
		if os.IsNotExist(err) {
			return []Record{}, nil
		}
		return nil, ferr.Wrap(ferr.KindIO, "list fedor home", err)
	}
	var out []Record
	for _, entry := range entries {
		if !entry.IsDir() || home.Reserved(entry.Name()) {
			continue
		}
		rec, _, err := Load(paths, entry.Name())
		if err != nil {
			if ferr.IsKind(err, ferr.KindNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Select finds one instance from --instance, a worktree, or the checkout.
func Select(paths home.Paths, requested, cwd string) (Record, Dir, error) {
	list, err := List(paths)
	if err != nil {
		return Record{}, Dir{}, err
	}
	if requested != "" {
		return selectNamed(paths, list, requested)
	}
	if rec, dir, ok := selectByWorktree(paths, list, cwd); ok {
		return rec, dir, nil
	}
	return selectByCheckout(paths, list, cwd)
}

func selectNamed(paths home.Paths, list []Record, requested string) (Record, Dir, error) {
	for _, rec := range list {
		if rec.Name == requested {
			return rec, Dir{Home: paths, Name: rec.Name}, nil
		}
	}
	return Record{}, Dir{}, ferr.New(ferr.KindNotFound, "instance "+requested+" was not found")
}

func selectByWorktree(paths home.Paths, list []Record, cwd string) (Record, Dir, bool) {
	cwd = filepath.Clean(cwd)
	for _, rec := range list {
		dir := Dir{Home: paths, Name: rec.Name}
		root := filepath.Clean(dir.Worktrees())
		if cwd == root || strings.HasPrefix(cwd, root+string(os.PathSeparator)) {
			return rec, dir, true
		}
	}
	return Record{}, Dir{}, false
}

func selectByCheckout(paths home.Paths, list []Record, cwd string) (Record, Dir, error) {
	cwd = filepath.Clean(cwd)
	var matches []Record
	for _, rec := range list {
		checkout := filepath.Clean(rec.Checkout)
		if cwd == checkout || strings.HasPrefix(cwd, checkout+string(os.PathSeparator)) {
			matches = append(matches, rec)
		}
	}
	switch len(matches) {
	case 0:
		return Record{}, Dir{}, ferr.New(ferr.KindNotFound, "no instance matches this directory")
	case 1:
		return matches[0], Dir{Home: paths, Name: matches[0].Name}, nil
	default:
		return Record{}, Dir{}, ferr.New(ferr.KindConflict, "several instances match this directory; pass --instance")
	}
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "encode "+filepath.Base(path), err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "write "+filepath.Base(path), err)
	}
	return nil
}

func writeEmpty(path string) error {
	if err := os.WriteFile(path, []byte(""), 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "write "+filepath.Base(path), err)
	}
	return nil
}
