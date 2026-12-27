package durable

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

func TestWriteAtomicAndJSON(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "state", "queue.json")
	if err := WriteJSON(path, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), `"12"`) {
		t.Fatalf("load %s %v", data, err)
	}
	if err := WriteAtomic(filepath.Join(dir, "missing", "a"), []byte("x")); err != nil {
		t.Fatal(err)
	}
}

func TestWriteAtomicErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(filepath.Join(file, "child"), []byte("x")); err == nil {
		t.Fatal("mkdir")
	}
	if err := WriteJSON(filepath.Join(dir, "bad.json"), make(chan int)); err == nil {
		t.Fatal("encode")
	}
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(target, []byte("x")); err == nil {
		t.Fatal("rename onto directory")
	}
	tmpDir := filepath.Join(dir, "blocked.json.tmp")
	if err := os.Mkdir(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(filepath.Join(dir, "blocked.json"), []byte("x")); err == nil {
		t.Fatal("tmp is a directory")
	}
}

func TestHeld(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	lock := Lock{PID: 9, StartedAt: start}
	if !Held(lock, 9, start, true) {
		t.Fatal("held")
	}
	if Held(lock, 9, start.Add(time.Second), true) {
		t.Fatal("reused pid")
	}
	if Held(lock, 8, start, true) || Held(lock, 9, start, false) || Held(Lock{}, 9, start, true) {
		t.Fatal("not held")
	}
}

func TestReadLock(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	lock := Lock{PID: 9, StartedAt: start}
	dir := t.TempDir()
	path := filepath.Join(dir, "lock.json")
	got, err := ReadLock(path)
	if err != nil || got.PID != 0 {
		t.Fatalf("missing %#v %v", got, err)
	}
	if err := WriteJSON(path, lock); err != nil {
		t.Fatal(err)
	}
	got, err = ReadLock(path)
	if err != nil || got.PID != 9 {
		t.Fatalf("read %#v %v", got, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLock(path); !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("damaged %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLock(path); !ferr.IsKind(err, ferr.KindIO) {
		t.Fatalf("dir %v", err)
	}
}
