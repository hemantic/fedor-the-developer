// Package settings changes the files of one instance and keeps every earlier
// version, so that a change can be taken back.
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
)

const (
	// ByPerson marks a change made with fedor tune.
	ByPerson = "person"
	// BySelfHeal marks a change the service made by itself.
	BySelfHeal = "self-heal"

	changeFile = "change.json"
	undoneDir  = "undone"
	idLayout   = "20060102T150405.000000000Z"
)

// Change is one entry of the history. The entry keeps the files as they were
// before the change.
type Change struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	By      string    `json:"by"`
	Reason  string    `json:"reason,omitempty"`
	Changed []string  `json:"changed"`
	Undone  bool      `json:"undone,omitempty"`
	// Kept names the files that the entry covers. Earlier entries do not say it.
	Kept []string `json:"kept,omitempty"`
}

func root(dir instance.Dir) string { return filepath.Join(dir.History(), "settings") }

// kept lists what a change may touch. The operator's AGENTS.md is not among
// them.
func kept(dir instance.Dir) []string {
	return []string{dir.ServiceJSON(), dir.HarnessJSON(), dir.Notes(), dir.IngressJSON()}
}

// covered lists the files of one entry. An entry from before the sources were
// kept says nothing about ingress.json.
func covered(dir instance.Dir, change Change) []string {
	return slices.DeleteFunc(kept(dir), func(path string) bool {
		return path == dir.IngressJSON() && !slices.Contains(change.Kept, filepath.Base(path))
	})
}

// Apply keeps the present files, runs edit, and checks the result. When edit
// or the check fails, the files are put back and the history has no entry.
func Apply(dir instance.Dir, change Change, edit func() error) error {
	change.ID = change.At.UTC().Format(idLayout)
	entry := filepath.Join(root(dir), change.ID)
	for _, path := range kept(dir) {
		change.Kept = append(change.Kept, filepath.Base(path))
	}
	if err := save(dir, entry); err != nil {
		return err
	}
	err := edit()
	if err == nil {
		_, err = config.Load(config.Source{Instance: dir})
	}
	if err == nil {
		err = durable.WriteJSON(filepath.Join(entry, changeFile), change)
	}
	if err != nil {
		if back := restore(covered(dir, change), entry); back != nil {
			return back
		}
		_ = os.RemoveAll(entry)
	}
	return err
}

// Merge writes values into one settings file. An object is merged with the
// object that is there.
func Merge(path string, values map[string]any) error {
	if len(values) == 0 {
		return nil
	}
	all := map[string]any{}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &all)
	}
	if err != nil && !os.IsNotExist(err) {
		return ferr.Wrap(ferr.KindConfig, filepath.Base(path), err)
	}
	merge(all, values)
	return durable.WriteJSON(path, all)
}

func merge(into, from map[string]any) {
	for key, value := range from {
		next, isObject := value.(map[string]any)
		old, hadObject := into[key].(map[string]any)
		if isObject && hadObject {
			merge(old, next)
			continue
		}
		into[key] = value
	}
}

// List returns the history, the latest change first.
func List(dir instance.Dir) []Change {
	paths, _ := filepath.Glob(filepath.Join(root(dir), "*", changeFile))
	var out []Change
	for _, path := range paths {
		var change Change
		data, _ := os.ReadFile(path)
		if json.Unmarshal(data, &change) == nil {
			out = append(out, change)
		}
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(b.ID, a.ID) })
	return out
}

// Latest returns the last change that is still in effect.
func Latest(dir instance.Dir) (Change, bool) {
	list := List(dir)
	i := slices.IndexFunc(list, func(change Change) bool { return !change.Undone })
	if i < 0 {
		return Change{}, false
	}
	return list[i], true
}

// Undo puts back the files from before one change. The files it replaces are
// kept in the entry.
func Undo(dir instance.Dir, change Change) error {
	entry := filepath.Join(root(dir), change.ID)
	if err := save(dir, filepath.Join(entry, undoneDir)); err != nil {
		return err
	}
	if err := restore(covered(dir, change), entry); err != nil {
		return err
	}
	change.Undone = true
	return durable.WriteJSON(filepath.Join(entry, changeFile), change)
}

func save(dir instance.Dir, entry string) error {
	if err := os.MkdirAll(entry, 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "settings history", err)
	}
	for _, path := range kept(dir) {
		if err := copyFile(path, filepath.Join(entry, filepath.Base(path))); err != nil {
			return err
		}
	}
	return nil
}

func restore(files []string, entry string) error {
	for _, path := range files {
		if err := copyFile(filepath.Join(entry, filepath.Base(path)), path); err != nil {
			return err
		}
	}
	return nil
}

// copyFile makes to the same as from. When from does not exist, to is removed.
func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if os.IsNotExist(err) {
		if err = os.Remove(to); err == nil || os.IsNotExist(err) {
			return nil
		}
	}
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "copy settings", err)
	}
	return durable.WriteAtomic(to, data)
}
