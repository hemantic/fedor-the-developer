//go:build e2e

// Command fakegh is the stand-in for gh that end-to-end tests put on the PATH.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hemantic/fedor-the-developer/e2e/testdata/ghstate"
)

func main() {
	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	out, code := ghstate.Serve(filepath.Dir(self), os.Args[1:])
	if code != 0 {
		fmt.Fprintln(os.Stderr, out)
		os.Exit(code)
	}
	fmt.Print(out)
}
