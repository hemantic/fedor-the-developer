// Package machine holds what all dispatchers on one machine share: the limit of
// running sessions and the GitHub budget of an account. There is no service
// behind it, only files with a short lock.
package machine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/names"
)

// Settings is ~/.fedor/machine/settings.json.
type Settings struct {
	// MaxSessions is how many agent sessions may run on this machine.
	MaxSessions int `json:"maxSessions"`
	// GitHubReserve is the percentage of the GitHub budget below which no new
	// ticket is taken.
	GitHubReserve int `json:"githubReserve"`
	// SelfImprovement lets the dispatcher work on its own repository once a day.
	SelfImprovement bool `json:"selfImprovement"`
	// Update says how the machine follows the releases.
	Update Update `json:"update"`
}

// Update is how the machine follows the releases of the dispatcher.
type Update struct {
	// Auto installs a release without a person after DelayHours.
	Auto       bool `json:"auto"`
	DelayHours int  `json:"delayHours"`
	// Pin is the version that the machine stays on.
	Pin string `json:"pin"`
}

// Defaults apply where the file says nothing.
func Defaults() Settings {
	return Settings{MaxSessions: 5, GitHubReserve: 20, Update: Update{Auto: true, DelayHours: 24}}
}

var settingNames = []string{"maxSessions", "githubReserve", "selfImprovement", "update.auto", "update.delayHours", "update.pin"}

func settingsPath(paths home.Paths) string { return filepath.Join(paths.Machine(), "settings.json") }

// LoadSettings reads the settings of the machine. A key that nobody reads is an
// error, as in every other settings file.
func LoadSettings(paths home.Paths) (Settings, error) {
	out := Defaults()
	data, err := os.ReadFile(settingsPath(paths))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, ferr.Wrap(ferr.KindIO, "machine settings", err)
	}
	var raw map[string]any
	if err := errors.Join(json.Unmarshal(data, &raw), json.Unmarshal(data, &out)); err != nil {
		return Defaults(), ferr.Wrap(ferr.KindConfig, "machine/settings.json", err)
	}
	if key, meant, found := names.Unknown(raw, settingNames); found {
		return Defaults(), ferr.Configf("machine/settings.json: %s is not a setting; the closest known name is %s", key, meant)
	}
	return out, out.check()
}

func (s Settings) check() error {
	switch {
	case s.MaxSessions < 1:
		return ferr.New(ferr.KindConfig, "machine/settings.json: maxSessions must be above zero")
	case s.GitHubReserve < 0 || s.GitHubReserve > 100:
		return ferr.New(ferr.KindConfig, "machine/settings.json: githubReserve is a percentage")
	case s.Update.DelayHours < 0:
		return ferr.New(ferr.KindConfig, "machine/settings.json: update.delayHours is negative")
	}
	return nil
}

// SaveSettings writes the settings of the machine.
func SaveSettings(paths home.Paths, settings Settings) error {
	if err := settings.check(); err != nil {
		return err
	}
	return durable.WriteJSON(settingsPath(paths), settings)
}
