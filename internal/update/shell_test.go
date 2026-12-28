package update

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/home"
)

func TestProfilesOfShells(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		shell Shell
		have  string
		want  []string
	}{
		{Shell{Program: "/bin/zsh"}, "", []string{".zshenv"}},
		{Shell{OS: "darwin"}, "", []string{".zshenv"}},
		{Shell{OS: "linux"}, "", []string{".profile"}},
		{Shell{Program: "/bin/dash"}, "", []string{".profile"}},
		{Shell{Program: "/bin/bash"}, "", []string{".bashrc", ".profile"}},
		{Shell{Program: "/bin/bash"}, ".bash_login", []string{".bashrc", ".bash_login"}},
		{Shell{Program: "/usr/bin/fish"}, "", []string{".config/fish/conf.d/fedor.fish"}},
	} {
		user := t.TempDir()
		if tc.have != "" {
			write(t, filepath.Join(user, tc.have), "")
		}
		paths := home.New(filepath.Join(user, ".fedor"))
		for round := range 2 {
			got, err := PutCommand(paths, tc.shell)
			if err != nil || got.Ready || len(got.Profiles) != len(tc.want) || len(got.Changed) != len(tc.want)*(1-round) {
				t.Fatal(tc.shell, round, got, err)
			}
		}
		for _, name := range tc.want {
			if text := read(t, filepath.Join(user, name)); strings.Count(text, profileNote) != 1 || !strings.Contains(text, "$HOME/.fedor/bin") {
				t.Fatal(tc.shell, name, text)
			}
		}
	}
}

func TestProfileKeepsItsText(t *testing.T) {
	t.Parallel()
	user := t.TempDir()
	paths := home.New(filepath.Join(user, ".fedor"))
	file := filepath.Join(user, "dotfiles")
	before := "# export PATH=\"$HOME/.fedor/bin:$PATH\"\nalias a=b"
	write(t, file, before)
	if err := os.Symlink(file, filepath.Join(user, ".zshenv")); err != nil {
		t.Fatal(err)
	}
	if _, err := PutCommand(paths, Shell{Program: "zsh"}); err != nil {
		t.Fatal(err)
	}
	if text := read(t, file); !strings.HasPrefix(text, before+"\n\n"+profileNote+"\n") {
		t.Fatal(text)
	}
	// The line that a person added by hand is enough.
	write(t, file, "export PATH=\""+filepath.Join(user, ".fedor", "bin")+":$PATH\"\n")
	if got, err := PutCommand(paths, Shell{Program: "zsh"}); err != nil || len(got.Changed) != 0 || len(got.Profiles) != 1 {
		t.Fatal(got, err)
	}
}

func TestCommandInAnOpenTerminal(t *testing.T) {
	t.Parallel()
	user := t.TempDir()
	paths := home.New(filepath.Join(user, ".fedor"))
	if got, err := PutCommand(paths, Shell{Path: "/bin:" + filepath.Join(user, ".fedor", "bin")}); err != nil || !got.Ready || len(got.Profiles) != 0 {
		t.Fatal(got, err)
	}
	dir := filepath.Join(user, ".local", "bin")
	shell := Shell{Program: "zsh", Path: "/bin:" + dir}
	link := filepath.Join(dir, "fedor")
	for round := range 2 {
		got, err := PutCommand(paths, shell)
		if err != nil || !got.Ready || got.Link != link || slices.Contains(got.Changed, link) != (round == 0) {
			t.Fatal(round, got, err)
		}
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	write(t, link, "another program")
	if got, err := PutCommand(paths, shell); err == nil || got.Ready || read(t, link) != "another program" {
		t.Fatal(got, err)
	}
}

func TestCommandCannotBeWritten(t *testing.T) {
	t.Parallel()
	user := t.TempDir()
	paths := home.New(filepath.Join(user, ".fedor"))
	write(t, filepath.Join(user, "bin"), "a file")
	if err := os.Mkdir(filepath.Join(user, ".zshenv"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := PutCommand(paths, Shell{Program: "zsh", Path: filepath.Join(user, "bin")})
	if err == nil || got.Ready || len(got.Profiles) != 0 || !strings.Contains(err.Error(), "link ") || !strings.Contains(err.Error(), ".zshenv") {
		t.Fatal(got, err)
	}
	// A link to a file in a missing directory reads as missing and cannot be written.
	broken := filepath.Join(user, "broken")
	if err := os.Symlink(filepath.Join(user, "missing", "file"), broken); err != nil {
		t.Fatal(err)
	}
	if _, err := addLine(broken, "x", "y"); err == nil {
		t.Fatal("it was written")
	}
	closed := filepath.Join(user, "closed")
	if err := os.Mkdir(closed, 0o555); err != nil {
		t.Fatal(err)
	}
	if _, err := addLine(filepath.Join(closed, "conf.d", "x"), "x", "y"); err == nil {
		t.Fatal("the directory was made")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(text), 0o600))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return string(data)
}
