// Package cli implements the cb command line: it picks the subcommand and reports usage.
package cli

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/debug"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/lsp"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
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
	{"debug", "compile a program and run it under a debugger"},
	{"check", "check a package without building it"},
	{"test", "run package tests"},
	{"fmt", "format source files"},
	{"fix", "make the changes that the messages of cb offer"},
	{"convert", "translate Go source to comeback"},
	{"get", "add or update a dependency"},
	{"mod", "maintain the module file"},
	{"lsp", "speak with an editor, as its language server"},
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
	case "debug":
		return runDebug(args)
	case "check":
		return runCheck(args)
	case "fix":
		return runFix(args)
	case "lsp":
		return runLSP(args)
	case "explain":
		return runExplain(args)
	case "mod":
		return runMod(args)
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

const buildUsage = `usage: cb build [flags] [package]

Compiles a program. The package is the directory of the program's package main, or the
files of that package; without one it is the current directory. A program of several
packages has a cb.mod at its root (see cb mod init), and the packages it imports are
found by their import paths.

The executable is written to the current directory, under the name of the directory of
the package, or of the first file without the extension.

Flags:

    -o output             write the executable to this path instead
    -O                    optimize the program
    --stack-size=8MB      give every goroutine a stack of this size instead of 1MB: a
                          power of two from 256KB to 1GB
    --target=wasm32-wasip1
                          build a WebAssembly module for WASI instead, named as the
                          executable with .wasm added; it needs wasi-libc (see
                          cb explain E0306)
    --link=static         put every library of C into the program, which is then one file: on
                          Linux it is linked with musl and runs on any distribution (see
                          cb explain E0311); --link=dynamic, the default, does not
    --c-lib=folder        look for the libraries of C that the program names in this folder
                          too, before those of the system; it may be given several times
    --c-include=folder    look for the headers of C in this folder too, before those of the
                          system; it may be given several times
    --c-asm               let the C files of the program hold assembly, which can put any
                          file of this machine into it
    --emit-ll             keep the generated LLVM IR, in a file named as the
                          executable with .ll added
    --emit-mir            write the middle representation of the program, in a file
                          named as the executable with .mir added
    --manifest file       do not run clang: write the LLVM IR, and write the clang
                          command that builds it into this file
    --sanitize=address    build with AddressSanitizer, which stops the program at the
                          first memory error and says where; for work on cb itself
    --sanitize=thread     build with ThreadSanitizer, which stops the program where two
                          goroutines use the same memory at once and one of them writes;
                          only what is reached through unsafe code or C can do that
    --diagnostics=json    report errors as JSON, one object a line (default: text)

The object files that clang makes are kept in the user's cache directory, and one is
used again when the code it was made from has not changed. The environment variable
CB_CACHE names another directory for them, and CB_CACHE=off keeps none.
`

const runUsage = `usage: cb run [flags] package [arguments]

Compiles a program and runs it. The package is the directory of the program's package
main, or the files of that package. Everything after it is passed to the program, and
cb exits with the exit code of the program. Without a package, cb runs the program of
the current directory.

Flags:

    -O                    optimize the program
    --stack-size=8MB      give every goroutine a stack of this size instead of 1MB: a
                          power of two from 256KB to 1GB
    --link=static         put every library of C into the program, which is then one file: on
                          Linux it is linked with musl and runs on any distribution (see
                          cb explain E0311); --link=dynamic, the default, does not
    --c-lib=folder        look for the libraries of C that the program names in this folder
                          too, before those of the system; it may be given several times
    --c-include=folder    look for the headers of C in this folder too, before those of the
                          system; it may be given several times
    --c-asm               let the C files of the program hold assembly, which can put any
                          file of this machine into it
    --sanitize=address    build with AddressSanitizer, which stops the program at the
                          first memory error and says where; for work on cb itself
    --sanitize=thread     build with ThreadSanitizer, which stops the program where two
                          goroutines use the same memory at once and one of them writes;
                          only what is reached through unsafe code or C can do that
    --diagnostics=json    report errors as JSON, one object a line (default: text)

A program with goroutines runs them on as many threads as it may use processors. The
environment variable CB_PROCS sets another number of threads. With CB_SEED=n one thread
runs them, in an order that the number n decides and that is the same in every run.
CB_THREADS sets how many more threads there may be, for goroutines that are pinned to
one with runtime.Pin or that keep one for long.
`

const debugUsage = `usage: cb debug [flags] package [arguments]
       cb debug --dap [flags]

Compiles a program and runs it under the debugger LLDB. The package is the directory of
the program's package main, or the files of that package. Everything after it is passed to
the program. Without a package, cb debugs the program of the current directory.

LLDB is told how comeback lays out its values, so that a slice shows its elements, a map
its entries and an optional its value or none. Each goroutine is a thread in its lists, and
a step stays with its goroutine. The program stops where a panic is raised, before anything
of the function is left; the command "breakpoint disable panic" has it go on there.

    b main.cb:12          stop at a line; "b main.load" stops in a function
    run                   start the program
    v                     show the variables; "v page.lines[1]" shows a part of one
    n, s, finish, c       step over, step into, leave the function, go on
    bt, thread list       the calls of a goroutine, and all goroutines

Flags:

    --dap                 speak the Debug Adapter Protocol with an editor over the standard
                          input and output. The editor starts this command by itself
    -O                    optimize the program, which then has fewer variables to show
    --stack-size=8MB      give every goroutine a stack of this size instead of 1MB: a
                          power of two from 256KB to 1GB
    --link=static         put every library of C into the program, as cb run --link does
    --c-lib=folder        look for the libraries of C that the program names in this folder
                          too, before those of the system; it may be given several times
    --c-include=folder    look for the headers of C in this folder too, before those of the
                          system; it may be given several times
    --c-asm               let the C files of the program hold assembly, which can put any
                          file of this machine into it
    --sanitize=address    build with AddressSanitizer, and --sanitize=thread with
                          ThreadSanitizer, as cb run does
    --diagnostics=json    report errors as JSON, one object a line (default: text)

cb takes the LLDB that lies beside clang, and where there is none a program named lldb on
the path. An editor needs LLDB of LLVM 20 or a later one. The environment variable CB_LLDB
names another one.
`

const checkUsage = `usage: cb check [flags] [package]

Checks a package without building it: cb runs every check that cb build runs and stops
before it would generate code. It writes no file, and needs clang only where the program
imports a header of C, which clang reads. The package is a directory, or the files of one
package; without one it is the current directory. A package main is checked as a program;
any other package is checked as a library, with every check but that it be a program. cb
check exits with 0 when the package is correct and with 1 when it is not, with the
messages cb build gives, and with 2 when the command line is wrong.

Flags:

    --target=wasm32-wasip1
                          check the package for WebAssembly with WASI, with the
                          limits of that target, as cb build --target does
    --link=static         check the package for a static program, as cb build --link does
    --c-include=folder    look for the headers of C that the program imports in this folder
                          too, before those of the system; it may be given several times
    --hints               say as well where a signature asks for more than its function needs:
                          an inout parameter that is never written, for one (see cb explain
                          W0310); --hints=all says so too of what other packages can call
    --diagnostics=json    report errors as JSON, one object a line (default: text)
`

const fixUsage = `usage: cb fix [flags] [package]

Checks a package as cb check does, and makes the changes that its errors offer. The
package is a directory, or the files of one package; without one it is the current
directory.

A change is made where it is the only help that a message gives. Where a message names
several ways, the programmer chooses one, and a change that only the programmer can want
is left as well: one that discards an error, leaves the function without a word, copies
data, vouches for an unsafe operation, or takes a name that is no more than similar. The
package is checked again after every step, since a repaired error may uncover the next,
and a change that does not repair its error is not made.

Only files of the package are written, and the cb.mod of its module. cb fix prints a line
for each change, and then the messages that are left. It exits with 0 when the package is
correct in the end, with 1 when it is not, and with 2 when the command line is wrong.

Flags:

    --show                print the changes as a diff, and write nothing
    --hints               make the changes as well that cb check --hints offers, in a package
                          that is correct; --hints=all those for what other packages can call
    --target=wasm32-wasip1
                          check the package for WebAssembly with WASI
    --link=static         check the package for a static program
    --c-include=folder    look for the headers of C that the program imports in this folder
                          too, before those of the system; it may be given several times
    --diagnostics=json    report the errors that are left as JSON, one object a line
                          (default: text)
`

const lspUsage = `usage: cb lsp [flags]

Speaks with an editor over the standard input and output, as the language server of
comeback. An editor starts this command by itself: there is nothing to read here for a
person. The protocol is the Language Server Protocol, version 3.17.

The server checks what is open in the editor as cb check does, while it is written, and
offers the changes that its messages have. It says what a name stands for, where it is
declared and used, what its value owns or borrows, and gives a name to a thing in every
place at once. It ends when the editor does.

Settings of the client, in the options that it starts the server with or in the section
"comeback" of its settings:

    hints                 "off", "own" or "all": the hints of cb check --hints, for what
                          no other package can call (own) or for everything (default: own)
    inlayHints.moved      true or false: mark where a value is given away (default: true)
    inlayHints.freed      true or false: mark where a value is freed (default: true)

Flags:

    --c-include=folder    look for the headers of C that a program imports in this folder
                          too, before those of the system; it may be given several times
    --stdio               the standard input and output, as without it
`

const modUsage = `usage: cb mod init <module path>

Creates the file cb.mod in the current directory, which makes the directory the root of
a module. The module path is the start of the import path of every package below it:
with the module path example.com/app, the directory store is imported as
"example.com/app/store".

The other commands of cb mod arrive with modules.
`

const explainUsage = `usage: cb explain [code]

Prints the explanation of a diagnostic code, such as E0201: the rule, an example of
the mistake and an example of the fix. Without a code it lists every code.
`

// request is a parsed build, run, debug, check or fix command line.
type request struct {
	opts build.Options
	args []string // run and debug only: the arguments for the program
	show bool     // fix only: print the changes, and write nothing
	dap  bool     // debug only: speak with an editor
	help bool
}

func usageError(name string, problem string) Result {
	return Result{
		Code:   ExitUsage,
		Stderr: "cb " + name + ": " + problem + "\n\nRun `cb " + name + " --help` for the usage.\n",
	}
}

// parseRequest reads the command line of build, run, debug, check or fix. The string it returns is
// the problem with the command line, empty when there is none.
func parseRequest(name string, args []string) (request, string) {
	req := request{}
	isBuild, isRun := name == "build", name == "run" || name == "debug"
	stack, link := int64(0), ""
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
		case !isBuild && !isRun && buildsSomething(arg):
			return request{}, refuses("cb "+name, arg)
		case !isBuild && !isRun && arg == "--hints":
			req.opts.Hints = build.OwnHints
		case !isBuild && !isRun && arg == "--hints=all":
			req.opts.Hints = build.AllHints
		case !isBuild && !isRun && strings.HasPrefix(arg, "--hints="):
			return request{}, "the hints are given for what no other module can call, with --hints, or for everything, with --hints=all"
		case arg == "--hints":
			return request{}, "cb " + name + " gives no hints: they belong to cb check and cb fix"
		case name == "fix" && arg == "--show":
			req.show = true
		case name == "debug" && arg == "--dap" && req.opts.Source == "":
			req.dap = true
		case arg == "-O":
			req.opts.Optimize = true
		case strings.HasPrefix(arg, "--target") && isRun:
			return request{}, "cb " + name + " runs the program on this machine and takes no --target: build a module with `cb build --target=wasm32-wasip1`, and run it under a WASI runtime, such as wasmtime or Node"
		case arg == "--target":
			return request{}, "the target is part of the flag: write --target=wasm32-wasip1"
		case strings.HasPrefix(arg, "--target="):
			name := strings.TrimPrefix(arg, "--target=")
			on, known := target.Lookup(name)
			if !known {
				return request{}, "unknown target " + strconv.Quote(name) + "; the one target besides this machine is wasm32-wasip1, and without --target cb builds for this machine"
			}
			req.opts.Target = on
		case arg == "--link":
			return request{}, "the way of linking is part of the flag: write --link=static or --link=dynamic"
		case strings.HasPrefix(arg, "--link="):
			link = strings.TrimPrefix(arg, "--link=")
			if link != "static" && link != "dynamic" {
				return request{}, "a program is linked in one of two ways, and " + strconv.Quote(link) + " is none of them: write --link=static or --link=dynamic"
			}
		case arg == "--stack-size":
			return request{}, "the size is part of the flag: write --stack-size=8MB"
		case strings.HasPrefix(arg, "--stack-size="):
			size, problem := stackSize(strings.TrimPrefix(arg, "--stack-size="))
			if problem != "" {
				return request{}, problem
			}
			stack = size
		case arg == "--c-lib":
			return request{}, "the folder is part of the flag: write --c-lib=FOLDER"
		case strings.HasPrefix(arg, "--c-lib="):
			folder := strings.TrimPrefix(arg, "--c-lib=")
			if !host.IsDirectory(folder) {
				return request{}, "--c-lib names a folder that holds libraries of C, and " + strconv.Quote(folder) + " is none"
			}
			req.opts.Folders = append(req.opts.Folders, folder)
		case arg == "--c-include":
			return request{}, "the folder is part of the flag: write --c-include=FOLDER"
		case strings.HasPrefix(arg, "--c-include="):
			folder := strings.TrimPrefix(arg, "--c-include=")
			if !host.IsDirectory(folder) {
				return request{}, "--c-include names a folder that holds headers of C, and " + strconv.Quote(folder) + " is none"
			}
			if strings.ContainsAny(folder, "\r\n") {
				return request{}, "--c-include names a folder with the end of a line in its name, " + strconv.Quote(folder) + ", and clang takes such a name for two: give it a name without"
			}
			req.opts.Includes = append(req.opts.Includes, folder)
		case arg == "--c-asm":
			req.opts.Assembly = true
		case arg == "--sanitize=address":
			req.opts.Sanitize = true
		case arg == "--sanitize=thread":
			req.opts.Races = target.ProgramRaces
		case arg == "--sanitize=runtime":
			// For the tests of cb, and not in the help: see target.AllRaces.
			req.opts.Races = target.AllRaces
		case strings.HasPrefix(arg, "--sanitize"):
			return request{}, "the sanitizers are address and thread: write --sanitize=address or --sanitize=thread"
		case arg == "--panic-in-turn":
			// For the tests of cb, and not in the help: see build.Options.
			req.opts.Turns = true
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
		case req.opts.Source == "":
			req.opts.Source = arg
			if isRun {
				// The files of the package come first, and everything after them
				// belongs to the program; a directory is a package by itself.
				for ; i < len(args) && strings.HasSuffix(arg, build.Extension) && strings.HasSuffix(args[i], build.Extension); i++ {
					req.opts.More = append(req.opts.More, args[i])
				}
				for ; i < len(args); i++ {
					req.args = append(req.args, args[i])
				}
			}
		default:
			req.opts.More = append(req.opts.More, arg)
		}
	}
	if req.opts.Source == "" {
		req.opts.Source = "."
	}
	sources := []string{req.opts.Source}
	sources = append(sources, req.opts.More...)
	for _, name := range sources {
		switch {
		case strings.HasSuffix(name, build.Extension) && !host.IsDirectory(name):
			if req.opts.Output == name || req.opts.Manifest == name {
				return request{}, "the output would overwrite the source file " + name
			}
		case len(sources) > 1:
			return request{}, strconv.Quote(name) + " is not a comeback source file: name one directory, or the files of one package, which end in " + build.Extension
		case !host.IsDirectory(name):
			return request{}, strconv.Quote(name) + " is neither a directory nor a comeback source file: the name of a source file ends in " + build.Extension
		}
	}
	if req.opts.Sanitize && req.opts.Target.WASI {
		return request{}, "--sanitize=address cannot build for " + req.opts.Target.Name + ": AddressSanitizer does not support WebAssembly"
	}
	if req.opts.Races != target.NoRaces && req.opts.Target.WASI {
		return request{}, "--sanitize=thread cannot build for " + req.opts.Target.Name + ": ThreadSanitizer does not support WebAssembly"
	}
	if req.opts.Races != target.NoRaces && req.opts.Sanitize {
		return request{}, "a program is built with one sanitizer: --sanitize=address and --sanitize=thread each keep notes of the same memory, so build it twice"
	}
	if link != "" {
		on := target.Or(req.opts.Target)
		if link == "dynamic" && on.WASI {
			return request{}, "--link=dynamic cannot build for " + on.Name + ": a WebAssembly module is one file, with its libraries in it"
		}
		if link == "static" && (req.opts.Sanitize || req.opts.Races != target.NoRaces) {
			return request{}, "a program is built with a sanitizer or as a static one, not both: the sanitizers put themselves in the place of a C library that is loaded when the program runs"
		}
		on.Static = link == "static" && !on.WASI
		req.opts.Target = on
	}
	if stack != 0 {
		on := target.Or(req.opts.Target)
		if on.WASI {
			return request{}, "--stack-size has no effect for " + on.Name + ": the stack of a WebAssembly module is a part of its memory, and has 8MB"
		}
		on.Stack = stack
		req.opts.Target = on
	}
	req.opts.Color = !req.opts.JSON && host.StderrIsTerminal()
	return req, ""
}

// stackSize reads the size after --stack-size, and returns it in bytes or says what is
// wrong with it.
func stackSize(text string) (int64, string) {
	number, unit := text, int64(0)
	for _, u := range []struct {
		name  string
		bytes int64
	}{{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30}} {
		if strings.HasSuffix(text, u.name) {
			number, unit = strings.TrimSuffix(text, u.name), u.bytes
		}
	}
	n, err := strconv.ParseUint(number, 10, 31)
	if err != nil && unit != 0 && number != "" && strings.Trim(number, "0123456789") == "" {
		return 0, "a stack of " + text + " is too large: the largest is --stack-size=" + target.ShowSize(target.LargestStack)
	}
	if err != nil || unit == 0 {
		return 0, strconv.Quote(text) + " is not a size: write a number and KB, MB or GB, as in --stack-size=8MB"
	}
	size := int64(n) * unit
	switch {
	case size < target.SmallestStack:
		return 0, "a stack of " + text + " is too small: the smallest is --stack-size=" + target.ShowSize(target.SmallestStack)
	case size > target.LargestStack:
		return 0, "a stack of " + text + " is too large: the largest is --stack-size=" + target.ShowSize(target.LargestStack)
	case size&(size-1) != 0:
		above := int64(target.SmallestStack)
		for above < size {
			above *= 2
		}
		return 0, "the size of a stack is a power of two, which " + text + " is not: write --stack-size=" + target.ShowSize(above/2) + " or --stack-size=" + target.ShowSize(above)
	}
	return size, ""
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

// buildsSomething reports whether a flag of cb build or cb run is about the code they
// generate, the files they write or the program they run, which cb check and cb fix do not
// have.
func buildsSomething(arg string) bool {
	switch {
	case arg == "-O", arg == "-o", arg == "--emit-ll", arg == "--emit-mir":
		return true
	}
	return arg == "--c-asm" || arg == "--c-lib" || strings.HasPrefix(arg, "--c-lib=") || arg == "--stack-size" || strings.HasPrefix(arg, "--stack-size=") || arg == "--sanitize" || strings.HasPrefix(arg, "--sanitize=") || arg == "--manifest" || strings.HasPrefix(arg, "--manifest=")
}

// refuses says why cb check and cb fix take no such flag, and which command does.
func refuses(command string, arg string) string {
	flag, _, _ := strings.Cut(arg, "=")
	switch flag {
	case "-O":
		return command + " generates no code, so it has nothing to optimize: -O belongs to cb build and cb run"
	case "--c-lib":
		return command + " links nothing, so it looks for no library: --c-lib belongs to cb build and cb run"
	case "--c-asm":
		return command + " compiles no C file: --c-asm belongs to cb build and cb run"
	case "--stack-size":
		return command + " runs no program, so there is no stack to size: --stack-size belongs to cb build and cb run"
	case "--sanitize":
		return command + " runs no program, so it has nothing to sanitize: --sanitize belongs to cb build and cb run"
	}
	return command + " builds no program: " + flag + " belongs to cb build"
}

// runCheck checks a package as cb build would, and stops before generating code; a
// package that is not package main is checked as a library.
func runCheck(args []string) Result {
	req, problem := parseRequest("check", args)
	if problem != "" {
		return usageError("check", problem)
	}
	if req.help {
		return Result{Code: ExitOK, Stdout: checkUsage}
	}
	stderr, ok := build.Check(req.opts)
	if !ok {
		return Result{Code: ExitError, Stderr: stderr}
	}
	return Result{Code: ExitOK, Stderr: stderr}
}

// runFix makes the changes that the errors of a package offer, and reports what is left.
func runFix(args []string) Result {
	req, problem := parseRequest("fix", args)
	if problem != "" {
		return usageError("fix", problem)
	}
	if req.help {
		return Result{Code: ExitOK, Stdout: fixUsage}
	}
	fixed := build.Fix(req.opts, req.show)
	if !fixed.OK {
		return Result{Code: ExitError, Stdout: fixed.Changes, Stderr: fixed.Report}
	}
	return Result{Code: ExitOK, Stdout: fixed.Changes, Stderr: fixed.Report}
}

// runLSP serves an editor until it has had enough.
func runLSP(args []string) Result {
	opts := build.Options{Hints: build.OwnHints} // an editor shows them unasked, until its settings say otherwise
	for _, arg := range args[1:] {
		folder, include := strings.CutPrefix(arg, "--c-include=")
		switch {
		case arg == "-h" || arg == "--help":
			return Result{Code: ExitOK, Stdout: lspUsage}
		case arg == "--stdio":
		case include && !host.IsDirectory(folder):
			return usageError("lsp", "--c-include names a folder that holds headers of C, and "+strconv.Quote(folder)+" is none")
		case include:
			opts.Includes = append(opts.Includes, folder)
		case strings.HasPrefix(arg, "-"):
			return usageError("lsp", "unknown flag "+arg)
		default:
			return usageError("lsp", "takes no package: the editor says which files are open")
		}
	}
	return Result{Code: lsp.Serve(opts, version.Version)}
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

// runDebug builds a program and has LLDB run it, in the terminal or for an editor.
func runDebug(args []string) Result {
	req, problem := parseRequest("debug", args)
	if problem != "" {
		return usageError("debug", problem)
	}
	if req.help {
		return Result{Code: ExitOK, Stdout: debugUsage}
	}
	if !req.dap {
		code, stderr := debug.Terminal(req.opts, req.args)
		return Result{Code: code, Stderr: stderr}
	}
	flags := []string{}
	for _, arg := range args[1:] {
		if arg == "--dap" {
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			return usageError("debug", "--dap takes no package: the editor names the program")
		}
		flags = append(flags, arg)
	}
	return Result{Code: debug.Serve(flags, func(line []string) (build.Options, string) {
		whole := []string{"debug"}
		whole = append(whole, line...)
		req, problem := parseRequest("debug", whole)
		return req.opts, problem
	})}
}

// runMod maintains the module file. Its one command for now writes a new one.
func runMod(args []string) Result {
	if len(args) > 1 && (args[1] == "-h" || args[1] == "--help") {
		return Result{Code: ExitOK, Stdout: modUsage}
	}
	if len(args) < 2 {
		return usageError("mod", "no command given; the one command for now is init")
	}
	if args[1] != "init" {
		for _, later := range []string{"tidy", "vendor", "download", "verify", "graph", "why", "edit"} {
			if args[1] == later {
				return Result{Code: ExitUsage, Stderr: "cb mod " + later + ": not implemented yet\n"}
			}
		}
		return usageError("mod", "unknown command "+strconv.Quote(args[1])+"; the one command for now is init")
	}
	switch {
	case len(args) == 2:
		return usageError("mod", "init needs the path of the module, as in `cb mod init example.com/app`")
	case len(args) > 3:
		return usageError("mod", "init takes one module path")
	case strings.HasPrefix(args[2], "-"):
		return usageError("mod", "unknown flag "+args[2])
	}
	file, diags := load.Init(".", args[2])
	if len(diags) > 0 {
		opts := build.Options{Color: host.StderrIsTerminal()}
		return Result{Code: ExitError, Stderr: build.Report(source.New(file, ""), diags, opts)}
	}
	return Result{Code: ExitOK, Stderr: "cb: created " + file + " for the module " + args[2] + "\n"}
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

// normalizeCode accepts a code the way people type it: e0201, E201 or 201 for E0201, and w301 for W0301.
func normalizeCode(text string) string {
	letter, digits := "E", strings.ToUpper(strings.TrimSpace(text))
	if strings.HasPrefix(digits, "W") {
		letter = "W"
	}
	digits = strings.TrimLeft(digits, letter)
	if digits == "" || len(digits) > 4 {
		return text
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return text
		}
	}
	return letter + strings.Repeat("0", 4-len(digits)) + digits
}
