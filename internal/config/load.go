package config

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/defaults"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/names"
)

const (
	repoFedorDir = ".fedor"
	sdlcFile     = "SDLC.md"
)

const (
	// PermissionsNarrow lets a session edit files, run project commands, and
	// use the network.
	PermissionsNarrow = "narrow"
	// PermissionsFull removes the harness's own limits. Only the operator
	// chooses it.
	PermissionsFull = "full"
)

var readDefault = defaults.FS.ReadFile

// Source names where a load reads files.
type Source struct {
	Checkout string
	Instance instance.Dir
	// Base reads one file of the base branch. When it is set, project.json and
	// ingress.json come from it, and SDLC.md with process.json is left to the
	// caller, which activates that pair only after the two agree.
	Base func(path string) (string, bool, error)
}

// Load reads defaults, repository files, and instance settings together.
// Missing files keep the product default. A setting in the wrong layer, an
// unknown name, or a wrong value is an error. Settings are never read from
// the environment.
func Load(src Source) (Layers, error) {
	var layers Layers
	if err := loadDefaults(&layers); err != nil {
		return Layers{}, err
	}
	if err := loadSource(src, &layers); err != nil {
		return Layers{}, err
	}
	defaults := layers.Service.Retries.Default
	if src.Instance.Name != "" {
		if err := loadInstance(src.Instance, &layers); err != nil {
			return Layers{}, err
		}
	}
	fillRetries(&layers.Service.Retries, defaults)
	if err := validate(layers); err != nil {
		return Layers{}, err
	}
	layers.Outdated = outdated(src)
	return layers, nil
}

func loadDefaults(layers *Layers) error {
	sdlc, err := readDefault("SDLC.md")
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "default SDLC.md", err)
	}
	layers.SDLC = string(sdlc)
	if err := decodeDefault("process.json", &layers.Process); err != nil {
		return err
	}
	if err := decodeDefault("project.json", &layers.Project); err != nil {
		return err
	}
	if err := decodeDefault("ingress.json", &layers.RepoIngress); err != nil {
		return err
	}
	if err := decodeDefault("service.json", &layers.Service); err != nil {
		return err
	}
	if err := decodeDefault("harness.json", &layers.Harness); err != nil {
		return err
	}
	return decodeDefault("instance-ingress.json", &layers.InstanceIngress)
}

func decodeDefault(name string, dest any) error {
	data, err := readDefault(name)
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "default "+name, err)
	}
	return decodeStrict(name, data, dest)
}

func loadSource(src Source, layers *Layers) error {
	if src.Base == nil {
		return loadRepository(src.Checkout, layers)
	}
	files := []struct {
		name string
		dest any
	}{{"project.json", &layers.Project}, {"ingress.json", &layers.RepoIngress}}
	for _, file := range files {
		text, ok, err := src.Base(repoFedorDir + "/" + file.name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := decodeOwned(file.name, false, []byte(text), file.dest); err != nil {
			return err
		}
	}
	return nil
}

func loadRepository(checkout string, layers *Layers) error {
	if checkout == "" {
		return nil
	}
	if text, ok, err := readOptional(filepath.Join(checkout, sdlcFile)); err != nil {
		return err
	} else if ok {
		layers.SDLC = text
	}
	dir := filepath.Join(checkout, repoFedorDir)
	if err := loadOwnedFile(filepath.Join(dir, "process.json"), "process.json", false, &layers.Process); err != nil {
		return err
	}
	if err := loadOwnedFile(filepath.Join(dir, "project.json"), "project.json", false, &layers.Project); err != nil {
		return err
	}
	return loadOwnedFile(filepath.Join(dir, "ingress.json"), "ingress.json", false, &layers.RepoIngress)
}

func loadInstance(dir instance.Dir, layers *Layers) error {
	if err := loadOwnedFile(dir.ServiceJSON(), "service.json", true, &layers.Service); err != nil {
		return err
	}
	if err := loadOwnedFile(dir.HarnessJSON(), "harness.json", true, &layers.Harness); err != nil {
		return err
	}
	return loadOwnedFile(dir.IngressJSON(), "ingress.json", true, &layers.InstanceIngress)
}

func loadOwnedFile(path, name string, instanceFile bool, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return ferr.Wrap(ferr.KindIO, "read "+name, err)
	}
	return decodeOwned(name, instanceFile, data, dest)
}

func decodeOwned(name string, instanceFile bool, data []byte, dest any) error {
	raw, err := decodeObject(name, data)
	if err != nil {
		return err
	}
	if len(modern(fileOwner(name, instanceFile), raw)) > 0 {
		data, _ = json.Marshal(raw)
	}
	if err := rejectWrongLayer(name, instanceFile, raw); err != nil {
		return err
	}
	return decodeStrict(name, data, dest)
}

func decodeObject(name string, data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, ferr.Wrap(ferr.KindConfig, name, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, ferr.Configf("%s has trailing data", name)
	}
	return raw, nil
}

func decodeStrict(name string, data []byte, dest any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		return ferr.Wrap(ferr.KindConfig, name, err)
	}
	return nil
}

// rejectWrongLayer refuses a name that this file does not have. It says which
// file has it, or which name is the closest one.
func rejectWrongLayer(file string, instanceFile bool, raw map[string]any) error {
	want := fileOwner(file, instanceFile)
	key, meant, found := names.Unknown(raw, keysOf(want))
	if !found {
		return nil
	}
	if owner, ok := OwnerOf(key); ok {
		return ferr.Configf("%s is owned by %s, not %s", key, owner, want)
	}
	return ferr.Configf("%s: %s is not a setting; the closest known name is %s", file, key, meant)
}

func readOptional(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, ferr.Wrap(ferr.KindIO, "read "+filepath.Base(path), err)
	}
	return string(data), true, nil
}

func validate(layers Layers) error {
	if err := validateProcess(layers.Process); err != nil {
		return err
	}
	if err := validateHarness(layers.Harness); err != nil {
		return err
	}
	if err := validateIngress(layers.RepoIngress, layers.InstanceIngress); err != nil {
		return err
	}
	return validateRetries(layers.Service)
}

func validateIngress(repo RepoIngress, own InstanceIngress) error {
	for name, start := range map[string]string{"sentry": repo.Sentry.Start, "grafana": repo.Grafana.Start, "aikido": repo.Aikido.Start, "brokenBase": repo.BrokenBase.Start} {
		if start != "manual" && start != "auto" {
			return ferr.Configf("%s.start must be manual or auto, not %q", name, start)
		}
	}
	if own.MaxOpen < 0 || own.CheckEveryMin < 1 {
		return ferr.New(ferr.KindConfig, "maxOpen must not be negative, and checkEveryMin must be above zero")
	}
	return nil
}

var release = regexp.MustCompile(`^(0|[1-9]\d*)(\.(0|[1-9]\d*)){2}$`)

func validateProcess(process Process) error {
	if strings.TrimSpace(process.BaseBranch) == "" {
		return ferr.New(ferr.KindConfig, "baseBranch is empty")
	}
	if err := validateLabels(process.Labels); err != nil {
		return err
	}
	if err := validateCI(process.CI); err != nil {
		return err
	}
	if err := validateLanding(process.Landing); err != nil {
		return err
	}
	if process.MinVersion != "" && !release.MatchString(process.MinVersion) {
		return ferr.Configf("minVersion must be a release number such as 1.4.0, not %q", process.MinVersion)
	}
	return validateAuto(process)
}

// validateAuto refuses automatic landing without checks or without the lists
// that limit it. An empty list never means that everything may land.
func validateAuto(process Process) error {
	if process.Landing.Mode != "auto" {
		return nil
	}
	if !process.CI.Enabled {
		return ferr.New(ferr.KindConfig, "landing.mode auto needs CI, and ci.enabled is false")
	}
	ship := process.Ship
	if len(ship.ForbiddenPathPrefixes)+len(ship.ForbiddenPathExact)+len(ship.ForbiddenPathSubstrings)+len(ship.UIPathPrefixes) == 0 {
		return ferr.New(ferr.KindConfig, "landing.mode auto needs the paths that wait for a person, such as ship.forbiddenPathPrefixes")
	}
	if len(ship.TestPathPrefixes) == 0 {
		return ferr.New(ferr.KindConfig, "landing.mode auto needs ship.testPathPrefixes")
	}
	if len(ship.DependencyFiles) == 0 {
		return ferr.New(ferr.KindConfig, "landing.mode auto needs ship.dependencyFiles")
	}
	return nil
}

// fillRetries completes the default entry from the product, and every kind
// from the default entry of the instance.
func fillRetries(dst *Retries, product RetryOverride) {
	fillOverride(&dst.Default, product)
	fillOverride(&dst.AgentRun, dst.Default)
	fillOverride(&dst.Planning, dst.Default)
	fillOverride(&dst.Provision, dst.Default)
	fillOverride(&dst.Prepush, dst.Default)
	fillOverride(&dst.Conflict, dst.Default)
	fillOverride(&dst.CheckFailed, dst.Default)
	fillOverride(&dst.CIInfra, dst.Default)
	fillOverride(&dst.CIMissing, dst.Default)
	fillOverride(&dst.CIUnresolved, dst.Default)
	fillOverride(&dst.Source, dst.Default)
}

func fillOverride(dst *RetryOverride, defaults RetryOverride) {
	if dst.Count == nil {
		dst.Count = cloneInt(defaults.Count)
	}
	if dst.FirstPauseMin == nil {
		dst.FirstPauseMin = cloneInt(defaults.FirstPauseMin)
	}
	if dst.MaxPauseMin == nil {
		dst.MaxPauseMin = cloneInt(defaults.MaxPauseMin)
	}
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func validateRetries(service Service) error {
	if service.AccessTTLMs < 0 {
		return ferr.New(ferr.KindConfig, "accessTtlMs is negative")
	}
	if err := validateOverride("retries.default", service.Retries.Default, true); err != nil {
		return err
	}
	overrides := []struct {
		name  string
		value RetryOverride
	}{
		{"retries.agent-run", service.Retries.AgentRun},
		{"retries.planning", service.Retries.Planning},
		{"retries.provision", service.Retries.Provision},
		{"retries.prepush", service.Retries.Prepush},
		{"retries.source", service.Retries.Source},
		{"retries.conflict", service.Retries.Conflict},
		{"retries.check-failed", service.Retries.CheckFailed},
		{"retries.ci-infra", service.Retries.CIInfra},
		{"retries.ci-missing", service.Retries.CIMissing},
		{"retries.ci-unresolved", service.Retries.CIUnresolved},
	}
	for _, item := range overrides {
		if err := validateOverride(item.name, item.value, false); err != nil {
			return err
		}
	}
	return nil
}

// longestPauseMin is one day. No retry waits longer.
const longestPauseMin = 24 * 60

func validateOverride(name string, value RetryOverride, required bool) error {
	if required && (value.Count == nil || value.FirstPauseMin == nil || value.MaxPauseMin == nil) {
		return ferr.Configf("%s needs count, firstPauseMin, and maxPauseMin", name)
	}
	if value.Count != nil && *value.Count < 0 {
		return ferr.Configf("%s.count is negative", name)
	}
	if value.FirstPauseMin != nil && *value.FirstPauseMin < 1 {
		return ferr.Configf("%s.firstPauseMin is less than 1", name)
	}
	if value.MaxPauseMin != nil && (*value.MaxPauseMin < 1 || *value.MaxPauseMin > longestPauseMin) {
		return ferr.Configf("%s.maxPauseMin is not between 1 minute and one day", name)
	}
	if value.FirstPauseMin != nil && value.MaxPauseMin != nil && *value.FirstPauseMin > *value.MaxPauseMin {
		return ferr.Configf("%s.firstPauseMin is longer than maxPauseMin", name)
	}
	return nil
}

func validateLabels(labels Labels) error {
	roles := []struct {
		name  string
		value string
	}{
		{"go", labels.Go},
		{"planRequired", labels.PlanRequired},
		{"approved", labels.Approved},
		{"land", labels.Land},
		{"claimed", labels.Claimed},
		{"plan", labels.Plan},
		{"review", labels.Review},
		{"needsInput", labels.NeedsInput},
		{"blocked", labels.Blocked},
	}
	for _, role := range roles {
		if strings.TrimSpace(role.value) == "" {
			return ferr.Configf("labels.%s is empty", role.name)
		}
	}
	return nil
}

func validateCI(ci CI) error {
	if !ci.Enabled {
		return nil
	}
	if strings.TrimSpace(ci.Workflow) == "" || strings.TrimSpace(ci.Job) == "" {
		return ferr.New(ferr.KindConfig, "ci.workflow and ci.job are required when CI is on")
	}
	return nil
}

func validateLanding(landing Landing) error {
	switch landing.Method {
	case "queue", "pull-request":
	default:
		return ferr.Configf("landing.method %q is not queue or pull-request", landing.Method)
	}
	switch landing.Mode {
	case "command", "auto":
	default:
		return ferr.Configf("landing.mode %q is not command or auto", landing.Mode)
	}
	return nil
}

func validateHarness(harness Harness) error {
	switch harness.Permissions {
	case "", PermissionsNarrow, PermissionsFull:
	default:
		return ferr.Configf("harness permissions %q is not narrow or full", harness.Permissions)
	}
	if !slices.Contains(HarnessKinds, harness.Kind) {
		return ferr.Configf("harness kind %q is not supported", harness.Kind)
	}
	if harness.ReviewKind != "" && !slices.Contains(HarnessKinds, harness.ReviewKind) {
		return ferr.Configf("harness reviewKind %q is not supported", harness.ReviewKind)
	}
	return nil
}

// NamesInSDLC reports process names that SDLC.md does not mention.
func NamesInSDLC(sdlc string, process Process) []string {
	var missing []string
	needles := []string{
		process.BaseBranch,
		process.Labels.Go,
		process.Labels.PlanRequired,
		process.Labels.Approved,
		process.Labels.Land,
		process.Labels.Claimed,
		process.Labels.Plan,
		process.Labels.Review,
		process.Labels.NeedsInput,
		process.Labels.Blocked,
	}
	if process.CI.Enabled {
		needles = append(needles, process.CI.Workflow, process.CI.Job)
	}
	for _, needle := range needles {
		if needle == "" {
			continue
		}
		if !strings.Contains(sdlc, needle) {
			missing = append(missing, needle)
		}
	}
	return missing
}
