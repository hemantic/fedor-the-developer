package service

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Old is a loaded service of the earlier dispatcher program. That program had
// no instances, so only its unit says which checkout it serves.
type Old struct {
	Name     string
	Checkout string
	// Stop is the command that stops it and keeps it off at login.
	Stop string
}

var (
	oldPlistRoot  = regexp.MustCompile(`<key>FEDOR_REPO_ROOT</key>\s*<string>([^<]+)</string>`)
	oldPlistLabel = regexp.MustCompile(`<key>Label</key>\s*<string>([^<]+)</string>`)
	oldUnitRoot   = regexp.MustCompile(`(?m)^Environment=FEDOR_REPO_ROOT="?([^"\n]+)"?$`)
)

// OldServices lists the loaded services of the earlier program.
func (m Manager) OldServices(ctx context.Context) []Old {
	pattern := filepath.Join(m.UserHome, ".config", "systemd", "user", "*.service")
	read := m.oldUnit
	if m.OS == darwin {
		pattern, read = filepath.Join(m.UserHome, "Library", "LaunchAgents", "*.plist"), m.oldAgent
	}
	paths, _ := filepath.Glob(pattern)
	var found []Old
	for _, path := range paths {
		data, _ := os.ReadFile(path)
		if old, ok := read(ctx, path, string(data)); ok {
			found = append(found, old)
		}
	}
	return found
}

func (m Manager) oldAgent(ctx context.Context, _, text string) (Old, bool) {
	root, name := oldPlistRoot.FindStringSubmatch(text), oldPlistLabel.FindStringSubmatch(text)
	if root == nil || name == nil {
		return Old{}, false
	}
	target := m.domain() + "/" + unescape(name[1])
	return Old{
		Name: unescape(name[1]), Checkout: unescape(root[1]),
		Stop: "launchctl disable " + target + " && launchctl bootout " + target,
	}, m.run(ctx, "launchctl", "print", target) == nil
}

func (m Manager) oldUnit(ctx context.Context, path, text string) (Old, bool) {
	root := oldUnitRoot.FindStringSubmatch(text)
	if root == nil {
		return Old{}, false
	}
	// A unit that runs once a day is started by a timer of the same name.
	unit := filepath.Base(path)
	for _, name := range []string{unit, strings.TrimSuffix(unit, ".service") + ".timer"} {
		if m.run(ctx, "systemctl", "--user", "is-active", "--quiet", name) == nil {
			return Old{Name: name, Checkout: root[1], Stop: "systemctl --user disable --now " + name}, true
		}
	}
	return Old{}, false
}

func unescape(text string) string {
	var out string
	if xml.Unmarshal([]byte("<s>"+text+"</s>"), &out) != nil {
		return text
	}
	return out
}
