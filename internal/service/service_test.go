package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

const name = "example-app-aaa111"

// manager answers like launchctl and systemctl and remembers every call.
type manager struct {
	missing bool
	loaded  bool
	fail    string
	calls   []string
}

func (m *manager) LookPath(program string) (string, error) {
	if m.missing {
		return "", ferr.New(ferr.KindNotFound, program)
	}
	return program, nil
}

func (m *manager) Run(_ context.Context, _, program string, args ...string) (proc.Result, error) {
	call := program + " " + strings.Join(args, " ")
	m.calls = append(m.calls, call)
	if args[0] == "print" && !m.loaded || m.fail != "" && strings.Contains(call, m.fail) {
		return proc.Result{}, ferr.New(ferr.KindProcess, call)
	}
	return proc.Result{}, nil
}

func newManager(t *testing.T, system string) (Manager, *manager) {
	t.Helper()
	fake := &manager{}
	return Manager{Runner: fake, OS: system, UserHome: t.TempDir(), UID: 501}, fake
}

func spec() Spec {
	return Spec{Name: name, Args: []string{"daemon", "run", "--instance", name}, Program: "/fedor & co/fedor", Checkout: "/work/100% app", Log: "/log", Path: "/bin:/usr/bin"}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSupported(t *testing.T) {
	t.Parallel()
	for system, want := range map[string]bool{"darwin": true, "linux": true, "windows": false} {
		m, fake := newManager(t, system)
		if m.Supported() != want {
			t.Fatal(system)
		}
		fake.missing = true
		if m.Supported() {
			t.Fatal(system + " without its service manager")
		}
	}
}

func TestLaunchdLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fake := newManager(t, "darwin")
	must(t, m.Install(ctx, spec()))
	unit := filepath.Join(m.UserHome, "Library", "LaunchAgents", "com.fedor-the-developer."+name+".plist")
	data, err := os.ReadFile(unit)
	must(t, err)
	for _, want := range []string{"/fedor &amp; co/fedor", "<string>--instance</string>", "<key>AbandonProcessGroup</key>", "/work/100% app"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("no %s in %s", want, data)
		}
	}
	target := "gui/501/com.fedor-the-developer." + name
	must(t, m.Stop(ctx, name))
	must(t, m.Start(ctx, name, false))
	want := []string{"launchctl print " + target, "launchctl print " + target, "launchctl enable " + target, "launchctl bootstrap gui/501 " + unit, "launchctl disable " + target}
	if !slices.Equal(fake.calls, want) {
		t.Fatal(strings.Join(fake.calls, "\n"))
	}
	fake.loaded, fake.calls = true, nil
	must(t, m.Start(ctx, name, true))
	must(t, m.Stop(ctx, name))
	must(t, m.SetEnabled(ctx, name, true))
	if !slices.Equal(fake.calls, []string{"launchctl print " + target, "launchctl print " + target, "launchctl bootout " + target, "launchctl enable " + target}) {
		t.Fatal(strings.Join(fake.calls, "\n"))
	}
	fake.loaded = false
	must(t, m.Start(ctx, name, true))
	for _, step := range []string{" enable ", " bootstrap "} {
		fake.fail = step
		if m.Start(ctx, name, true) == nil {
			t.Fatal(step)
		}
	}
	must(t, m.Uninstall(ctx, name))
	must(t, m.Uninstall(ctx, name))
	if m.Installed(name) {
		t.Fatal("the unit is still there")
	}
}

func TestSystemdLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fake := newManager(t, "linux")
	must(t, m.Install(ctx, spec()))
	data, err := os.ReadFile(m.UnitPath(name))
	must(t, err)
	for _, want := range []string{`ExecStart="/fedor & co/fedor" daemon run --instance ` + name, "WorkingDirectory=/work/100%% app", "KillMode=process"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("no %s in %s", want, data)
		}
	}
	must(t, m.SetEnabled(ctx, name, true))
	must(t, m.Start(ctx, name, true))
	must(t, m.Stop(ctx, name))
	fake.fail = " disable "
	if m.Uninstall(ctx, name) == nil || !m.Installed(name) {
		t.Fatal("a unit that systemd still knows stays")
	}
	fake.fail = ""
	must(t, m.Uninstall(ctx, name))
	unit := "fedor-" + name + ".service"
	want := []string{"daemon-reload", "enable " + unit, "start " + unit, "stop " + unit, "disable " + unit, "disable " + unit}
	for i, call := range fake.calls {
		if call != "systemctl --user "+want[i] {
			t.Fatal(strings.Join(fake.calls, "\n"))
		}
	}
}

func TestUnitFileErrors(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t, "darwin")
	must(t, os.MkdirAll(filepath.Join(m.UnitPath(name), "x"), 0o755))
	if m.Install(context.Background(), spec()) == nil || m.Uninstall(context.Background(), name) == nil {
		t.Fatal("the unit path is a directory")
	}
	m.UserHome = filepath.Join(m.UserHome, "file")
	must(t, os.WriteFile(m.UserHome, nil, 0o644))
	if m.Install(context.Background(), spec()) == nil {
		t.Fatal("no directory for the unit")
	}
}
