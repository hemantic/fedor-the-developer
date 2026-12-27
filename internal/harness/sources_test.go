package harness

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/config"
	"github.com/hemantic/fedor-the-developer/internal/proc"
)

func TestReadOnlyCommands(t *testing.T) {
	t.Parallel()
	for kind, want := range map[string]string{
		"cursor-cli":  "--trust --mode ask --sandbox enabled",
		"claude-code": "--tools ToolSearch --permission-mode dontAsk --allowedTools mcp__my_co_-sentry,mcp__b",
		"codex":       "--sandbox read-only",
	} {
		_, args := For(config.Harness{Kind: kind}).Command(Launch{ReadOnly: true, Servers: []string{"my co_-sentry", "b"}, Settings: config.Harness{Kind: kind, Permissions: config.PermissionsFull}, Prompt: "read"})
		line := strings.Join(args, " ")
		if !strings.Contains(line, want) || strings.Contains(line, "--force") || strings.Contains(line, "dangerously") || strings.Contains(line, "Bash") || strings.Contains(line, "approve") {
			t.Fatalf("%s: %s", kind, line)
		}
	}
}

func TestServers(t *testing.T) {
	t.Parallel()
	runner := bbRunner{answers: map[string]string{"mcp list": "Checking health...\nexample Sentry: https://mcp.example.com - ok\ngrafana: ready\nsentry\n"}, log: &[]string{}}
	claude := config.Harness{Kind: "claude-code"}
	got, err := Servers(context.Background(), runner, claude, "sentry")
	if err != nil || !slices.Equal(got, []string{"example Sentry"}) {
		t.Fatal(got, err)
	}
	if _, err := Servers(context.Background(), runner, claude, "aikido"); err == nil || !strings.Contains(err.Error(), "no MCP server") {
		t.Fatal(err)
	}
	if got, err := Servers(context.Background(), runner, config.Harness{Kind: "codex"}, "aikido"); got != nil || err != nil {
		t.Fatal("codex has no list that can be read")
	}
	runner.fail = "mcp list"
	if _, err := Servers(context.Background(), runner, claude, "sentry"); err == nil {
		t.Fatal("the list failed")
	}
}

func TestAsk(t *testing.T) {
	t.Parallel()
	each(t, "ok", "", func(t *testing.T, f fake) {
		f.settings.Permissions = config.PermissionsFull
		if got, err := Ask(context.Background(), proc.OS{}, f.settings, filepath.Join(f.worktree, "new"), "read", nil); err != nil || got != "I did it" {
			t.Fatal(got, err)
		}
		if strings.Contains(f.calls(), "full") || strings.Contains(f.calls(), "dangerously") {
			t.Fatal(f.calls())
		}
	})
	f := newFake(t, "codex", "login", "")
	if _, err := Ask(context.Background(), proc.OS{}, f.settings, f.worktree, "read", nil); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
	f.put("mode", "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := Ask(ctx, proc.OS{}, f.settings, f.worktree, "read", nil); err == nil || !strings.Contains(err.Error(), "in time") {
		t.Fatal(err)
	}
	if _, err := Ask(ctx, stubRunner{}, f.settings, f.worktree, "read", nil); err == nil {
		t.Fatal("no program")
	}
	if _, err := Ask(ctx, proc.OS{}, f.settings, filepath.Join(f.dir, "mode", "x"), "read", nil); err == nil {
		t.Fatal("no directory")
	}
}
