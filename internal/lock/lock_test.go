package lock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

func TestAcquireAndRelease(t *testing.T) {
	dir := t.TempDir()
	holdPath := filepath.Join(dir, "lock.hold")
	lockPath := filepath.Join(dir, "lock.json")
	hold, err := Acquire(holdPath, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if hold.Lock.PID == 0 || hold.Lock.StartedAt.IsZero() {
		t.Fatalf("lock %#v", hold.Lock)
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	if err := (*Hold)(nil).Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireRejectsLiveHolder(t *testing.T) {
	dir := t.TempDir()
	holdPath := filepath.Join(dir, "lock.hold")
	lockPath := filepath.Join(dir, "lock.json")
	started := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	if err := durable.WriteJSON(lockPath, durable.Lock{PID: 4242, StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	oldStart, oldAlive, oldPID := startFn, aliveFn, pidFn
	t.Cleanup(func() {
		startFn, aliveFn, pidFn = oldStart, oldAlive, oldPID
	})
	pidFn = func() int { return 7 }
	startFn = func(pid int) (time.Time, error) {
		if pid == 4242 {
			return started, nil
		}
		return started.Add(time.Minute), nil
	}
	aliveFn = func(pid int) bool { return pid == 4242 }
	if _, err := Acquire(holdPath, lockPath); !ferr.IsKind(err, ferr.KindConflict) {
		t.Fatalf("held: %v", err)
	}
}

func TestReusedPIDIsNotALock(t *testing.T) {
	dir := t.TempDir()
	holdPath := filepath.Join(dir, "lock.hold")
	lockPath := filepath.Join(dir, "lock.json")
	oldStart := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	if err := durable.WriteJSON(lockPath, durable.Lock{PID: 4242, StartedAt: oldStart}); err != nil {
		t.Fatal(err)
	}
	oldStartFn, oldAlive, oldPID := startFn, aliveFn, pidFn
	t.Cleanup(func() {
		startFn, aliveFn, pidFn = oldStartFn, oldAlive, oldPID
	})
	pidFn = func() int { return 7 }
	startFn = func(int) (time.Time, error) { return oldStart.Add(time.Hour), nil }
	aliveFn = func(int) bool { return true }
	hold, err := Acquire(holdPath, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = hold.Close()
}

func TestAcquireErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := Acquire(filepath.Join(dir, "missing", "lock.hold"), filepath.Join(dir, "lock.json")); err == nil {
		t.Fatal("open")
	}
	holdPath := filepath.Join(dir, "lock.hold")
	lockPath := filepath.Join(dir, "lock.json")
	if err := os.WriteFile(lockPath, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(holdPath, lockPath); err == nil {
		t.Fatal("damaged lock")
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	oldWrite := writeJSON
	t.Cleanup(func() { writeJSON = oldWrite })
	writeJSON = func(string, any) error { return ferr.New(ferr.KindIO, "write") }
	if _, err := Acquire(holdPath, lockPath); err == nil {
		t.Fatal("write")
	}
	writeJSON = oldWrite
	oldFlock := flockFn
	t.Cleanup(func() { flockFn = oldFlock })
	flockFn = func(*os.File) error { return ferr.New(ferr.KindConflict, "busy") }
	if _, err := Acquire(holdPath, lockPath); err == nil {
		t.Fatal("flock")
	}
}

func TestParseStartTimes(t *testing.T) {
	if _, err := parseLinuxStart("bad"); err == nil {
		t.Fatal("bad stat")
	}
	if _, err := parseLinuxStart("1 (x) S 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0"); err == nil {
		t.Fatal("short")
	}
	got, err := parseLinuxStart("1 (cmd) S 0 0 0 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 12345 0")
	if err != nil || got.Unix() != 123 {
		t.Fatalf("ticks %v %v", got, err)
	}
	if _, err := parseLinuxStart("1 (cmd) S 0 0 0 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 xx 0"); err == nil {
		t.Fatal("bad ticks")
	}
	if _, err := parsePS("Fri Dec 25 01:02:03 2026"); err != nil {
		t.Fatal(err)
	}
	if _, err := parsePS("Fri Dec 5 01:02:03 2026"); err != nil {
		t.Fatal(err)
	}
	if _, err := parsePS("not a date"); err == nil {
		t.Fatal("bad ps")
	}
}

func TestStartTimeHelpers(t *testing.T) {
	_, _ = processStart(os.Getpid())
	if lookProc(os.Getpid()) {
		started, err := linuxStart(os.Getpid())
		if err != nil || started.IsZero() {
			t.Fatalf("linux start %v %v", started, err)
		}
	}
	if !processAlive(os.Getpid()) {
		t.Fatal("self alive")
	}
	if processAlive(1 << 30) {
		t.Fatal("missing pid")
	}
}

func TestStartTimeStubs(t *testing.T) {
	oldFind := findProcess
	t.Cleanup(func() { findProcess = oldFind })
	findProcess = func(int) (*os.Process, error) { return nil, os.ErrInvalid }
	if processAlive(1) {
		t.Fatal("find error")
	}
	oldStat := statProc
	t.Cleanup(func() { statProc = oldStat })
	statProc = func(int) (time.Time, error) { return time.Unix(5, 0), nil }
	origLook := lookProc
	t.Cleanup(func() { lookProc = origLook })
	lookProc = func(int) bool { return true }
	if _, err := processStart(1); err != nil {
		t.Fatal(err)
	}
	oldRead := readProc
	t.Cleanup(func() { readProc = oldRead })
	readProc = func(string) ([]byte, error) {
		return []byte("1 (cmd) S 0 0 0 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 12345 0"), nil
	}
	if started, err := linuxStart(1); err != nil || started.Unix() != 123 {
		t.Fatalf("linux start %v %v", started, err)
	}
	readProc = os.ReadFile
	if _, err := linuxStart(1 << 30); err == nil {
		t.Fatal("missing proc")
	}
	if _, err := psStart(1 << 30); err == nil {
		t.Fatal("missing ps")
	}
	oldLook := lookProc
	t.Cleanup(func() { lookProc = oldLook })
	statProc = linuxStart
	lookProc = func(int) bool { return true }
	if _, err := processStart(1 << 30); err == nil {
		t.Fatal("linux missing")
	}
	lookProc = func(int) bool { return false }
	oldPS := psCommand
	t.Cleanup(func() { psCommand = oldPS })
	psCommand = func(int) (time.Time, error) { return time.Unix(1, 0), nil }
	if _, err := processStart(os.Getpid()); err != nil {
		t.Fatal(err)
	}
}

func TestLive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock.json")
	if Live(path) {
		t.Fatal("missing")
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Live(path) {
		t.Fatal("damaged")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	hold, err := Acquire(filepath.Join(dir, "lock.hold"), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hold.Close() })
	if !Live(path) {
		t.Fatal("held")
	}
	_ = hold.Close()
	oldStart := startFn
	t.Cleanup(func() { startFn = oldStart })
	startFn = func(int) (time.Time, error) { return time.Time{}, ferr.New(ferr.KindIO, "gone") }
	if Live(path) {
		t.Fatal("unknown start")
	}
}

func TestHeldByOtherUnknownStart(t *testing.T) {
	oldStart, oldPID := startFn, pidFn
	t.Cleanup(func() {
		startFn, pidFn = oldStart, oldPID
	})
	pidFn = func() int { return 7 }
	startFn = func(int) (time.Time, error) { return time.Time{}, ferr.New(ferr.KindIO, "gone") }
	if heldByOther(durable.Lock{PID: 9, StartedAt: time.Now()}) {
		t.Fatal("unknown start")
	}
	if heldByOther(durable.Lock{}) || heldByOther(durable.Lock{PID: 7}) {
		t.Fatal("self")
	}
}

func TestAcquireStartFallback(t *testing.T) {
	dir := t.TempDir()
	oldStart := startFn
	t.Cleanup(func() { startFn = oldStart })
	startFn = func(int) (time.Time, error) { return time.Time{}, ferr.New(ferr.KindIO, "start") }
	hold, err := Acquire(filepath.Join(dir, "lock.hold"), filepath.Join(dir, "lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = hold.Close()
}

func TestReadLockErrorAfterFlock(t *testing.T) {
	dir := t.TempDir()
	oldRead := readLock
	t.Cleanup(func() { readLock = oldRead })
	readLock = func(string) (durable.Lock, error) { return durable.Lock{}, ferr.New(ferr.KindIO, "read") }
	if _, err := Acquire(filepath.Join(dir, "lock.hold"), filepath.Join(dir, "lock.json")); err == nil {
		t.Fatal("read")
	}
}

func TestStartOf(t *testing.T) {
	if started, err := StartOf(os.Getpid()); err != nil || started.IsZero() {
		t.Fatal(err)
	}
	if _, err := StartOf(1 << 30); err == nil {
		t.Fatal("no such process")
	}
}

func TestTry(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "machine", "update.lock")
	hold, ok, err := Try(path)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, ok, err := Try(path); err != nil || ok {
		t.Fatal("two holders", err)
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Try(filepath.Join(path, "under", "a-file")); err == nil {
		t.Fatal("no directory")
	}
	if _, _, err := Try(filepath.Dir(path)); err == nil {
		t.Fatal("a directory is no lock")
	}
}

func TestSharedWaitsForItsTurn(t *testing.T) {
	old := sharedWait
	t.Cleanup(func() { sharedWait = old })
	sharedWait = 10 * time.Millisecond
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "state.lock")
	hold, err := Shared(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Shared(path); !ferr.IsKind(err, ferr.KindConflict) {
		t.Fatalf("busy: %v", err)
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	if hold, err = Shared(path); err != nil {
		t.Fatal(err)
	}
	_ = hold.Close()
	if _, err := Shared(dir); err == nil {
		t.Fatal("a directory is not a lock file")
	}
	if _, err := Shared(filepath.Join(path, "x", "state.lock")); err == nil {
		t.Fatal("no directory")
	}
}

func TestAge(t *testing.T) {
	if age, err := Age(os.Getpid()); err != nil || age < 0 || age > time.Hour {
		t.Fatal(age, err)
	}
	if _, err := Age(1 << 30); err == nil {
		t.Fatal("no process")
	}
	oldLook, oldRead, oldStart := lookProc, readProc, startFn
	t.Cleanup(func() { lookProc, readProc, startFn = oldLook, oldRead, oldStart })
	lookProc = func(int) bool { return false }
	startFn = func(int) (time.Time, error) { return time.Now().Add(-time.Minute), nil }
	if age, err := Age(os.Getpid()); err != nil || age.Round(time.Second) != time.Minute {
		t.Fatal(age, err)
	}
	lookProc = func(int) bool { return true }
	startFn = func(int) (time.Time, error) { return time.Unix(100, 0), nil }
	readProc = func(string) ([]byte, error) { return []byte("130.50 99.0\n"), nil }
	if age, err := Age(os.Getpid()); err != nil || age != 30500*time.Millisecond {
		t.Fatal(age, err)
	}
	readProc = func(string) ([]byte, error) { return []byte("99.95 99.0\n"), nil }
	if age, err := Age(os.Getpid()); err != nil || age != 0 {
		t.Fatal(age, err)
	}
	readProc = func(string) ([]byte, error) { return []byte("noise"), nil }
	if _, err := Age(os.Getpid()); err == nil {
		t.Fatal("noise")
	}
	readProc = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if _, err := Age(os.Getpid()); err == nil {
		t.Fatal("no uptime")
	}
}

func TestStartDoesNotDependOnTheZone(t *testing.T) {
	want, err := StartOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TZ", "Asia/Tokyo")
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	if got, err := StartOf(os.Getpid()); err != nil || !got.Equal(want) {
		t.Fatal(got, want, err)
	}
}

func TestStartAfterARestartOfTheMachine(t *testing.T) {
	oldRead := readProc
	t.Cleanup(func() { readProc = oldRead })
	boot := "first"
	readProc = func(path string) ([]byte, error) {
		if strings.HasSuffix(path, "boot_id") {
			return []byte(boot), nil
		}
		return []byte("1 (cmd) S 0 0 0 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 12345 0"), nil
	}
	first, err := linuxStart(1)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := linuxStart(1); !again.Equal(first) {
		t.Fatal("one process has two starts")
	}
	boot = "second"
	if later, _ := linuxStart(1); later.Equal(first) {
		t.Fatal("another process looks like the first one")
	}
}
