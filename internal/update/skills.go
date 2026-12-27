package update

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/machine"
	"github.com/hemantic/fedor-the-developer/skills"
)

// Skills is ~/.fedor/machine/skills.json: where the skills of the dispatcher
// were put, and what was written there.
type Skills struct {
	Dirs []string `json:"dirs"`
	// Files are the hashes of the written files by path.
	Files map[string]string `json:"files"`
	// Kept are the files that somebody changed. An update leaves them alone.
	Kept []string `json:"kept,omitempty"`
}

func skillsPath(paths home.Paths) string { return filepath.Join(paths.Machine(), "skills.json") }

// LoadSkills reads where the skills are.
func LoadSkills(paths home.Paths) (Skills, error) {
	out := Skills{Files: map[string]string{}}
	return out, readJSON(skillsPath(paths), &out)
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// skillDirs are the places where the supported harnesses look for the skills of
// a user. Claude Code has a place of its own.
func skillDirs(userHome string) []string {
	out := []string{filepath.Join(userHome, ".agents", "skills")}
	if _, err := os.Stat(filepath.Join(userHome, ".claude")); err == nil {
		out = append(out, filepath.Join(userHome, ".claude", "skills"))
	}
	return out
}

// PutSkills writes the skills of this version. first also chooses the places;
// without it, only the places of an earlier installation are used. A file that
// somebody else wrote or changed stays.
func PutSkills(paths home.Paths, version string, first bool) (Skills, error) {
	state, err := LoadSkills(paths)
	if err != nil {
		return state, err
	}
	if first {
		state.Dirs = skillDirs(filepath.Dir(paths.Root))
	}
	if len(state.Dirs) == 0 {
		return state, nil
	}
	next := Skills{Dirs: state.Dirs, Files: map[string]string{}}
	names, _ := fs.Glob(skills.Files, "*/SKILL.md")
	var failed []error
	for _, dir := range state.Dirs {
		for _, name := range names {
			data, _ := skills.Files.ReadFile(name)
			target := filepath.Join(dir, filepath.FromSlash(name))
			failed = append(failed, next.put(state, target, absolute(string(data), version)))
		}
	}
	for target, hash := range state.Files {
		if _, stays := next.Files[target]; !stays && hashFile(target) == hash {
			failed = append(failed, os.Remove(target))
			_ = os.Remove(filepath.Dir(target))
		}
	}
	return next, errors.Join(append(failed, durable.WriteJSON(skillsPath(paths), next))...)
}

func (s *Skills) put(before Skills, target, text string) error {
	hash := hashOf([]byte(text))
	found := hashFile(target)
	if found != "" && found != hash && found != before.Files[target] {
		s.Kept = append(s.Kept, target)
		if known, ok := before.Files[target]; ok {
			s.Files[target] = known
		}
		return nil
	}
	s.Files[target] = hash
	return durable.WriteAtomic(target, []byte(text))
}

func hashFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return hashOf(data)
}

// absolute lets the links of a skill work outside a checkout.
func absolute(text, version string) string {
	ref := "main"
	if IsRelease(version) {
		ref = "v" + version
	}
	root := "https://github.com/" + machine.Source + "/blob/" + ref + "/"
	return strings.ReplaceAll(strings.ReplaceAll(text, "](../../", "]("+root), "](../", "]("+root+"skills/")
}
