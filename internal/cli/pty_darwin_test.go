package cli

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// openTerminal is a terminal without a window: what a person sees is read from
// the first file, and the program gets the second one.
func openTerminal(t *testing.T) (person, program *os.File) {
	t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	must(t, err)
	fd := int(person.Fd())
	must(t, unix.IoctlSetInt(fd, unix.TIOCPTYGRANT, 0))
	must(t, unix.IoctlSetInt(fd, unix.TIOCPTYUNLK, 0))
	var stat unix.Stat_t
	must(t, unix.Fstat(fd, &stat))
	program, err = os.OpenFile(fmt.Sprintf("/dev/ttys%03d", unix.Minor(uint64(stat.Rdev))), os.O_RDWR|unix.O_NOCTTY, 0)
	must(t, err)
	return person, program
}
