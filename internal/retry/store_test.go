package retry

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

func TestLoadSaveAndResetIssue(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "retries.json")
	file, err := Load(path)
	if err != nil || file.Tasks == nil {
		t.Fatalf("missing %#v %v", file, err)
	}
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	policy := Policy{Count: 10, FirstPauseMin: 5, MaxPauseMin: 1440}
	file.Tasks["12"] = Fail(NewTask(), KindAgentRun, "timeout", now, policy)
	if err := Save(path, file); err != nil {
		t.Fatal(err)
	}
	task, err := ResetIssue(path, filepath.Join(dir, "history"), 12, "fixed timeout", now)
	if err != nil {
		t.Fatal(err)
	}
	if task.Wait != WaitRunning || task.Counts[KindAgentRun] != 0 || task.Reason != "fixed timeout" {
		t.Fatalf("%#v", task)
	}
	loaded, err := Load(path)
	if err != nil || loaded.Tasks["12"].Wait != WaitRunning {
		t.Fatalf("%#v %v", loaded, err)
	}
	history, err := os.ReadFile(filepath.Join(dir, "history", "retries.log"))
	if err != nil || len(history) == 0 {
		t.Fatalf("history %s %v", history, err)
	}
}

func TestLoadErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "retries.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("json %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("dir %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := Load(filepath.Join(dir, "ok.json"))
	if err != nil || file.Tasks == nil {
		t.Fatalf("empty %#v %v", file, err)
	}
	if err := Save(filepath.Join(dir, "nested", "retries.json"), File{}); err != nil {
		t.Fatal(err)
	}
}

func TestResetIssueHistoryError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "retries.json")
	history := filepath.Join(dir, "history")
	if err := os.WriteFile(history, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ResetIssue(path, history, 12, "reason", time.Now()); err == nil {
		t.Fatal("history file")
	}
}

func TestResetIssueLoadError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "retries.json")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResetIssue(path, dir, 1, "r", time.Now()); err == nil {
		t.Fatal("load")
	}
}

func TestAppendHistoryWriteError(t *testing.T) {
	dir := t.TempDir()
	history := filepath.Join(dir, "history")
	if err := os.Mkdir(history, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(history, "retries.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := appendHistory(history, 1, "r", time.Now()); err == nil {
		t.Fatal("log is a directory")
	}
}

func TestAppendHistoryUnwritable(t *testing.T) {
	dir := t.TempDir()
	history := filepath.Join(dir, "history")
	if err := os.Mkdir(history, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(history, "retries.log"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(history, "retries.log"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := appendHistory(history, 1, "r", time.Now()); err == nil {
		t.Fatal("unwritable history")
	}
}

func TestResetIssueSaveError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "retries.json")
	if err := os.WriteFile(path, []byte(`{"tasks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResetIssue(path, filepath.Join(dir, "history"), 12, "reason", time.Now()); err == nil {
		t.Fatal("save")
	}
}
