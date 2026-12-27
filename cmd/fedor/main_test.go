package main

import (
	"os"
	"testing"
)

func TestMainHelp(t *testing.T) {
	code := runMain(t, []string{"fedor", "--help"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestMainUnknownCommand(t *testing.T) {
	code := runMain(t, []string{"fedor", "unknown"})
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func runMain(t *testing.T, args []string) int {
	t.Helper()
	oldArgs := os.Args
	oldExit := osExit
	t.Cleanup(func() {
		os.Args = oldArgs
		osExit = oldExit
	})

	os.Args = args
	code := -1
	osExit = func(c int) { code = c }
	main()
	if code < 0 {
		t.Fatal("main did not exit")
	}
	return code
}
