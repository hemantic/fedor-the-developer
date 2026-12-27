package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// release is one version on GitHub. A withdrawn one is marked as a pre-release
// there, which also takes it out of the install command.
type release struct {
	version   string
	published time.Time
	withdrawn bool
}

// Archive is the name of the release archive for a platform. The archives call
// the processor x64 where the toolchain calls it amd64.
func Archive(system, arch string) string {
	if arch == "amd64" {
		arch = "x64"
	}
	return "fedor_" + system + "_" + arch + ".tar.gz"
}

func (u Updater) releases(ctx context.Context) ([]release, error) {
	result, err := u.Runner.Run(ctx, "", "gh", "api", "repos/"+machine.Source+"/releases?per_page=50")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Tag        string    `json:"tag_name"`
		Draft      bool      `json:"draft"`
		Prerelease bool      `json:"prerelease"`
		Published  time.Time `json:"published_at"`
		Assets     []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &raw); err != nil {
		return nil, ferr.Wrap(ferr.KindConfig, "releases", err)
	}
	var out []release
	for _, item := range raw {
		version := strings.TrimPrefix(item.Tag, "v")
		here := slices.ContainsFunc(item.Assets, func(asset struct {
			Name string `json:"name"`
		},
		) bool {
			return asset.Name == Archive(u.OS, u.Arch)
		})
		if !item.Draft && here && IsRelease(version) {
			out = append(out, release{version, item.Published, item.Prerelease})
		}
	}
	slices.SortFunc(out, func(a, b release) int {
		if Older(a.version, b.version) {
			return 1
		}
		return -1
	})
	return out, nil
}

// newest returns the newest usable release after current. A machine whose own
// version was withdrawn does not wait. The second result is a release that
// still waits for its delay.
func newest(list []release, current string, skipped []string, delay time.Duration, now time.Time) (string, *Waiting) {
	if slices.ContainsFunc(list, func(item release) bool { return item.version == current && item.withdrawn }) {
		delay = 0
	}
	var waiting *Waiting
	for _, item := range list {
		if item.withdrawn || slices.Contains(skipped, item.version) || IsRelease(current) && !Older(current, item.version) {
			continue
		}
		from := item.published.Add(delay)
		if !from.After(now) {
			return item.version, waiting
		}
		if waiting == nil {
			waiting = &Waiting{item.version, from}
		}
	}
	return "", waiting
}

// maxProgram is far above the size of the program, and stops an archive that
// would fill the disk.
const maxProgram = 1 << 30

// fetch installs a release beside the current version. Only an archive that
// the release workflow of this repository built from main is unpacked.
func (u Updater) fetch(ctx context.Context, version string) error {
	if _, err := os.Stat(Program(u.Home, version)); err == nil {
		return nil
	}
	if err := os.MkdirAll(u.Home.App(), 0o755); err != nil {
		return ferr.Wrap(ferr.KindIO, "app directory", err)
	}
	dir, err := os.MkdirTemp(u.Home.App(), ".download-")
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "download directory", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	name := Archive(u.OS, u.Arch)
	if _, err := u.Runner.Run(ctx, "", "gh", "release", "download", "v"+version, "--repo", machine.Source, "--pattern", name, "--dir", dir); err != nil {
		return err
	}
	archive := filepath.Join(dir, name)
	if err := verifyArchive(ctx, u.Runner, archive); err != nil {
		return err
	}
	unpacked := filepath.Join(dir, program)
	if err := unpack(archive, unpacked); err != nil {
		return err
	}
	about, err := askAbout(ctx, u.Runner, unpacked)
	if err != nil {
		return err
	}
	if about.Version != version {
		return ferr.New(ferr.KindConflict, "the archive of "+version+" contains the version "+about.Version)
	}
	return put(u.Home, unpacked, version)
}

func verifyArchive(ctx context.Context, runner proc.Runner, archive string) error {
	_, err := runner.Run(ctx, "", "gh", "attestation", "verify", archive, "--repo", machine.Source,
		"--signer-workflow", machine.Source+"/.github/workflows/release.yml", "--source-ref", "refs/heads/main")
	if err != nil {
		return ferr.Wrap(ferr.KindConflict, "the archive was not built by the release workflow of "+machine.Source, err)
	}
	return nil
}

// unpack takes the one program out of an archive and ignores everything else.
func unpack(archive, target string) error {
	file, err := os.Open(archive)
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "archive", err)
	}
	defer func() { _ = file.Close() }()
	plain, err := gzip.NewReader(file)
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "archive", err)
	}
	reader := tar.NewReader(plain)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return ferr.New(ferr.KindNotFound, "the archive has no program")
		}
		if err != nil {
			return ferr.Wrap(ferr.KindIO, "archive", err)
		}
		if header.Typeflag == tar.TypeReg && filepath.Clean(header.Name) == program && header.Size <= maxProgram {
			return writeProgram(target, reader)
		}
	}
}

func writeProgram(target string, from io.Reader) error {
	file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return ferr.Wrap(ferr.KindIO, "unpack", err)
	}
	_, err = io.Copy(file, from)
	if err := errors.Join(err, file.Close()); err != nil {
		return ferr.Wrap(ferr.KindIO, "unpack", err)
	}
	return nil
}

// About is what a version says about itself.
type About struct {
	Version string `json:"version"`
	// State is the format of the files that it keeps in ~/.fedor.
	State int `json:"state"`
}

// StateFormat grows when an earlier version could not read the files that this
// one writes.
const StateFormat = 1

func askAbout(ctx context.Context, runner proc.Runner, executable string) (About, error) {
	var out About
	result, err := runner.Run(ctx, "", executable, Entry, ModeAbout)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(result.Stdout), &out); err != nil {
		return out, ferr.Wrap(ferr.KindConfig, "what "+filepath.Base(executable)+" says about itself", err)
	}
	return out, nil
}

// prune removes the versions that nothing needs any more.
func prune(paths home.Paths, needed []string) {
	entries, _ := os.ReadDir(paths.App())
	for _, entry := range entries {
		if entry.IsDir() && !slices.Contains(needed, entry.Name()) {
			_ = os.RemoveAll(filepath.Join(paths.App(), entry.Name()))
		}
	}
}
