package proc

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// A child that nobody waits for looks alive until Inherit takes it over.
func TestInherit(t *testing.T) {
	child := exec.Command("true")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if syscall.Kill(child.Process.Pid, 0) != nil {
		t.Fatal("the child is gone already")
	}
	Inherit()
	for range 500 {
		if syscall.Kill(child.Process.Pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the child still looks alive")
}
