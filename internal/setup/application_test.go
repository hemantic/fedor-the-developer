package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hemantic/fedor-the-developer/internal/proc"
)

// Real git tells which checkout a directory belongs to.
func TestApplication(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	app := filepath.Join(root, "example-app")
	inner := filepath.Join(app, "docs")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	expect := func(cwd, want, why string) {
		t.Helper()
		if got, reason := Application(bg, proc.OS{}, cwd); got != want || !strings.Contains(reason, why) {
			t.Fatalf("%s: %q %q", cwd, got, reason)
		}
	}
	expect(root, "", "not in a git checkout")
	git(app, "init", "-q")
	git(app, "commit", "-q", "--allow-empty", "-m", "init")
	expect(app, "", "no GitHub remote named origin")
	git(app, "remote", "add", "origin", "https://github.com/owner/example-app.git")
	expect(app, app, "")
	expect(inner, app, "")
	// The worktree of a task leads to the checkout of the operator.
	slot := filepath.Join(root, "slot")
	git(app, "worktree", "add", "-q", slot)
	expect(slot, app, "")
	// A worktree of a repository without a checkout leads nowhere.
	bare, tree := filepath.Join(root, "bare.git"), filepath.Join(root, "tree")
	git(root, "clone", "-q", "--bare", app, bare)
	git(bare, "worktree", "add", "-q", tree)
	expect(tree, "", "main checkout of this worktree was not found")
}
