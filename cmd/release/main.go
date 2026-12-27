// Command release chooses what the release workflow of this repository builds.
package main

import (
	"os"

	"github.com/hemantic/fedor-the-developer/internal/proc"
	"github.com/hemantic/fedor-the-developer/internal/release"
)

var osExit = os.Exit

func main() {
	osExit(release.Run(os.Args[1:], proc.OS{}, os.Stdout, os.Stderr))
}
