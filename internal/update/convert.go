package update

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/instance"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/registry"
)

// Doubt is something in the files of an instance that a version cannot use.
type Doubt struct {
	Instance string `json:"instance"`
	Text     string `json:"text"`
}

// Readable looks whether this version can work with the files of every
// instance, also of one that does not run. With write, files with old names
// are written again. The caller keeps the earlier ones.
func Readable(paths home.Paths, write bool) []Doubt {
	out := []Doubt{}
	note := func(name string, err error) {
		if err != nil {
			out = append(out, Doubt{name, strings.ReplaceAll(err.Error(), paths.Root, "~/.fedor")})
		}
	}
	_, err := machine.LoadSettings(paths)
	note("", err)
	list, err := instance.List(paths)
	note("", err)
	for _, rec := range list {
		dir := instance.Dir{Home: paths, Name: rec.Name}
		if write {
			note(rec.Name, config.Convert(dir))
		}
		note(rec.Name, ReadState(dir))
	}
	return out
}

// ReadState reads everything that the services of an instance keep.
func ReadState(dir instance.Dir) error {
	_, settings := config.Load(config.Source{Instance: dir, Base: func(string) (string, bool, error) { return "", false, nil }})
	_, slots := registry.LoadSlots(dir.Slots())
	_, policy := registry.LoadPolicy(dir.Policy())
	_, claiming := registry.LoadClaiming(dir.Claiming())
	_, setup := registry.LoadSetup(dir.Setup())
	return errors.Join(settings, slots, policy, claiming, setup, readable(dir.State()))
}

// readable finds a damaged file that no reader above names.
func readable(dir string) error {
	entries, _ := os.ReadDir(dir)
	var out []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !kept(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err == nil && !json.Valid(data) {
			err = ferr.New(ferr.KindConfig, "state/"+entry.Name()+" is damaged")
		}
		out = append(out, err)
	}
	return errors.Join(out...)
}

// doubts asks an installed version what it cannot use.
func doubts(ctx context.Context, runner proc.Runner, executable, mode string) ([]Doubt, error) {
	result, err := runner.Run(ctx, "", executable, Entry, mode)
	if err != nil {
		return nil, err
	}
	var out []Doubt
	if err := json.Unmarshal([]byte(result.Stdout), &out); err != nil {
		return nil, ferr.Wrap(ferr.KindConfig, "the answer of the new version", err)
	}
	return out, nil
}

// convert keeps the files as they are and lets the new version write them in
// its form.
func (u Updater) convert(ctx context.Context, state *State) error {
	txn := state.Txn
	for _, name := range stateFiles(u.Home) {
		data, err := os.ReadFile(filepath.Join(u.Home.Root, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return ferr.Wrap(ferr.KindIO, "keep "+name, err)
		}
		if err := durable.WriteAtomic(filepath.Join(snapshotDir(u.Home, *txn), name), data); err != nil {
			return err
		}
	}
	txn.Kept = true
	err := save(u.Home, *state)
	var found []Doubt
	if err == nil {
		found, err = doubts(ctx, u.Runner, Program(u.Home, txn.New), ModeConvert)
	}
	if err != nil {
		return err
	}
	if len(found) > 0 {
		return ferr.New(ferr.KindConfig, "the files cannot be converted: "+found[0].Text)
	}
	return nil
}

// bringBack writes the files as they were before the conversion. Nobody else
// wrote them since, because every service holds.
func (u Updater) bringBack(txn Txn) error {
	root := snapshotDir(u.Home, txn)
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return ferr.Wrap(ferr.KindIO, "bring back the state", err)
		}
		name, _ := filepath.Rel(root, path)
		return durable.WriteAtomic(filepath.Join(u.Home.Root, name), data)
	})
}
