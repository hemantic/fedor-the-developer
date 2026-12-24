package main

import (
	"os"

	"github.com/hemantic/fedor-the-developer/internal/cli"
)

var osExit = os.Exit

func main() {
	osExit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
