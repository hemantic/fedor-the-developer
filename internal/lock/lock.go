package lock

import (
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hemantic/fedor-the-developer/internal/durable"
	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// StartOf returns when a live process started. It fails when there is none.
func StartOf(pid int) (time.Time, error) {
	if !aliveFn(pid) {
		return time.Time{}, ferr.New(ferr.KindNotFound, "no such process")
	}
	return startFn(pid)
}

// Age is how long a live process has run. StartOf only tells processes apart:
// on some systems it counts from the start of the machine.
func Age(pid int) (time.Duration, error) {
	started, err := StartOf(pid)
	if err != nil {
		return 0, err
	}
	if !lookProc(pid) {
		return nowFn().Sub(started), nil
	}
	data, err := readProc("/proc/uptime")
	if err != nil {
		return 0, err
	}
	var up float64
	if _, err := fmt.Sscan(string(data), &up); err != nil {
		return 0, ferr.Wrap(ferr.KindIO, "uptime", err)
	}
	// The two clocks differ by some milliseconds, so a new process may seem to start later.
	return max(0, time.Duration(up*float64(time.Second))-started.Sub(time.Unix(0, 0))), nil
}

// Shared takes path for a short change of the instance state and waits while
// another command or a tick holds it. The caller closes the result.
func Shared(path string) (*Hold, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, ferr.Wrap(ferr.KindIO, "state directory", err)
	}
	file, err := openFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, ferr.Wrap(ferr.KindIO, "open state lock", err)
	}
	for deadline := nowFn().Add(sharedWait); ; time.Sleep(sharedPoll) {
		if flockFn(file) == nil {
			return &Hold{file: file}, nil
		}
		if nowFn().After(deadline) {
			_ = file.Close()
			return nil, ferr.New(ferr.KindConflict, "the dispatcher is busy; try again")
		}
	}
}

// Hold is an acquired process lock. Close releases the flock.
type Hold struct {
	file *os.File
	Lock durable.Lock
}

var (
	nowFn       = time.Now
	pidFn       = os.Getpid
	startFn     = processStart
	aliveFn     = processAlive
	openFile    = os.OpenFile
	flockFn     = flock
	writeJSON   = durable.WriteJSON
	readLock    = durable.ReadLock
	psCommand   = psStart
	statProc    = linuxStart
	lookProc    = procStatExists
	findProcess = os.FindProcess
	readProc    = os.ReadFile
	sharedWait  = 2 * time.Minute
	sharedPoll  = 50 * time.Millisecond
)

// Acquire takes the instance lock. A reused pid is not a lock.
func Acquire(holdPath, lockPath string) (*Hold, error) {
	file, err := openFile(holdPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, ferr.Wrap(ferr.KindIO, "open lock", err)
	}
	if err := flockFn(file); err != nil {
		_ = file.Close()
		return nil, ferr.Wrap(ferr.KindConflict, "lock held", err)
	}
	existing, err := readLock(lockPath)
	if err != nil {
		_ = release(file)
		return nil, err
	}
	if heldByOther(existing) {
		_ = release(file)
		return nil, ferr.New(ferr.KindConflict, "service already running")
	}
	started, err := startFn(pidFn())
	if err != nil {
		started = nowFn()
	}
	lock := durable.Lock{PID: pidFn(), StartedAt: started}
	if err := writeJSON(lockPath, lock); err != nil {
		_ = release(file)
		return nil, err
	}
	return &Hold{file: file, Lock: lock}, nil
}

func heldByOther(existing durable.Lock) bool {
	if existing.PID == 0 || existing.PID == pidFn() {
		return false
	}
	started, err := startFn(existing.PID)
	if err != nil {
		return false
	}
	return durable.Held(existing, existing.PID, started, aliveFn(existing.PID))
}

func flock(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

func release(file *os.File) error {
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return file.Close()
}

// Live reports whether lockPath still names a live process with the same
// start time. A reused pid is not a live lock.
func Live(lockPath string) bool {
	existing, err := readLock(lockPath)
	if err != nil || existing.PID == 0 {
		return false
	}
	started, err := startFn(existing.PID)
	if err != nil {
		return false
	}
	return durable.Held(existing, existing.PID, started, aliveFn(existing.PID))
}

// Close releases the flock. The lock file stays for the next start.
func (h *Hold) Close() error {
	if h == nil || h.file == nil {
		return nil
	}
	err := release(h.file)
	h.file = nil
	return err
}

func processAlive(pid int) bool {
	proc, err := findProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

func processStart(pid int) (time.Time, error) {
	if lookProc(pid) {
		return statProc(pid)
	}
	return psCommand(pid)
}

func procStatExists(pid int) bool {
	_, err := os.Stat("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil
}

func linuxStart(pid int) (time.Time, error) {
	data, err := readProc("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return time.Time{}, err
	}
	started, err := parseLinuxStart(string(data))
	return started.Add(bootMark()), err
}

// bootMark is a part of a second that differs from one start of the machine to
// the next. Linux counts the start of a process from the start of the machine,
// so after a restart another process may have the same number and the same time.
func bootMark() time.Duration {
	id, _ := readProc("/proc/sys/kernel/random/boot_id")
	mark := fnv.New32a()
	_, _ = mark.Write(id)
	return time.Duration(mark.Sum32()) % time.Second
}

func parseLinuxStart(stat string) (time.Time, error) {
	end := strings.LastIndex(stat, ")")
	if end < 0 || end+2 >= len(stat) {
		return time.Time{}, ferr.New(ferr.KindIO, "process stat")
	}
	fields := strings.Fields(stat[end+2:])
	if len(fields) < 20 {
		return time.Time{}, ferr.New(ferr.KindIO, "process stat fields")
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return time.Time{}, ferr.Wrap(ferr.KindIO, "process start ticks", err)
	}
	return time.Unix(ticks/100, 0).UTC(), nil
}

// psStart asks for the time in one zone and one language. A process must not
// look like another one after the clock of the machine moved to a new zone.
func psStart(pid int) (time.Time, error) {
	cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, err
	}
	return parsePS(strings.TrimSpace(string(out)))
}

func parsePS(text string) (time.Time, error) {
	started, err := time.Parse("Mon Jan _2 15:04:05 2006", text)
	if err != nil {
		started, err = time.Parse("Mon Jan 2 15:04:05 2006", text)
	}
	return started, err
}

// Try takes path when nobody holds it. It does not wait.
func Try(path string) (*Hold, bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, false, ferr.Wrap(ferr.KindIO, "lock directory", err)
	}
	file, err := openFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, ferr.Wrap(ferr.KindIO, "open lock", err)
	}
	if flockFn(file) != nil {
		_ = file.Close()
		return nil, false, nil
	}
	return &Hold{file: file}, true, nil
}
