package update

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
	"github.com/hemantic/fedor-the-developer/internal/home"
)

// Shell is what the installer knows about the shell of the person.
type Shell struct {
	// Program is $SHELL. It may be empty, for example in a container.
	Program string
	// Path is the PATH of the terminal that runs the installer.
	Path string
	OS   string
}

// Command says how a shell finds fedor by its name.
type Command struct {
	// Ready reports that this terminal finds it already.
	Ready bool `json:"ready"`
	// Link is the link to the starter in a directory that was on the PATH.
	Link string `json:"link,omitempty"`
	// Profiles are the files that put the starter on the PATH of new terminals.
	Profiles []string `json:"profiles"`
	// Changed are the files that this run wrote.
	Changed []string `json:"-"`
}

const profileNote = "# Added by the installer of Fedor, so that the command fedor is found."

// PutCommand lets a shell find the starter by its name. The PATH of a terminal
// that is open cannot be changed from here, so a link in a directory that is
// on it serves that terminal, and the profile serves every new one.
func PutCommand(paths home.Paths, shell Shell) (Command, error) {
	out := Command{Profiles: []string{}}
	bin, userHome := filepath.Dir(Starter(paths)), filepath.Dir(paths.Root)
	dirs := filepath.SplitList(shell.Path)
	if slices.Contains(dirs, bin) {
		out.Ready = true
		return out, nil
	}
	failed := []error{out.link(Starter(paths), userHome, dirs)}
	short := "$HOME/" + filepath.Base(paths.Root) + "/bin"
	line := `case ":$PATH:" in *":` + short + `:"*) ;; *) export PATH="` + short + `:$PATH" ;; esac`
	if shell.name() == "fish" {
		line = `contains -- "` + short + `" $PATH; or set -gx PATH "` + short + `" $PATH`
	}
	for _, file := range shell.profiles(userHome) {
		added, err := addLine(file, line, short, bin)
		if err != nil {
			failed = append(failed, ferr.Wrap(ferr.KindIO, "write "+file, err))
			continue
		}
		out.Profiles = append(out.Profiles, file)
		if added {
			out.Changed = append(out.Changed, file)
		}
	}
	return out, errors.Join(failed...)
}

// link uses only directories of the person. A program that has the name already
// stays.
func (c *Command) link(starter, userHome string, dirs []string) error {
	for _, dir := range []string{filepath.Join(userHome, ".local", "bin"), filepath.Join(userHome, "bin")} {
		if !slices.Contains(dirs, dir) {
			continue
		}
		link := filepath.Join(dir, program)
		if target, _ := os.Readlink(link); target != starter {
			if _, err := os.Lstat(link); err == nil {
				return ferr.New(ferr.KindConflict, link+" is another program with this name, and it was left alone")
			}
			if err := errors.Join(os.MkdirAll(dir, 0o755), os.Symlink(starter, link)); err != nil {
				return ferr.Wrap(ferr.KindIO, "link "+link, err)
			}
			c.Changed = append(c.Changed, link)
		}
		c.Link, c.Ready = link, true
		return nil
	}
	return nil
}

func (s Shell) name() string {
	if s.Program == "" && s.OS == "darwin" {
		return "zsh"
	}
	return filepath.Base(s.Program)
}

// profiles are the files that this shell reads in every new terminal.
func (s Shell) profiles(userHome string) []string {
	in := func(names ...string) string { return filepath.Join(append([]string{userHome}, names...)...) }
	switch s.name() {
	case "zsh":
		// The only file that zsh also reads for a single command over SSH.
		return []string{in(".zshenv")}
	case "bash":
		// A login shell reads only the first of its files that exists.
		for _, name := range []string{".bash_profile", ".bash_login"} {
			if _, err := os.Stat(in(name)); err == nil {
				return []string{in(".bashrc"), in(name)}
			}
		}
		return []string{in(".bashrc"), in(".profile")}
	case "fish":
		return []string{in(".config", "fish", "conf.d", "fedor.fish")}
	default:
		return []string{in(".profile")}
	}
}

// addLine appends line to file, unless a line there names the directory
// already. It appends in place, because a profile is often a link.
func addLine(file, line string, names ...string) (bool, error) {
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	for _, have := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(have), "#") {
			continue
		}
		for _, name := range names {
			if strings.Contains(have, name) {
				return false, nil
			}
		}
	}
	text := profileNote + "\n" + line + "\n"
	if len(data) > 0 {
		text = "\n" + text
		if data[len(data)-1] != '\n' {
			text = "\n" + text
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return false, err
	}
	to, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return false, err
	}
	_, err = to.WriteString(text)
	return true, errors.Join(err, to.Close())
}
