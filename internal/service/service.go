// Package service keeps the services of one instance running under the
// service manager of the operating system.
package service

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

const (
	darwin = "darwin"
	linux  = "linux"
)

// Manager talks to launchd on macOS and to the systemd user manager on Linux.
type Manager struct {
	Runner   proc.Runner
	OS       string
	UserHome string
	UID      int
}

// Spec is one service of an instance. Name is its own, not always the one of
// the instance.
type Spec struct {
	Name     string
	Args     []string
	Program  string
	Checkout string
	Log      string
	Path     string
}

// Supported reports whether this machine has a known service manager.
func (m Manager) Supported() bool {
	switch m.OS {
	case darwin:
		return proc.Available(m.Runner, "launchctl")
	case linux:
		return proc.Available(m.Runner, "systemctl")
	default:
		return false
	}
}

func label(name string) string { return "com.fedor-the-developer." + name }

func systemdUnit(name string) string { return "fedor-" + name + ".service" }

// UnitPath is the file that the service manager reads for this instance.
func (m Manager) UnitPath(name string) string {
	if m.OS == darwin {
		return filepath.Join(m.UserHome, "Library", "LaunchAgents", label(name)+".plist")
	}
	return filepath.Join(m.UserHome, ".config", "systemd", "user", systemdUnit(name))
}

// Installed reports whether the instance has a unit.
func (m Manager) Installed(name string) bool {
	_, err := os.Stat(m.UnitPath(name))
	return err == nil
}

// Install writes the unit. It does not start the service.
func (m Manager) Install(ctx context.Context, spec Spec) error {
	path := m.UnitPath(spec.Name)
	text := systemdText(spec)
	if m.OS == darwin {
		text = launchdText(spec)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "service directory", err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return ferr.Wrap(ferr.KindIO, "write the service unit", err)
	}
	if m.OS == darwin {
		return nil
	}
	return m.run(ctx, "systemctl", "--user", "daemon-reload")
}

// launchdText keeps agent sessions alive when the service stops.
func launchdText(spec Spec) string {
	args := ""
	for _, arg := range append([]string{spec.Program}, spec.Args...) {
		args += "    <string>" + escape(arg) + "</string>\n"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + escape(label(spec.Name)) + `</string>
  <key>ProgramArguments</key>
  <array>
` + args + `  </array>
  <key>WorkingDirectory</key>
  <string>` + escape(spec.Checkout) + `</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>` + escape(spec.Path) + `</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>AbandonProcessGroup</key>
  <true/>
  <key>StandardOutPath</key>
  <string>` + escape(spec.Log) + `</string>
  <key>StandardErrorPath</key>
  <string>` + escape(spec.Log) + `</string>
</dict>
</plist>
`
}

func escape(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(text))
	return out.String()
}

func systemdText(spec Spec) string {
	return fmt.Sprintf(`[Unit]
Description=Fedor %s

[Service]
ExecStart=%s %s
WorkingDirectory=%s
Environment=%s
Restart=always
RestartSec=10
KillMode=process

[Install]
WantedBy=default.target
`, spec.Name, quote(spec.Program), strings.Join(spec.Args, " "), strings.ReplaceAll(spec.Checkout, "%", "%%"), quote("PATH="+spec.Path))
}

// quote makes one systemd word.
func quote(text string) string {
	return strings.ReplaceAll(strconv.Quote(text), "%", "%%")
}

func (m Manager) run(ctx context.Context, name string, args ...string) error {
	_, err := m.Runner.Run(ctx, "", name, args...)
	return err
}

func (m Manager) domain() string { return "gui/" + strconv.Itoa(m.UID) }

func (m Manager) target(name string) string { return m.domain() + "/" + label(name) }

// Start runs the service now. enabled says whether it also starts at login.
func (m Manager) Start(ctx context.Context, name string, enabled bool) error {
	if m.OS != darwin {
		return m.run(ctx, "systemctl", "--user", "start", systemdUnit(name))
	}
	if m.run(ctx, "launchctl", "print", m.target(name)) == nil {
		return nil
	}
	// launchd refuses to start a disabled service, even once.
	if err := m.run(ctx, "launchctl", "enable", m.target(name)); err != nil {
		return err
	}
	if err := m.run(ctx, "launchctl", "bootstrap", m.domain(), m.UnitPath(name)); err != nil {
		return err
	}
	if enabled {
		return nil
	}
	return m.run(ctx, "launchctl", "disable", m.target(name))
}

// Stop ends the service. Agent sessions keep running.
func (m Manager) Stop(ctx context.Context, name string) error {
	if m.OS != darwin {
		return m.run(ctx, "systemctl", "--user", "stop", systemdUnit(name))
	}
	if m.run(ctx, "launchctl", "print", m.target(name)) != nil {
		return nil
	}
	return m.run(ctx, "launchctl", "bootout", m.target(name))
}

// SetEnabled changes whether the service starts at login.
func (m Manager) SetEnabled(ctx context.Context, name string, enabled bool) error {
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	if m.OS != darwin {
		return m.run(ctx, "systemctl", "--user", verb, systemdUnit(name))
	}
	return m.run(ctx, "launchctl", verb, m.target(name))
}

// Uninstall removes the unit of a stopped service.
func (m Manager) Uninstall(ctx context.Context, name string) error {
	if m.OS != darwin && m.Installed(name) {
		if err := m.SetEnabled(ctx, name, false); err != nil {
			return err
		}
	}
	if err := os.Remove(m.UnitPath(name)); err != nil && !os.IsNotExist(err) {
		return ferr.Wrap(ferr.KindIO, "remove the service unit", err)
	}
	return nil
}
