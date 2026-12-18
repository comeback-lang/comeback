// Package build drives a compilation from a source file to an executable: the front
// end, the LLVM IR file, and clang.
package build

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/lower"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// Extension is the extension of a comeback source file.
const Extension = ".cb"

// Options says what to build and how to report.
type Options struct {
	Source   string   // what to build: the directory of a package, or a source file
	More     []string // the other files of the package, when files are named
	Output   string   // the executable to write; empty means the default, see DefaultOutput
	EmitLL   bool     // keep the generated LLVM IR beside the executable
	EmitMIR  bool     // write the MIR beside the executable
	Manifest string   // if set, do not run clang: write its command line to this file
	Optimize bool     // have clang optimize the program
	Sanitize bool     // build with AddressSanitizer, which finds memory errors as the program runs
	// Turns builds a program for the tests of cb: every function and every check asks
	// whether its turn to panic has come, which the environment says as CB_PANIC_AT.
	Turns bool
	JSON  bool // report diagnostics as JSON, one object a line
	Color bool // color the text form of diagnostics
	// Target is what the program is built for; the zero Target is the machine cb runs
	// on.
	Target target.Target
}

// Middle runs the passes that understand the program, on one file, and returns its
// MIR. Each pass runs only when the passes before it found nothing, so no message is
// ever about a mistake that was already reported.
func Middle(file source.File) (mir.Program, []diag.Diagnostic) {
	prog, found := load.Single(file, target.Native)
	program, _, diags := middle(prog, found, target.Native, true, false)
	return program, diags
}

// Lowered loads the program that targets name, as cb build does, and returns its MIR as
// lowering leaves it: before the verifier, the ownership checker and drop elaboration.
// The test of the model of the ownership rules under proof/ gives the model this MIR,
// so that the model judges the program the ownership checker judges, also one the
// checker rejects. A mistake found before lowering is returned as cb build reports it.
func Lowered(targets []string) (mir.Program, []diag.Diagnostic) {
	prog, found := load.Load(targets, target.Native)
	lowered, _, diags := front(prog, found, target.Native, true, false, []string{})
	return lowered, diags
}

// middle runs the passes on a program that the loader found, with what the loader
// reported. It returns the MIR, and the file that the messages are shown against.
// asProgram says that the package named must be a program, as it must be to build or
// run it; cb check checks any package.
func middle(prog load.Program, found []diag.Diagnostic, on target.Target, asProgram bool, turns bool) (mir.Program, source.File, []diag.Diagnostic) {
	lowered, file, diags := front(prog, found, on, asProgram, turns, emit.Roots())
	if len(diags) > 0 {
		return mir.Program{}, file, diags
	}
	program, diags := checked(lowered)
	return program, prog.File, diags
}

// front runs the passes up to lowering, as middle does, and returns the MIR that
// lowering made, or what an earlier pass found, with the file that the messages are
// shown against. roots are the functions of the package `runtime` that the program keeps
// whether it names them or not: those that the emitter calls. turns is Options.Turns.
func front(prog load.Program, found []diag.Diagnostic, on target.Target, asProgram bool, turns bool, roots []string) (mir.Program, source.File, []diag.Diagnostic) {
	if len(prog.Packages) == 0 {
		// Loading stopped before a file of the program was read.
		return mir.Program{}, prog.Shown, found
	}
	// What is wrong with the text of a file comes first: the imports that the loader
	// followed were read from that text.
	toks, diags := syntax.Lex(prog.File)
	tree, parseDiags := syntax.Parse(prog.File, toks)
	diags = append(diags, parseDiags...)
	if len(diags) > 0 {
		diag.Sort(diags)
		return mir.Program{}, prog.File, diags
	}
	if len(found) > 0 {
		return mir.Program{}, prog.Shown, found
	}
	packages, imports := []check.Package{}, []check.Import{}
	for _, p := range prog.Packages {
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
		for _, imp := range p.Imports {
			if imp.Package >= 0 {
				imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
			}
		}
	}
	// The checker hands back the tree as the passes after it read it: a name of
	// another package is one name there.
	var info check.Info
	var checkDiags []diag.Diagnostic
	if asProgram {
		tree, info, checkDiags = check.CheckProgram(tree, packages, imports, prog.Target, on)
	} else {
		tree, info, checkDiags = check.CheckPackage(tree, packages, imports, prog.Target, on)
	}
	if len(checkDiags) > 0 {
		return mir.Program{}, prog.File, leftOut(prog, forOtherTargets(prog, checkDiags, on), on)
	}
	// The functions with type parameters are followed first, each once, on stand in
	// types: in a program of its own, lowered from a copy of the tables, which is
	// given up when it has been followed.
	inGeneric := []diag.Diagnostic{}
	if info.StandIns() && !noStandIns {
		probe := info
		probe.Probe = true
		probe.Types = info.Types.Clone()
		followed := lower.Lower(tree, probe, false)
		for i := range followed.Files {
			if i < len(prog.Names) {
				followed.Files[i].Name = prog.Names[i]
			}
		}
		// It is checked and never built: it starts nowhere, and gives the package
		// variables no values.
		followed.Library = true
		inGeneric = inStandIns(followed)
	}
	lowered := lower.Lower(tree, info, turns)
	for i := range lowered.Files {
		if i < len(prog.Names) {
			lowered.Files[i].Name = prog.Names[i]
		}
	}
	if len(inGeneric) > 0 {
		// What is wrong in the other functions is reported beside it. The instances
		// are left out: what they would say has been said about their functions.
		if found := mir.VerifyEach(lowered); len(found.Problems) == 0 {
			skip := make([]bool, len(lowered.Funcs))
			for i, f := range lowered.Funcs {
				skip[i] = f.Inst != ""
			}
			inGeneric = append(inGeneric, own.CheckBut(lowered, skip)...)
			diag.Sort(inGeneric)
		}
		return mir.Program{}, prog.File, inGeneric
	}
	// Every program is compiled with the package `runtime` and keeps what it reaches of
	// it.
	for i, p := range prog.Packages {
		if p.Held {
			lowered = mir.Reached(lowered, int32(i), roots)
		}
	}
	// A library has no function main to start at: cb check checks it, and nothing
	// builds it.
	lowered.Library = !asProgram && info.Packages[info.Target].Name != "main"
	return lowered, prog.File, []diag.Diagnostic{}
}

// checked runs the passes on MIR that follow lowering.
func checked(program mir.Program) (mir.Program, []diag.Diagnostic) {
	if found := mir.VerifyEach(program); len(found.Problems) > 0 {
		out := mistake(found.Problems)
		if !found.Malformed {
			// cb compiled some functions wrong, and every function can still be
			// followed: what is wrong with the program in the others is reported
			// beside the mistake of cb, not hidden by it.
			rest := own.CheckBut(program, found.Faulty)
			if len(rest) > 0 {
				out[0].Notes = append(out[0].Notes, "the functions that cb compiled as it should were still checked: the messages that follow are about the program")
			}
			out = append(out, rest...)
		}
		return mir.Program{}, out
	}
	// The ownership checker follows every way through every function: what it finds
	// is wrong with the program, and is said in the program's own names.
	if found := own.Check(program); len(found) > 0 {
		return mir.Program{}, found
	}
	// The frees are written into the program by what the checker found, and what was
	// written is checked again: a free that is missing, or one too many, is a mistake
	// of cb that must not reach a running program.
	program = drop.Elaborate(program)
	if problems := mir.Verify(program); len(problems) > 0 {
		return mir.Program{}, mistake(problems)
	}
	if problems := mir.VerifyFrees(program); len(problems) > 0 {
		return mir.Program{}, mistake(problems)
	}
	if problems := mir.VerifyBorrows(program); len(problems) > 0 {
		return mir.Program{}, mistake(problems)
	}
	return program, []diag.Diagnostic{}
}

// noStandIns is set by a test that compares what is compiled with and without the
// program that is followed for the stand in instances.
var noStandIns = false

// inStandIns follows the program that was lowered for the stand in instances and
// returns what is wrong in the functions with type parameters: each finding once,
// though several lists of stand in types may show it.
func inStandIns(followed mir.Program) []diag.Diagnostic {
	_, found := checked(followed)
	once := []diag.Diagnostic{}
	seen := map[string]bool{}
	for _, d := range found {
		key := d.Code + " " + strconv.Itoa(d.Primary.Span.Start) + " " + strconv.Itoa(d.Primary.Span.End) + " " + d.Message
		if seen[key] {
			continue
		}
		seen[key] = true
		if d.Code == diag.InternalError {
			d.Notes = append(d.Notes, "this was found while cb followed the body of a function with type parameters for every type that its type parameters admit")
		}
		once = append(once, d)
	}
	return once
}

// mistake returns the diagnostic for what the verifier found in a program that passed
// every check: cb itself then produced something wrong. Saying so beats handing clang
// code that may do anything.
func mistake(problems []string) []diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.InternalError,
		Message:   "cb made a mistake while compiling this program",
		Unlocated: true,
		Notes:     []string{"the program is correct as far as cb can tell; the fault is in cb's own middle representation of it"},
		Help:      []string{"please report this as a defect in cb, with the program"},
	}
	const most = 5
	for i, problem := range problems {
		if i == most {
			d.Notes = append(d.Notes, strconv.Itoa(len(problems)-most)+" more findings are left out here")
			break
		}
		d.Notes = append(d.Notes, "the verifier found: "+problem)
	}
	return []diag.Diagnostic{d}
}

// Front runs the whole front end on one file and returns its LLVM IR.
func Front(file source.File) (string, []diag.Diagnostic) {
	program, diags := Middle(file)
	if len(diags) > 0 {
		return "", diags
	}
	return emit.Emit(program, emit.Options{}), diags
}

// Report returns diagnostics in the form the options ask for. The text form ends with
// a line that counts the errors and names the command that explains them.
func Report(file source.File, diags []diag.Diagnostic, opts Options) string {
	if len(diags) == 0 {
		return ""
	}
	var b strings.Builder
	// Each file is hashed once for all the diagnostics.
	digests := map[int]string{}
	if opts.JSON {
		digests = diag.Digests(file, diags)
	}
	for i, d := range diags {
		switch {
		case opts.JSON:
			b.WriteString(diag.JSONWith(file, d, digests) + "\n")
		case opts.Color:
			b.WriteString(diag.RenderColor(file, d) + "\n")
		default:
			b.WriteString(diag.Render(file, d) + "\n")
		}
		if i == len(diags)-1 && !opts.JSON {
			if len(diags) == 1 {
				b.WriteString("cb: found 1 error; run `cb explain " + diags[0].Code + "` to read more about it\n")
			} else {
				b.WriteString("cb: found " + strconv.Itoa(len(diags)) + " errors; run `cb explain " + diags[0].Code + "` to read more about the first\n")
			}
		}
	}
	return b.String()
}

// DefaultOutput returns where the executable of a program goes when no output is named:
// the current directory, under the name of the source file without its extension, or
// under the name of the directory of the package.
func DefaultOutput(sourcePath string) string {
	name := strings.TrimSuffix(filepath.Base(sourcePath), Extension)
	if !strings.HasSuffix(sourcePath, Extension) {
		if abs, err := host.Abs(sourcePath); err == nil {
			name = filepath.Base(abs)
		}
	}
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "program"
	}
	return name
}

func fileError(message string, err error) []diag.Diagnostic {
	return []diag.Diagnostic{{
		Code:      diag.FileError,
		Message:   message,
		Unlocated: true,
		Notes:     []string{"the operating system reported: " + err.Error()},
	}}
}

// analyze loads the program that opts names and runs every pass that understands it,
// up to the last verifier on MIR. cb check stops here and cb build goes on from here,
// so the two cannot report different things about a program. asProgram says that the
// package must be a program; cb check also checks a library.
func analyze(opts Options, asProgram bool) (mir.Program, source.File, []diag.Diagnostic) {
	targets := []string{opts.Source}
	targets = append(targets, opts.More...)
	prog, found := load.Load(targets, opts.Target)
	return middle(prog, found, opts.Target, asProgram, opts.Turns)
}

// Check runs every pass that Build runs before it generates code, and reports what they
// find as Build does. It writes no file and never looks for clang. It returns the text
// for standard error and whether the package is correct. A package that is not package
// main is checked as a library: it need not be a program.
func Check(opts Options) (string, bool) {
	_, file, diags := analyze(opts, false)
	return Report(file, diags, opts), len(diags) == 0
}

// Build compiles a program. It returns the text for standard error and whether the
// build succeeded.
func Build(opts Options) (string, bool) {
	program, file, diags := analyze(opts, true)
	if len(diags) > 0 {
		return Report(file, diags, opts), false
	}
	if program.Library {
		// Only cb check marks a library, and nothing builds one: it has no main.
		return Report(file, mistake([]string{"a library reached the emitter, which needs a function main"}), opts), false
	}
	ir := emit.Emit(program, emit.Options{Sanitize: opts.Sanitize, Target: opts.Target, Lines: traced(opts.Target)})

	output := opts.Output
	if output == "" {
		output = DefaultOutput(opts.Source)
		if opts.Target.WASI {
			output += ".wasm"
		}
	}
	if host.IsDirectory(output) {
		// Caught here because the linker's own message about it reads like a defect in cb.
		return Report(file, []diag.Diagnostic{{
			Code:      diag.FileError,
			Message:   "cannot write the executable `" + output + "`",
			Unlocated: true,
			Notes:     []string{"a directory with that name is in the way"},
			Help:      []string{"name another output with the flag -o"},
		}}, opts), false
	}
	if opts.EmitMIR {
		if err := host.WriteFile(output+".mir", mir.Text(program)); err != nil {
			return Report(file, fileError("cannot write `"+output+".mir`", err), opts), false
		}
	}
	if opts.EmitLL || opts.Manifest != "" {
		diags = link(opts, program, ir, output+".ll", output, true)
		return Report(file, diags, opts), len(diags) == 0
	}
	dir, err := host.MakeTempDir("cb-build-")
	if err != nil {
		return Report(file, fileError("cannot create a directory for temporary files", err), opts), false
	}
	diags = link(opts, program, ir, filepath.Join(dir, DefaultOutput(opts.Source)+".ll"), output, false)
	if err := host.RemoveAll(dir); err != nil && len(diags) == 0 {
		diags = fileError("cannot remove the temporary directory `"+dir+"`", err)
	}
	return Report(file, diags, opts), len(diags) == 0
}

// traced reports whether a program for a target has debug line information. On WebAssembly
// nothing reads it. On macOS the linker leaves it in the object file, which clang removes,
// and writes the path and the time of that file into the program.
func traced(on target.Target) bool {
	system := target.Or(on).System
	return !target.Or(on).WASI && system != "darwin"
}

// dropped returns what clang said when it found something wrong with the debug information
// and left all of it out, or "": it goes on without it, and succeeds.
func dropped(said string) string {
	for _, line := range strings.Split(said, "\n") {
		if strings.Contains(line, "invalid debug info") || strings.Contains(line, "debug info with an invalid version") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// link writes the LLVM IR and has clang turn it into the executable. A function of C
// that the program declares and the linker does not find is reported where the program
// declares it.
func link(opts Options, program mir.Program, ir string, llPath string, output string, kept bool) []diag.Diagnostic {
	if err := host.WriteFile(llPath, ir); err != nil {
		return fileError("cannot write `"+llPath+"`", err)
	}
	args := []string{"-Wno-override-module"}
	sysroot := toolchain.Sysroot{}
	if opts.Target.WASI {
		found, diags := toolchain.FindWASISysroot()
		if len(diags) > 0 {
			return diags
		}
		sysroot = found
		args = append(args, "--target="+sysroot.Triple, "--sysroot="+sysroot.Path)
	}
	if opts.Optimize {
		args = append(args, "-O2")
	}
	if opts.Sanitize {
		args = append(args, "-fsanitize=address")
	}
	if opts.Target.WASI {
		// The stack first in memory, with the size it has on other systems, and
		// memory capped: a stack pointer that runs past the low end of the stack then
		// wraps to an address no memory reaches, and the module traps (see
		// target.Wasm32).
		args = append(args, "-Wl,--stack-first", "-Wl,-z,stack-size="+strconv.FormatInt(opts.Target.Stack, 10), "-Wl,--max-memory="+strconv.FormatInt(opts.Target.Memory, 10))
	}
	// The math library last: on some targets LLVM turns an operation on floating
	// point numbers into a call of it.
	args = append(args, "-o", output, llPath, "-lm")
	if opts.Manifest != "" {
		name, _ := toolchain.ClangName()
		if err := host.WriteFile(opts.Manifest, CommandLine(name, args)+"\n"); err != nil {
			return fileError("cannot write `"+opts.Manifest+"`", err)
		}
		return []diag.Diagnostic{}
	}
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		return diags
	}
	out, err := host.Run(clang.Path, args)
	if err == nil && out.Code == 0 {
		if lost := dropped(out.Stderr); lost != "" {
			if err := host.RemoveAll(output); err != nil {
				return fileError("cannot remove `"+output+"`", err)
			}
			return mistake([]string{"clang left the debug line information out: " + lost})
		}
		// The linker of WebAssembly links a call that cannot work, and says so in a
		// warning. That is an error of the program, and no module is left behind.
		if wrong := mismatched(program, out.Stderr, opts.Target); len(wrong) > 0 {
			if err := host.RemoveAll(output); err != nil {
				return fileError("cannot remove `"+output+"`", err)
			}
			return wrong
		}
		return diags
	}
	if opts.Target.WASI {
		// A part of the toolchain for WebAssembly that is missing is said in words
		// of its own, with its package.
		if missing := toolchain.WASIProblem(clang, sysroot.Triple); len(missing) > 0 {
			return missing
		}
	}
	if missing := notFound(program, out.Stderr, opts.Target); len(missing) > 0 {
		return missing
	}
	d := diag.Diagnostic{
		Code:      diag.ClangFailed,
		Message:   "clang could not build the program",
		Unlocated: true,
		Notes:     []string{"the command was: " + CommandLine(clang.Path, args)},
	}
	if err != nil {
		d.Notes = append(d.Notes, "it could not be started: "+err.Error())
	}
	const most = 12
	lines := strings.Split(strings.TrimSpace(out.Stderr), "\n")
	for i, line := range lines {
		if i == most {
			d.Notes = append(d.Notes, "clang said "+strconv.Itoa(len(lines)-most)+" more lines, left out here")
			break
		}
		if strings.TrimSpace(line) != "" {
			d.Notes = append(d.Notes, "clang said: "+strings.TrimRight(line, " \t\r"))
		}
	}
	d.Notes = append(d.Notes, "cb found nothing wrong with the program, so the cause is a defect in cb, or the installation of clang or of the system linker")
	if !kept {
		d.Help = append(d.Help, "build again with --emit-ll to keep the LLVM IR that clang was given")
	}
	d.Help = append(d.Help, "if clang builds C programs on this machine, please report this as a defect in cb, with the program")
	return []diag.Diagnostic{d}
}

// CommandLine returns a command as one line of text, with the arguments that need it
// in double quotes.
func CommandLine(program string, args []string) string {
	parts := []string{program}
	parts = append(parts, args...)
	for i, part := range parts {
		plain := part != ""
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./=+:,@%", r)) {
				plain = false
			}
		}
		if !plain {
			parts[i] = strconv.Quote(part)
		}
	}
	return strings.Join(parts, " ")
}

// Run compiles a program into a temporary directory and runs it with the given
// arguments and the standard streams of this process. It returns the exit code for cb
// and the text for standard error. The program's own exit code is passed on.
func Run(opts Options, args []string) (int, string) {
	dir, err := host.MakeTempDir("cb-run-")
	if err != nil {
		diags := fileError("cannot create a directory for temporary files", err)
		return 1, Report(source.New(opts.Source, ""), diags, opts)
	}
	opts.Output = filepath.Join(dir, DefaultOutput(opts.Source))
	opts.EmitLL = true // the LLVM IR goes into the same directory and is removed with it
	opts.Manifest = ""
	stderr, ok := Build(opts)
	if !ok {
		if err := host.RemoveAll(dir); err != nil {
			stderr += "cb run: cannot remove the temporary directory " + dir + ": " + err.Error() + "\n"
		}
		return 1, stderr
	}
	out, err := host.RunInherit(opts.Output, args)
	if rmErr := host.RemoveAll(dir); rmErr != nil {
		stderr += "cb run: cannot remove the temporary directory " + dir + ": " + rmErr.Error() + "\n"
	}
	switch {
	case err != nil:
		return 1, stderr + "cb run: the program was built but could not be started: " + err.Error() + "\n"
	case out.Code < 0:
		return 1, stderr + "cb run: the program was stopped before it finished: " + out.Cause + "\n"
	}
	return out.Code, stderr
}
