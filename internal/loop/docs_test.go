package loop

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/config"
)

// rowNames are the names in the first column of the table under a heading.
func rowNames(t *testing.T, file, heading string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "\n"+heading+"\n")
	if !found {
		t.Fatalf("%s has no %q", file, heading)
	}
	section, _, _ = strings.Cut(section, "\n#")
	var out []string
	for _, row := range regexp.MustCompile("(?m)^\\| `([^` ]+)").FindAllStringSubmatch(section, -1) {
		out = append(out, row[1])
	}
	slices.Sort(out)
	return out
}

func matches(t *testing.T, pattern string) []string {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range regexp.MustCompile(pattern).FindAllStringSubmatch(string(data), -1) {
			out = append(out, found[1])
		}
	}
	return out
}

func TestArchitectureNamesThePhases(t *testing.T) {
	t.Parallel()
	phases := matches(t, `\bphase[A-Z]\w* += "(\w+)"`)
	slices.Sort(phases)
	if shown := rowNames(t, "../../docs/architecture.md", "### Phases"); len(phases) == 0 || !slices.Equal(shown, phases) {
		t.Fatalf("the document has %v, the code %v", shown, phases)
	}
}

func TestUserPageNamesTheCommentCommands(t *testing.T) {
	t.Parallel()
	layers, err := config.Load(config.Source{})
	if err != nil {
		t.Fatal(err)
	}
	known := append(matches(t, `"(/[a-z]+)"`), layers.Process.StartCommand)
	slices.Sort(known)
	known = slices.Compact(known)
	if shown := rowNames(t, "../../docs/user/commands.md", "## Команды в комментариях GitHub"); !slices.Equal(shown, known) {
		t.Fatalf("the document has %v, the code %v", shown, known)
	}
}
