package harness

import (
	"context"
	"os"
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
		"cursor-cli":  "--trust --sandbox enabled",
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

func TestLoginByFolder(t *testing.T) {
	t.Parallel()
	if got := LoginByFolder(config.Harness{Kind: "cursor-cli"}, "sentry"); got != "agent mcp login sentry" {
		t.Fatal(got)
	}
	if got := LoginByFolder(config.Harness{Kind: "claude-code"}, "sentry"); got != "" {
		t.Fatal(got)
	}
}

func TestReadingSessionHasItsLimits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	request := Request{Worktree: dir, Servers: []string{"sentry"}}
	if err := writeReaderFile(cursor{}, request); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".cursor", "cli.json")
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a session that works has no such limits")
	}
	request.ReadOnly = true
	if err := writeReaderFile(cursor{}, request); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Mcp(sentry:search_*)"`, `"deny":["Shell(*)","Write(**)","WebFetch(*)"]`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("no %s in %s", want, data)
		}
	}
	if strings.Contains(string(data), "sentry:*") {
		t.Fatal("tools that write are allowed")
	}
	if writeReaderFile(claude{}, request) != nil {
		t.Fatal("this harness takes its limits as arguments")
	}
	taken := t.TempDir()
	request.Worktree = taken
	if err := os.WriteFile(filepath.Join(taken, ".cursor"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if writeReaderFile(cursor{}, request) == nil {
		t.Fatal("the directory cannot be made")
	}
	request.Worktree = t.TempDir()
	if err := os.MkdirAll(filepath.Join(request.Worktree, ".cursor", "cli.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if writeReaderFile(cursor{}, request) == nil {
		t.Fatal("the file cannot be written")
	}
	request.Settings = config.Harness{Kind: "cursor-cli", Command: "/bin/echo"}
	request.Runner = proc.OS{}
	if _, err := Start(request); err == nil {
		t.Fatal("a session without its limits started")
	}
}
