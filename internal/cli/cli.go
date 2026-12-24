package cli

import (
	"fmt"
	"io"
	"strings"
)

const (
	// ExitOK is a successful command.
	ExitOK = 0
	// ExitUsage is an unknown command, unknown flag, or missing argument.
	ExitUsage = 2
)

const (
	programName = "fedor"
	helpName    = "help"
)

// Run parses args and writes help or an error. Settings are never read from
// the environment.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || isHelpFlag(args[0]) && len(args) == 1 {
		writeProgramHelp(stdout)
		return ExitOK
	}
	if isHelpFlag(args[0]) {
		writef(stderr, "unknown flag %q for %q\n", args[1], programName)
		return ExitUsage
	}
	if strings.HasPrefix(args[0], "-") {
		return unknownFlag(programName, args[0], stderr)
	}
	if args[0] == helpName {
		return runHelp(args[1:], stdout, stderr)
	}
	writef(stderr, "unknown command %q for %q\n", args[0], programName)
	return ExitUsage
}

func runHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeProgramHelp(stdout)
		return ExitOK
	}
	if isHelpFlag(args[0]) && len(args) == 1 {
		writeHelpCommandHelp(stdout)
		return ExitOK
	}
	if isHelpFlag(args[0]) {
		writef(stderr, "unknown flag %q for %q\n", args[1], helpName)
		return ExitUsage
	}
	if strings.HasPrefix(args[0], "-") {
		return unknownFlag(helpName, args[0], stderr)
	}
	if len(args) > 1 {
		writef(stderr, "unexpected argument %q for %q\n", args[1], helpName)
		return ExitUsage
	}
	return writeCommandHelp(args[0], stdout, stderr)
}

func writeCommandHelp(name string, stdout, stderr io.Writer) int {
	switch name {
	case helpName:
		writeHelpCommandHelp(stdout)
		return ExitOK
	default:
		writef(stderr, "unknown command %q for %q\n", name, programName)
		return ExitUsage
	}
}

func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func unknownFlag(command, flag string, stderr io.Writer) int {
	writef(stderr, "unknown flag %q for %q; closest known flag is %q\n", flag, command, closestFlag(flag))
	return ExitUsage
}

func closestFlag(flag string) string {
	if strings.HasPrefix(flag, "--") {
		return "--help"
	}
	if strings.HasPrefix(flag, "-h") || strings.Contains(flag, "help") {
		return "-h"
	}
	return "--help"
}

func writeProgramHelp(w io.Writer) {
	writef(w, `fedor - local dispatcher for agent-driven application work

Usage:
  fedor
  fedor help [command]
  fedor <command> [flags]

Commands:
  help    Show help for fedor or a command

Flags:
  -h, --help    Show help

Run 'fedor help <command>' for details.
`)
}

func writeHelpCommandHelp(w io.Writer) {
	writef(w, `help - show help for fedor or a command

Usage:
  fedor help [command]
  fedor help --help

Flags:
  -h, --help    Show help
`)
}

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}
