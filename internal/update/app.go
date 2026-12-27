// Package update keeps the installed versions of the dispatcher on a machine,
// follows the releases, and switches all services from one version to another.
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
)

const (
	program = "fedor"
	// devBuild is the version of a build that no release made.
	devBuild = "dev"
)

func currentFile(paths home.Paths) string  { return filepath.Join(paths.App(), "current") }
func previousFile(paths home.Paths) string { return filepath.Join(paths.App(), "previous") }

// recoverFile names the version that finishes an interrupted switch. The
// starter reads it, because the new version may not start at all.
func recoverFile(paths home.Paths) string { return filepath.Join(paths.App(), "recover") }

// startsFile lists what the starter started during a switch. A version that
// ends before it can answer shows itself only there.
func startsFile(paths home.Paths) string { return filepath.Join(paths.App(), "starts") }

func starts(paths home.Paths, version string, unit Unit) int {
	data, _ := os.ReadFile(startsFile(paths))
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		words := strings.Fields(line)
		if len(words) > 0 && words[0] == version && slices.Contains(words, unit.Instance) && slices.Contains(words, "--collectors") == unit.Collectors {
			n++
		}
	}
	return n
}

func readName(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func writeName(path, version string) error { return durable.WriteAtomic(path, []byte(version+"\n")) }

// Current is the version that the machine uses. It is empty before the first
// installation.
func Current(paths home.Paths) string { return readName(currentFile(paths)) }

// Previous is the version that the machine used before.
func Previous(paths home.Paths) string { return readName(previousFile(paths)) }

// Program is the executable of an installed version.
func Program(paths home.Paths, version string) string {
	return filepath.Join(paths.App(), version, program)
}

// Starter is the command for people and services. It runs the current version.
func Starter(paths home.Paths) string { return filepath.Join(paths.Root, "bin", program) }

// Running is the installed version that an executable belongs to. It is empty
// for a build outside ~/.fedor/app.
func Running(paths home.Paths, executable string) string {
	app, err := filepath.EvalSymlinks(paths.App())
	if err != nil {
		return ""
	}
	path, err := filepath.EvalSymlinks(executable)
	if err != nil || filepath.Dir(filepath.Dir(path)) != app {
		return ""
	}
	return filepath.Base(filepath.Dir(path))
}

// IsRelease reports whether a version has the number of a release.
func IsRelease(version string) bool {
	_, ok := numbers(version)
	return ok
}

func numbers(version string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(version, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 || strconv.Itoa(number) != part {
			return out, false
		}
		out[i] = number
	}
	return out, true
}

// Older reports whether release a came before release b.
func Older(a, b string) bool {
	first, okA := numbers(a)
	second, okB := numbers(b)
	if !okA || !okB {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return first[i] < second[i]
		}
	}
	return false
}

// starterText never changes between versions, so units and people can keep its
// path.
func starterText(paths home.Paths) string {
	return `#!/bin/sh
# Runs the version of Fedor that this machine uses.
app=` + shellWord(paths.App()) + `
if [ -s "$app/recover" ]; then
  "$app/$(cat "$app/recover")/fedor" ` + Entry + ` ` + ModeResume + ` </dev/null >/dev/null 2>&1 &
  echo "$(cat "$app/current") $*" >> "$app/starts"
fi
if [ ! -s "$app/current" ]; then
  echo "No version of Fedor is installed in $app" >&2
  exit 1
fi
exec "$app/$(cat "$app/current")/fedor" "$@"
`
}

func shellWord(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }

func writeStarter(paths home.Paths) error {
	path := Starter(paths)
	if err := durable.WriteAtomic(path, []byte(starterText(paths))); err != nil {
		return err
	}
	if err := changeMode(path, 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "starter", err)
	}
	return nil
}

// put copies an executable into the directory of its version. An installed
// version is never changed.
func put(paths home.Paths, source, version string) error {
	target := Program(paths, version)
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "read the program", err)
	}
	if err := durable.WriteAtomic(target+".part", data); err != nil {
		return err
	}
	if err := changeMode(target+".part", 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "copy the program", err)
	}
	if err := renameFile(target+".part", target); err != nil {
		return ferr.Wrap(ferr.KindIO, "copy the program", err)
	}
	return nil
}

var (
	renameFile = os.Rename
	changeMode = os.Chmod
)

// Adopt makes sure that the machine has a version and a starter, and returns
// the version that it uses. The running program becomes that version when the
// machine has none, or when it is a newer build of a developer.
func Adopt(paths home.Paths, executable, version string) (string, error) {
	current := Current(paths)
	if current != "" && (Running(paths, executable) != "" || IsRelease(current)) {
		return current, writeStarter(paths)
	}
	name := version
	if !IsRelease(version) {
		data, err := os.ReadFile(executable)
		if err != nil {
			return "", ferr.Wrap(ferr.KindIO, "read the program", err)
		}
		sum := sha256.Sum256(data)
		name = devBuild + "-" + hex.EncodeToString(sum[:])[:12]
	}
	if err := put(paths, executable, name); err != nil {
		return "", err
	}
	if name != current {
		if err := activate(paths, current, name); err != nil {
			return "", err
		}
	}
	return name, writeStarter(paths)
}

// activate makes version the current one.
func activate(paths home.Paths, previous, version string) error {
	if previous != "" {
		if err := writeName(previousFile(paths), previous); err != nil {
			return err
		}
	}
	return writeName(currentFile(paths), version)
}
