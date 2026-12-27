package proc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTable(t *testing.T) {
	if want := fmt.Sprint(os.Getpid(), os.Getppid()); !hasLine(Table(), want) {
		t.Fatal("this process is missing")
	}
	old := procRoot
	t.Cleanup(func() { procRoot = old })
	procRoot = t.TempDir()
	for name, stat := range map[string]string{"12": "12 (a) b) S 7 12 12 0", "13": "", "self": "1 (x) S 1"} {
		if err := os.MkdirAll(filepath.Join(procRoot, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(procRoot, name, "stat"), []byte(stat), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := Table(); got != "12 7\n" {
		t.Fatalf("%q", got)
	}
	procRoot = filepath.Join(procRoot, "missing")
	oldList := listProcesses
	t.Cleanup(func() { listProcesses = oldList })
	listProcesses = func() ([]byte, error) { return []byte(" 3 2\n"), nil }
	if got := Table(); got != " 3 2\n" {
		t.Fatalf("%q", got)
	}
}

func hasLine(table, want string) bool {
	for line := range strings.Lines(table) {
		if strings.Join(strings.Fields(line), " ") == want {
			return true
		}
	}
	return false
}
