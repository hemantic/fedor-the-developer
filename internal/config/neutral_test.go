package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A repository names its own tools. The dispatcher, its prompts, its skills,
// and its defaults name none, so it works with any stack.
func TestNoToolOfAStackIsNamed(t *testing.T) {
	t.Parallel()
	tools := regexp.MustCompile(`(?i)\b(npm|npx|pnpm|yarn|node_modules|package(-lock)?\.json|eslint|prettier|biome|jest|vitest|playwright|webpack|vite|pip|poetry|pytest|ruff|cargo|gradlew?|maven|bundler|rubocop|composer|gofmt|gofumpt|golangci|go\.sum|dprint|APP_URL)\b`)
	root := filepath.Join("..", "..")
	seen := 0
	for _, place := range []string{"cmd", "internal", "defaults", "templates", "skills", "SKILL.md"} {
		err := filepath.WalkDir(filepath.Join(root, place), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			data, err := os.ReadFile(path)
			seen++
			for i, line := range strings.Split(string(data), "\n") {
				if found := tools.FindString(line); found != "" {
					t.Errorf("%s:%d names %s", path, i+1, found)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen < 50 {
		t.Fatal("too few files were read")
	}
}
