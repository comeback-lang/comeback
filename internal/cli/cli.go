// Package cli implements the cb command line: it picks the subcommand and reports usage.
package cli

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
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
	case "build":
		return runBuild(args)
	case "run":
		return runRun(args)
	case "explain":
		return runExplain(args)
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

const buildUsage = `usage: cb build [flags] file.cb

Compiles a program. The executable is written to the current directory under the name
of the source file, without the extension.

Flags:

    -o output             write the executable to this path instead
    -O                    optimize the program
    --emit-ll             keep the generated LLVM IR, in a file named as the
                          executable with .ll added
    --emit-mir            write the middle representation of the program, in a file
                          named as the executable with .mir added
    --manifest file       do not run clang: write the LLVM IR, and write the clang
                          command that builds it into this file
    --sanitize=address    build with AddressSanitizer, which stops the program at the
                          first memory error and says where; for work on cb itself
    --diagnostics=json    report errors as JSON, one object a line (default: text)
`

const runUsage = `usage: cb run [flags] file.cb [arguments]

Compiles a program and runs it. Everything after the source file is passed to the
program. cb exits with the exit code of the program.

Flags:

    -O                    optimize the program
    --sanitize=address    build with AddressSanitizer, which stops the program at the
                          first memory error and says where; for work on cb itself
    --diagnostics=json    report errors as JSON, one object a line (default: text)
`

const explainUsage = `usage: cb explain [code]

Prints the explanation of a diagnostic code, such as E0201: the rule, an example of
the mistake and an example of the fix. Without a code it lists every code.
`

// request is a parsed build or run command line.
type request struct {
	opts build.Options
	args []string // run only: the arguments for the program
	help bool
}

func usageError(name string, problem string) Result {
	return Result{
		Code:   ExitUsage,
		Stderr: "cb " + name + ": " + problem + "\n\nRun `cb " + name + " --help` for the usage.\n",
	}
}

// parseRequest reads the command line of build or run. The string it returns is the
// problem with the command line, empty when there is none.
func parseRequest(name string, args []string) (request, string) {
	req := request{}
	isBuild := name == "build"
	i := 1
	for i < len(args) {
		arg := args[i]
		i++
		switch {
		case arg == "-h" || arg == "--help":
			req.help = true
			return req, ""
		case strings.HasPrefix(arg, "--diagnostics="):
			switch format := strings.TrimPrefix(arg, "--diagnostics="); format {
			case "json":
				req.opts.JSON = true
			case "text":
				req.opts.JSON = false
			default:
				return request{}, "unknown diagnostics format " + strconv.Quote(format) + "; the formats are text and json"
			}
		case arg == "--diagnostics":
			return request{}, "the format is part of the flag: write --diagnostics=json or --diagnostics=text"
		case arg == "-O":
			req.opts.Optimize = true
		case arg == "--sanitize=address":
			req.opts.Sanitize = true
		case strings.HasPrefix(arg, "--sanitize"):
			return request{}, "the only sanitizer is address: write --sanitize=address"
		case isBuild && arg == "--emit-ll":
			req.opts.EmitLL = true
		case isBuild && arg == "--emit-mir":
			req.opts.EmitMIR = true
		case isBuild && (arg == "-o" || arg == "--manifest"):
			if i >= len(args) || args[i] == "" {
				return request{}, "the flag " + arg + " needs a file name after it"
			}
			if arg == "-o" {
				req.opts.Output = args[i]
			} else {
				req.opts.Manifest = args[i]
			}
			i++
		case isBuild && strings.HasPrefix(arg, "--manifest="):
			req.opts.Manifest = strings.TrimPrefix(arg, "--manifest=")
			if req.opts.Manifest == "" {
				return request{}, "the flag --manifest needs a file name"
			}
		case strings.HasPrefix(arg, "-") && arg != "-":
			return request{}, "unknown flag " + arg
		case req.opts.Source != "":
			return request{}, "more than one source file (" + req.opts.Source + " and " + arg + "); this version of cb compiles one file at a time"
		default:
			req.opts.Source = arg
			if !isBuild {
				// Everything after the source file belongs to the program.
				for ; i < len(args); i++ {
					req.args = append(req.args, args[i])
				}
			}
		}
	}
	switch {
	case req.opts.Source == "":
		return request{}, "no source file given"
	case !strings.HasSuffix(req.opts.Source, build.Extension):
		return request{}, strconv.Quote(req.opts.Source) + " is not a comeback source file: the name must end in " + build.Extension
	case req.opts.Output == req.opts.Source || req.opts.Manifest == req.opts.Source:
		return request{}, "the output would overwrite the source file " + req.opts.Source
	}
	req.opts.Color = !req.opts.JSON && host.StderrIsTerminal()
	return req, ""
}

func runBuild(args []string) Result {
	req, problem := parseRequest("build", args)
	if problem != "" {
		return usageError("build", problem)
	}
	if req.help {
		return Result{Code: ExitOK, Stdout: buildUsage}
	}
	stderr, ok := build.Build(req.opts)
	if !ok {
		return Result{Code: ExitError, Stderr: stderr}
	}
	return Result{Code: ExitOK, Stderr: stderr}
}

func runRun(args []string) Result {
	req, problem := parseRequest("run", args)
	if problem != "" {
		return usageError("run", problem)
	}
	if req.help {
		return Result{Code: ExitOK, Stdout: runUsage}
	}
	code, stderr := build.Run(req.opts, req.args)
	return Result{Code: code, Stderr: stderr}
}

func runExplain(args []string) Result {
	if len(args) == 1 {
		var b strings.Builder
		b.WriteString("The diagnostic codes of cb. Run `cb explain <code>` to read about one.\n\n")
		for _, entry := range diag.Catalog() {
			b.WriteString("    " + entry.Code + "  " + entry.Title + "\n")
		}
		return Result{Code: ExitOK, Stdout: b.String()}
	}
	if args[1] == "-h" || args[1] == "--help" {
		return Result{Code: ExitOK, Stdout: explainUsage}
	}
	if len(args) > 2 {
		return usageError("explain", "takes one code at a time")
	}
	entry, ok := diag.Explain(normalizeCode(args[1]))
	if !ok {
		return Result{
			Code:   ExitUsage,
			Stderr: "cb explain: there is no diagnostic code " + strconv.Quote(args[1]) + "\n\nRun `cb explain` without a code to list them all.\n",
		}
	}
	text := entry.Code + ": " + entry.Title + "\n\n" + strings.TrimSpace(entry.Text) + "\n"
	return Result{Code: ExitOK, Stdout: text}
}

// normalizeCode accepts a code the way people type it: e0201, E201 or 201 for E0201.
func normalizeCode(text string) string {
	digits := strings.TrimLeft(strings.ToUpper(strings.TrimSpace(text)), "E")
	if digits == "" || len(digits) > 4 {
		return text
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return text
		}
	}
	return "E" + strings.Repeat("0", 4-len(digits)) + digits
}
