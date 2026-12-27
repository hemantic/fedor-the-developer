package main

import (
	"os"
	"testing"
)

func TestMainRefusesUnknownArguments(t *testing.T) {
	oldArgs, oldExit := os.Args, osExit
	t.Cleanup(func() { os.Args, osExit = oldArgs, oldExit })
	os.Args = []string{"release", "--unknown"}
	code := -1
	osExit = func(c int) { code = c }
	main()
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
}
