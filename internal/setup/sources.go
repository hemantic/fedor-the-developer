package setup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/harness"
	"github.com/hemantic/fedor-the-developer/internal/ingress"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/registry"
	"github.com/hemantic/fedor-the-developer/internal/service"
	"github.com/hemantic/fedor-the-developer/internal/update"
)

const flagSources = "--sources"

// scope reads the settings of a repository whose base branch base reads.
func scope(dir instance.Dir, base func(path string) (string, bool, error)) (config.RepoIngress, error) {
	layers, err := config.Load(config.Source{Instance: dir, Base: base})
	return layers.RepoIngress, err
}

// usable lists the sources that .fedor/ingress.json of the repository describes
// completely.
func usable(scope config.RepoIngress) []string {
	out := []string{}
	for _, name := range ingress.Sources {
		if name != ingress.BrokenBase && len(ingress.Missing(name, scope)) == 0 {
			out = append(out, name)
		}
	}
	return out
}

// checkSources reads each source once. A source that does not answer now would
// only fail later without anybody at the keyboard.
func (m Machine) checkSources(ctx context.Context, settings config.Harness, scope config.RepoIngress, names []string) error {
	for _, name := range names {
		if !slices.Contains(ingress.Sources, name) {
			return &Stop{Reason: ReasonUsage, Flag: flagSources, Message: "no source is called " + name + "; the sources are " + strings.Join(ingress.Sources, ", ")}
		}
		if missing := ingress.Missing(name, scope); len(missing) > 0 {
			return &Stop{
				Reason: ReasonFailed, Flag: flagSources, Message: strings.Join(missing, ", ") + " is not set in .fedor/ingress.json on the base branch",
				Next: "Add it in a pull request, merge it, and run fedor tune --sources " + strings.Join(names, ","),
			}
		}
	}
	look := m.Look
	if look == nil {
		look = m.look
	}
	if m.DryRun {
		return nil
	}
	for _, name := range names {
		if name == ingress.BrokenBase {
			continue
		}
		if err := look(ctx, settings, name, scope); err != nil {
			return &Stop{
				Reason: ReasonFailed, Flag: flagSources, Message: ingress.Titles[name] + " did not answer through " + settings.Kind + ": " + err.Error(),
				Next: "Connect the MCP server of " + ingress.Titles[name] + " in " + settings.Kind + ", log in to it there, and try again",
			}
		}
	}
	return nil
}

func (m Machine) look(ctx context.Context, settings config.Harness, name string, scope config.RepoIngress) error {
	servers, err := harness.Servers(ctx, m.Runner, settings, name)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "fedor-source-")
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "check of a source", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	limited, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	text, err := harness.Ask(limited, m.Runner, settings, dir, ingress.Prompt(name, scope, time.Now().Add(-24*time.Hour)), servers)
	if err != nil {
		return err
	}
	_, _, err = ingress.Parse(name, scope, text)
	return err
}

const lookLimit = 10 * time.Minute

// sourceSwitches are the values of the ingress settings of an instance.
func sourceSwitches(names []string) map[string]any {
	out := map[string]any{}
	for name, key := range map[string]string{ingress.BrokenBase: "brokenBase", ingress.Sentry: "sentry", ingress.Grafana: "grafana", ingress.Aikido: "aikido"} {
		out[key] = map[string]bool{"enabled": slices.Contains(names, name)}
	}
	return out
}

// tuneSources checks the sources that an instance is to collect, and returns
// their settings.
func (m Machine) tuneSources(ctx context.Context, dir instance.Dir, rec instance.Record, text string) (map[string]any, error) {
	if text == "" {
		return map[string]any{}, nil
	}
	state, err := registry.LoadSetup(dir.Setup())
	if err != nil {
		return nil, err
	}
	layers, err := config.Load(config.Source{Instance: dir, Base: func(path string) (string, bool, error) {
		return config.ReadBaseFile(ctx, m.Runner, rec.Checkout, state.Base, path)
	}})
	if err != nil {
		return nil, err
	}
	names := words(text)
	return sourceSwitches(names), m.checkSources(ctx, layers.Harness, layers.RepoIngress, names)
}

// Collectors makes the second service of an instance match its settings: it
// exists only while a source is on. again replaces one that runs already.
func (m Machine) Collectors(ctx context.Context, dir instance.Dir, rec instance.Record, again bool) error {
	layers, err := config.Load(config.Source{Instance: dir})
	if err != nil || !m.Services.Supported() {
		return err
	}
	unit := machine.Collectors(rec.Name)
	if !ingress.Switched(layers.InstanceIngress) {
		return m.dropCollectors(ctx, unit)
	}
	choice, err := registry.LoadService(dir.ServiceState())
	if err != nil {
		return err
	}
	if m.Services.Installed(unit) && !again {
		return m.Services.Start(ctx, unit, !choice.Disabled)
	}
	return m.runService(ctx, service.Spec{
		Name: unit, Args: []string{"daemon", "run", "--collectors", "--instance", rec.Name}, Program: update.Starter(m.Home),
		Checkout: rec.Checkout, Log: filepath.Join(dir.Logs(), "ingress.log"), Path: m.Path,
	}, !choice.Disabled)
}

func (m Machine) dropCollectors(ctx context.Context, unit string) error {
	if !m.Services.Installed(unit) {
		return nil
	}
	if err := m.Services.Stop(ctx, unit); err != nil {
		return err
	}
	return m.Services.Uninstall(ctx, unit)
}

// runService replaces a service and starts it.
func (m Machine) runService(ctx context.Context, spec service.Spec, enabled bool) error {
	for _, step := range []func() error{
		func() error { return m.Services.Stop(ctx, spec.Name) },
		func() error { return m.Services.Install(ctx, spec) },
		func() error { return m.Services.SetEnabled(ctx, spec.Name, enabled) },
		func() error { return m.Services.Start(ctx, spec.Name, enabled) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}
