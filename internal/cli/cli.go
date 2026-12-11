// Package cli implements the cb command line: it picks the subcommand and reports usage.
package cli

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/version"
)

// Exit codes of the cb command.
const (
	ExitOK    = 0 // the command succeeded
	ExitError = 1 // the program did not compile or build
	ExitUsage = 2 // bad command line, or a command that is not implemented yet
)

// Result is what one run of cb produced: its exit code and the text for each stream.
type Result struct {
	Code   int
	Stdout string
	Stderr string
}

type command struct {
	name    string
	summary string
}

// commands lists every subcommand in the order the usage text shows them.
var commands = []command{
	{"build", "compile a program"},
	{"run", "compile and run a program"},
	{"test", "run package tests"},
	{"fmt", "format source files"},
	{"fix", "update code for a newer language version"},
	{"convert", "translate Go source to comeback"},
	{"get", "add or update a dependency"},
	{"mod", "maintain the module file"},
	{"explain", "explain a diagnostic code"},
	{"version", "print the cb version"},
}

// Run executes cb with the given arguments (the program name excluded).
func Run(args []string) Result {
	if len(args) == 0 {
		return Result{Code: ExitUsage, Stderr: Usage()}
	}
	name := args[0]
	switch name {
	case "help", "-h", "--help":
		return Result{Code: ExitOK, Stdout: Usage()}
	case "version":
		return runVersion(args)
	}
	if isCommand(name) {
		return Result{Code: ExitUsage, Stderr: "cb " + name + ": not implemented yet\n"}
	}
	return Result{
		Code:   ExitUsage,
		Stderr: "cb: unknown command " + strconv.Quote(name) + "\n\n" + Usage(),
	}
}

// Usage returns the help text of the cb command.
func Usage() string {
	var b strings.Builder
	b.WriteString("cb is the tool for the comeback language.\n\n")
	b.WriteString("Usage:\n\n    cb <command> [arguments]\n\n")
	b.WriteString("Commands:\n\n")
	for _, c := range commands {
		b.WriteString("    ")
		b.WriteString(c.name)
		b.WriteString(strings.Repeat(" ", 11-len(c.name)))
		b.WriteString(c.summary)
		b.WriteString("\n")
	}
	return b.String()
}

func isCommand(name string) bool {
	for _, c := range commands {
		if c.name == name {
			return true
		}
	}
	return false
}

func runVersion(args []string) Result {
	if len(args) > 1 {
		return Result{Code: ExitUsage, Stderr: "cb version: takes no arguments\n"}
	}
	text := "cb version " + version.Version + " " + host.OS() + "/" + host.Arch() + "\n"
	return Result{Code: ExitOK, Stdout: text}
}
