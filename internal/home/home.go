package home

import (
	"os"
	"path/filepath"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

const dirName = ".fedor"

var (
	userHomeDir = os.UserHomeDir
	removeFile  = os.Remove
)

// Paths locates machine and instance files under one Fedor home.
type Paths struct {
	Root string
}

// New returns paths rooted at root. Tests pass a temporary directory.
func New(root string) Paths {
	return Paths{Root: root}
}

// DefaultRoot returns <user home>/.fedor. It reads the operating-system home,
// not a dispatcher setting.
func DefaultRoot() (string, error) {
	userHome, err := userHomeDir()
	if err != nil {
		return "", ferr.Wrap(ferr.KindIO, "user home", err)
	}
	return filepath.Join(userHome, dirName), nil
}

// Machine is ~/.fedor/machine.
func (p Paths) Machine() string {
	return filepath.Join(p.Root, "machine")
}

// MachineMetrics is ~/.fedor/machine/metrics.
func (p Paths) MachineMetrics() string {
	return filepath.Join(p.Machine(), "metrics")
}

// App is ~/.fedor/app, where installed versions live.
func (p Paths) App() string {
	return filepath.Join(p.Root, "app")
}

// LegacyWorktrees is ~/.fedor/worktrees, which is not an instance.
func (p Paths) LegacyWorktrees() string {
	return filepath.Join(p.Root, "worktrees")
}

// Instance is ~/.fedor/<name>.
func (p Paths) Instance(name string) string {
	return filepath.Join(p.Root, name)
}

// EnsureRoot creates the Fedor home if it is missing.
func (p Paths) EnsureRoot() error {
	if p.Root == "" {
		return ferr.New(ferr.KindConfig, "fedor home is empty")
	}
	if err := os.MkdirAll(p.Root, 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "create fedor home", err)
	}
	return nil
}

// Writable reports whether the Fedor home can be created and written.
func (p Paths) Writable() error {
	if err := p.EnsureRoot(); err != nil {
		return err
	}
	probe := filepath.Join(p.Root, ".write-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return ferr.Wrap(ferr.KindIO, "fedor home is not writable", err)
	}
	if err := removeFile(probe); err != nil {
		return ferr.Wrap(ferr.KindIO, "remove write probe", err)
	}
	return nil
}

// Reserved reports whether name is a machine directory, not an instance.
func Reserved(name string) bool {
	switch name {
	case "machine", "app", "worktrees":
		return true
	default:
		return false
	}
}
