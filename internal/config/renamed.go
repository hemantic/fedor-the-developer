package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/instance"
)

// rename is a setting that got another name in a later version. Both are
// written with dots. An empty new name means that the setting is gone.
type rename struct {
	owner    Owner
	old, now string
}

// renamed is every rename that an installation may still have. The dispatcher
// goes on reading the old names, and an update writes the files of the
// instances with the new ones.
var renamed = []rename{
	{OwnerService, "intakeTickIntervalMs", "ingressTickIntervalMs"},
	{OwnerService, "notifyHook", ""},
	{OwnerProject, "extraIncludes", ""},
}

// modern gives the values of a file their present names, and says what changed.
func modern(owner Owner, raw map[string]any) []string {
	var notes []string
	for _, item := range renamed {
		if item.owner != owner {
			continue
		}
		value, ok := pick(raw, item.old)
		if !ok {
			continue
		}
		if item.now == "" {
			notes = append(notes, item.old+" has no effect and can be removed")
			continue
		}
		place(raw, item.now, value)
		notes = append(notes, item.old+" is called "+item.now+" now")
	}
	return notes
}

// pick takes a value out of nested objects.
func pick(raw map[string]any, key string) (any, bool) {
	first, rest, nested := strings.Cut(key, ".")
	value, ok := raw[first]
	if !ok {
		return nil, false
	}
	if !nested {
		delete(raw, first)
		return value, true
	}
	inner, _ := value.(map[string]any)
	found, ok := pick(inner, rest)
	if ok && len(inner) == 0 {
		delete(raw, first)
	}
	return found, ok
}

// place writes a value, unless the file already has one under the new name.
func place(raw map[string]any, key string, value any) {
	first, rest, nested := strings.Cut(key, ".")
	if !nested {
		if _, ok := raw[first]; !ok {
			raw[first] = value
		}
		return
	}
	inner, ok := raw[first].(map[string]any)
	if !ok {
		inner = map[string]any{}
		raw[first] = inner
	}
	place(inner, rest, value)
}

// outdated names the settings in .fedor/ that a pull request should rename.
func outdated(src Source) []string {
	base := src.Base
	if base == nil {
		base = func(path string) (string, bool, error) {
			text, err := os.ReadFile(filepath.Join(src.Checkout, path))
			return string(text), err == nil, nil
		}
	}
	var notes []string
	for _, name := range []string{"process.json", "project.json", "ingress.json"} {
		text, _, _ := base(repoFedorDir + "/" + name)
		var raw map[string]any
		if json.Unmarshal([]byte(text), &raw) != nil {
			continue
		}
		for _, note := range modern(fileOwner(name, false), raw) {
			notes = append(notes, repoFedorDir+"/"+name+": "+note)
		}
	}
	return notes
}

// Convert writes the settings of an instance with their present names.
func Convert(dir instance.Dir) error {
	for name, path := range map[string]string{"service.json": dir.ServiceJSON(), "harness.json": dir.HarnessJSON(), "ingress.json": dir.IngressJSON()} {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return ferr.Wrap(ferr.KindIO, "read "+name, err)
		}
		raw, err := decodeObject(name, data)
		if err != nil {
			return err
		}
		if len(modern(fileOwner(name, true), raw)) == 0 {
			continue
		}
		if err := durable.WriteJSON(path, raw); err != nil {
			return err
		}
	}
	return nil
}
