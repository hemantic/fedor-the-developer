package config

import (
	"context"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// ReadBaseFile reads one path from origin/<base>. A missing file is not ok. An
// error means that nobody knows whether the file is there.
func ReadBaseFile(ctx context.Context, runner proc.Runner, checkout, base, path string) (string, bool, error) {
	if runner == nil || checkout == "" || base == "" || path == "" {
		return "", false, nil
	}
	return readAt(ctx, runner, checkout, "origin/"+base, path)
}

func readAt(ctx context.Context, runner proc.Runner, checkout, revision, path string) (string, bool, error) {
	result, err := runner.Run(ctx, checkout, "git", "show", revision+":"+path)
	if err == nil {
		return result.Stdout, true, nil
	}
	// A failure of git must not look like a repository without settings.
	listed, listErr := runner.Run(ctx, checkout, "git", "ls-tree", "--name-only", revision, "--", path)
	if listErr == nil && strings.TrimSpace(listed.Stdout) == "" {
		return "", false, nil
	}
	return "", false, ferr.Wrap(ferr.KindProcess, "read "+path+" of "+revision, err)
}

// ReadBasePair reads SDLC.md and .fedor/process.json from origin/<base>. A
// missing file is the product default. It is not ok when the branch or a file
// that it has cannot be read.
func ReadBasePair(ctx context.Context, runner proc.Runner, checkout, base string) (string, string, bool) {
	if base == "" {
		return "", "", false
	}
	return ReadPairAt(ctx, runner, checkout, "origin/"+base)
}

// ReadPairAt reads the same pair from one commit.
func ReadPairAt(ctx context.Context, runner proc.Runner, checkout, revision string) (string, string, bool) {
	if runner == nil || checkout == "" || revision == "" {
		return "", "", false
	}
	if _, err := runner.Run(ctx, checkout, "git", "rev-parse", "--verify", "--quiet", revision+"^{commit}"); err != nil {
		return "", "", false
	}
	sdlcText, processText, err := DefaultPair()
	if err != nil {
		return "", "", false
	}
	for path, text := range map[string]*string{sdlcFile: &sdlcText, repoFedorDir + "/process.json": &processText} {
		found, ok, err := readAt(ctx, runner, checkout, revision, path)
		if err != nil {
			return "", "", false
		}
		if ok {
			*text = found
		}
	}
	return sdlcText, processText, true
}

// DefaultPair returns the default SDLC.md and process.json, which agree with
// each other.
func DefaultPair() (string, string, error) {
	sdlcText, err := readDefault(sdlcFile)
	if err != nil {
		return "", "", ferr.Wrap(ferr.KindIO, "default SDLC.md", err)
	}
	processText, err := readDefault("process.json")
	if err != nil {
		return "", "", ferr.Wrap(ferr.KindIO, "default process.json", err)
	}
	return string(sdlcText), string(processText), nil
}

// ParseProcess reads process.json over the product defaults, so a repository
// writes only what differs.
func ParseProcess(text string) (Process, error) {
	var process Process
	if err := decodeDefault("process.json", &process); err != nil {
		return Process{}, err
	}
	if err := decodeOwned("process.json", false, []byte(text), &process); err != nil {
		return Process{}, err
	}
	return process, validateProcess(process)
}
