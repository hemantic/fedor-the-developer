package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var (
	// procRoot is where Linux describes the processes.
	procRoot = "/proc"
	// listProcesses is for a system without that directory.
	listProcesses = func() ([]byte, error) {
		return exec.Command("ps", "-axo", "pid=,ppid=").Output()
	}
)

// Table lists each process and its parent on a line of its own. A small Linux
// has a ps that cannot do that, so there the files of the system are read.
func Table() string {
	stats, _ := filepath.Glob(filepath.Join(procRoot, "[0-9]*", "stat"))
	if len(stats) == 0 {
		out, _ := listProcesses()
		return string(out)
	}
	var table strings.Builder
	for _, path := range stats {
		// The process may end while the list is read.
		data, _ := os.ReadFile(path)
		// The name stands in brackets and may contain anything.
		text := string(data)
		if words := strings.Fields(text[strings.LastIndex(text, ")")+1:]); len(words) > 1 {
			table.WriteString(filepath.Base(filepath.Dir(path)) + " " + words[1] + "\n")
		}
	}
	return table.String()
}
