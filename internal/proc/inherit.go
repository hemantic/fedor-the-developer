package proc

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

// Inherit takes over the children that this process had before it became
// another version of itself. Without it, a session that ends would stay in the
// process list and look alive. Call it before starting anything.
func Inherit() {
	self := strconv.Itoa(os.Getpid())
	for _, line := range strings.Split(Table(), "\n") {
		words := strings.Fields(line)
		if len(words) != 2 || words[1] != self {
			continue
		}
		pid, _ := strconv.Atoi(words[0])
		go reap(pid)
	}
}

// reap waits for the end of one child. It returns at once when there is none.
func reap(pid int) {
	for {
		if _, err := syscall.Wait4(pid, nil, 0, nil); err != syscall.EINTR {
			return
		}
	}
}
