package cli

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/home"
	"github.com/hemantic/fedor-the-developer/internal/machine"
)

const root = "../.."

// documents are the texts that operators and agents read, by their path in the
// repository. Plans and decisions tell a history and are read for links only.
func documents(t *testing.T, history bool) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(file string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, file)
		if entry.IsDir() {
			if name != "." && strings.HasPrefix(name, ".") || slices.Contains([]string{"dist", "_apalache-out", "node_modules"}, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		old := strings.HasPrefix(name, "docs/plans/") || strings.HasPrefix(name, "docs/decisions/") || name == "docs/gaps.md" || name == "PRODUCT.md"
		if filepath.Ext(name) != ".md" || old && !history {
			return nil
		}
		data, err := os.ReadFile(file)
		out[name] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var (
	fence      = regexp.MustCompile("(?ms)^[ ]*```.*?^[ ]*```")
	span       = regexp.MustCompile("`([^`\n]+)`")
	invocation = regexp.MustCompile(`^(?:\$HOME/\.fedor/bin/|~/\.fedor/bin/)?fedor (.*)$`)
	quoted     = regexp.MustCompile(`"[^"]*"|'[^']*'`)
)

// invocations are the calls of fedor in the examples and the text.
func invocations(text string) []string {
	var lines []string
	for _, block := range fence.FindAllString(text, -1) {
		lines = append(lines, strings.Split(block, "\n")...)
	}
	for _, found := range span.FindAllStringSubmatch(fence.ReplaceAllString(text, ""), -1) {
		lines = append(lines, found[1])
	}
	var out []string
	for _, line := range lines {
		line, _, _ = strings.Cut(line, " #")
		if found := invocation.FindStringSubmatch(strings.TrimSpace(line)); found != nil {
			out = append(out, quoted.ReplaceAllString(found[1], "text"))
		}
	}
	return out
}

// wrongCall says what the released program would not accept.
func wrongCall(call string) string {
	args := strings.Fields(call)
	if strings.HasPrefix(args[0], "<") || args[0] == flagHelp {
		return ""
	}
	if _, own := internal(args[0]); own {
		return ""
	}
	cmd, rest, found := find(args)
	if !found {
		return "there is no such command"
	}
	for i, arg := range rest {
		if !strings.HasPrefix(arg, "--") {
			continue
		}
		name, _, _ := strings.Cut(arg, "=")
		at := slices.IndexFunc(cmd.Flags, func(item flagSpec) bool { return item.Name == name })
		if at < 0 {
			return cmd.Name + " has no flag " + name
		}
		spec := cmd.Flags[at]
		if len(spec.Allowed) == 0 || i+1 == len(rest) || strings.HasPrefix(rest[i+1], "<") {
			continue
		}
		if !slices.Contains(spec.Allowed, rest[i+1]) {
			return name + " does not take " + rest[i+1]
		}
	}
	return ""
}

func TestDocumentedCallsExist(t *testing.T) {
	t.Parallel()
	count := 0
	for name, text := range documents(t, false) {
		for _, call := range invocations(text) {
			count++
			if problem := wrongCall(call); problem != "" {
				t.Errorf("%s: fedor %s: %s", name, call, problem)
			}
		}
	}
	if count < 100 {
		t.Fatalf("only %d calls were found", count)
	}
	for _, call := range invocations("`fedor setup`\n```bash\nfedor tune --slots 3\n~/.fedor/bin/fedor init --config \"a b\"\n```") {
		if wrongCall(call) == "" {
			t.Errorf("fedor %s passes", call)
		}
	}
}

func TestUserPageNamesEveryCommandAndFlag(t *testing.T) {
	t.Parallel()
	text := documents(t, false)["docs/user/commands.md"]
	calls := invocations(text)
	for _, cmd := range commands() {
		if !slices.ContainsFunc(calls, func(call string) bool { named, _, _ := find(strings.Fields(call)); return named.Name == cmd.Name }) {
			t.Errorf("fedor %s is not on the page", cmd.Name)
		}
		for _, spec := range cmd.Flags {
			if !strings.Contains(text, spec.Name) {
				t.Errorf("%s of fedor %s is not on the page", spec.Name, cmd.Name)
			}
		}
	}
}

func TestDocumentedDefaults(t *testing.T) {
	t.Parallel()
	layers, err := config.Load(config.Source{})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := machine.LoadSettings(home.New(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	texts, retries := documents(t, false), layers.Service.Retries.Default
	for _, item := range []struct{ file, near, says string }{
		{"docs/user/commands.md", "--machine-sessions", fmt.Sprintf("По умолчанию %d", shared.MaxSessions)},
		{"docs/user/commands.md", "--github-reserve", fmt.Sprintf("По умолчанию %d", shared.GitHubReserve)},
		{"docs/user/commands.md", "--self-improvement", map[bool]string{false: "По умолчанию выключено", true: "По умолчанию включено"}[shared.SelfImprovement]},
		{"docs/user/commands.md", "--autoupdate", map[bool]string{true: "По умолчанию `on`", false: "По умолчанию `off`"}[shared.Update.Auto]},
		{"docs/user/configure.md", "`landing.method`", "`" + layers.Process.Landing.Method + "` — очередь диспетчера, это значение по умолчанию"},
		{"docs/user/configure.md", "`landing.mode`", "`" + layers.Process.Landing.Mode + "` — ждать человека, это значение по умолчанию"},
		{"docs/user/configure.md", "`reviewRounds`", map[int]string{3: "По умолчанию три"}[layers.Service.ReviewRounds]},
		{"docs/user/daily-work.md", "повторов", fmt.Sprintf("%d повторов", *retries.Count)},
		{"docs/user/daily-work.md", "лимит сессий агентов", fmt.Sprintf("по умолчанию %d", shared.MaxSessions)},
		{"docs/user/setup.md", "сколько сессий агентов", fmt.Sprintf("По умолчанию %d", shared.MaxSessions)},
		{"docs/configuration.md", "| `maxSessions`", fmt.Sprintf("| %d ", shared.MaxSessions)},
		{"docs/configuration.md", "| `githubReserve`", fmt.Sprintf("| %d ", shared.GitHubReserve)},
		{"docs/configuration.md", "| `update.delayHours`", fmt.Sprintf("| %d ", shared.Update.DelayHours)},
	} {
		if item.says == "" || !slices.ContainsFunc(strings.Split(texts[item.file], "\n"), func(line string) bool {
			return strings.Contains(line, item.near) && strings.Contains(line, item.says)
		}) {
			t.Errorf("%s does not say %q about %s", item.file, item.says, item.near)
		}
	}
}

var (
	link    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading = regexp.MustCompile(`(?m)^#+ +(.*)$`)
)

// anchors are the names that GitHub gives to the headings of a document.
func anchors(text string) []string {
	var out []string
	for _, found := range heading.FindAllStringSubmatch(fence.ReplaceAllString(text, ""), -1) {
		out = append(out, strings.Map(func(r rune) rune {
			switch {
			case r == ' ':
				return '-'
			case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
				return unicode.ToLower(r)
			}
			return -1
		}, found[1]))
	}
	return out
}

// brokenLinks are the links of a document that lead nowhere in the repository.
func brokenLinks(name, text string, all map[string]string) []string {
	var out []string
	for _, found := range link.FindAllStringSubmatch(span.ReplaceAllString(fence.ReplaceAllString(text, ""), ""), -1) {
		target, anchor, _ := strings.Cut(found[1], "#")
		if strings.Contains(target, ":") {
			continue
		}
		file := name
		if target != "" {
			file = path.Join(path.Dir(name), target)
		}
		if _, err := os.Stat(filepath.Join(root, file)); err != nil || anchor != "" && !slices.Contains(anchors(all[file]), anchor) {
			out = append(out, found[1])
		}
	}
	return out
}

func TestDocumentedLinksLeadSomewhere(t *testing.T) {
	t.Parallel()
	all := documents(t, true)
	for name, text := range all {
		if found := brokenLinks(name, text, all); len(found) > 0 {
			t.Errorf("%s: %v", name, found)
		}
	}
	if len(brokenLinks("README.md", "[a](docs/nowhere.md) [b](docs/architecture.md#nowhere) [c](#nowhere)", all)) != 3 {
		t.Fatal("a broken link passes")
	}
}

var (
	ownPath    = regexp.MustCompile(`^(?:~/\.fedor|<repo>/\.fedor|<worktree>/\.dispatch|\.fedor|\.dispatch|state|settings|history|logs|metrics)/[^ ]*$`)
	sourcePath = regexp.MustCompile(`^(?:cmd|internal|docs|defaults|templates|skills|spec|e2e|\.github)/[^ ]*$`)
	literal    = regexp.MustCompile(`"[^"\n]*"`)
)

// unknownPaths are the paths in a document that neither the program nor the
// repository has.
func unknownPaths(text string, program string) []string {
	var out []string
	for _, found := range span.FindAllStringSubmatch(fence.ReplaceAllString(text, ""), -1) {
		name := found[1]
		if sourcePath.MatchString(name) && !strings.ContainsAny(name, "<*") {
			if _, err := os.Stat(filepath.Join(root, name)); err != nil {
				out = append(out, name)
			}
		}
		if !ownPath.MatchString(name) {
			continue
		}
		for part := range strings.SplitSeq(strings.Trim(name, "~/"), "/") {
			if !strings.ContainsAny(part, "<…") && part != "..." && !strings.Contains(program, part) {
				out = append(out, name)
			}
		}
	}
	return out
}

func TestDocumentedPathsExist(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var program strings.Builder
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(file, "_test.go") {
			program.WriteString(strings.Join(literal.FindAllString(string(data), -1), "\n"))
		}
	}
	texts := documents(t, false)
	for _, name := range slices.Sorted(maps.Keys(texts)) {
		if found := unknownPaths(texts[name], program.String()); len(found) > 0 {
			t.Errorf("%s: %v", name, found)
		}
	}
	if len(unknownPaths("`state/nowhere.json` `internal/nowhere` `~/.fedor/nowhere/`", program.String())) != 3 {
		t.Fatal("a wrong path passes")
	}
}
