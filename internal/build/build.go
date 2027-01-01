// Package build drives a compilation from a source file to an executable: the front
// end, the LLVM IR file, and clang.
package build

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/cold"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/drop"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/hint"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/lower"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/spare"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// Extension is the extension of a comeback source file.
const Extension = ".cb"

// Options says what to build and how to report.
type Options struct {
	Source   string       // what to build: the directory of a package, or a source file
	More     []string     // the other files of the package, when files are named
	Output   string       // the executable to write; empty means the default, see DefaultOutput
	EmitLL   bool         // keep the generated LLVM IR beside the executable
	EmitMIR  bool         // write the MIR beside the executable
	Manifest string       // if set, do not run clang: write its command line to this file
	Optimize bool         // have clang optimize the program
	Sanitize bool         // build with AddressSanitizer, which finds memory errors as the program runs
	Races    target.Races // build with ThreadSanitizer, which finds races between goroutines
	// Turns builds a program for the tests of cb: every function and every check asks
	// whether its turn to panic has come, which the environment says as CB_PANIC_AT.
	Turns bool
	JSON  bool // report diagnostics as JSON, one object a line
	Color bool // color the text form of diagnostics
	// Debug keeps what a debugger reads also where a program has none of it as a rule, see traced.
	Debug bool
	// Target is what the program is built for; the zero Target is the machine cb runs
	// on.
	Target target.Target
	// Folders are the directories in which the linker looks for libraries of C before those of the
	// system, and Includes those in which clang looks for headers, each as it was named: by its full path or
	// from the folder on in which cb was started.
	Folders  []string
	Includes []string
	// Assembly says that the C files of the program may hold assembly, which can put any file of this
	// machine into it.
	Assembly bool
	// Texts has the files that are read from memory and not from the disk.
	Texts load.Texts
	// Hints says which hints on signatures are given beside the messages. Only Check and Fix give any.
	Hints Hints
}

// Hints says which hints on signatures that ask for more than their function needs are given.
type Hints uint8

// The answers. A signature that another package can see is a promise, which may ask for more on purpose, and the
// calls there are not in sight.
const (
	NoHints  Hints = iota
	OwnHints       // of what no other package can call
	AllHints       // of what other packages can call as well
)

// asked is what is wanted of the passes beside the program.
type asked struct {
	turns bool // see Options.Turns
	hints Hints
}

// Middle runs the passes that understand the program, on one file, and returns its
// MIR. Each pass runs only when the passes before it found nothing, so no message is
// ever about a mistake that was already reported.
func Middle(file source.File) (mir.Program, []diag.Diagnostic) {
	return MiddleFor(file, target.Native)
}

// MiddleFor is Middle for a target, whose files of the package `runtime` it takes.
func MiddleFor(file source.File, on target.Target) (mir.Program, []diag.Diagnostic) {
	prog, found := load.Single(file, on, headerReader{opts: Options{Target: on}})
	program, _, diags := middle(prog, found, on, true, asked{})
	return program, diags
}

// Lowered loads the program that targets name, as cb build does, and returns its MIR as
// lowering leaves it: before the verifier, the ownership checker and drop elaboration.
// The test of the model of the ownership rules under proof/ gives the model this MIR,
// so that the model judges the program the ownership checker judges, also one the
// checker rejects. A mistake found before lowering is returned as cb build reports it.
func Lowered(targets []string) (mir.Program, []diag.Diagnostic) {
	prog, found := load.LoadWith(targets, target.Native, headerReader{opts: Options{Target: target.Native}})
	lowered, _, diags := front(prog, found, target.Native, true, asked{}, false)
	if !diag.Failed(diags) {
		diags = []diag.Diagnostic{} // the model has no word for a warning
	}
	return lowered, diags
}

// middle runs the passes on a program that the loader found, with what the loader
// reported. It returns the MIR, and the file that the messages are shown against.
// asProgram says that the package named must be a program, as it must be to build or
// run it; cb check checks any package, and keeps nothing for the emitter, which it does
// not call. A program without an error may have warnings.
func middle(prog load.Program, found []diag.Diagnostic, on target.Target, asProgram bool, ask asked) (mir.Program, source.File, []diag.Diagnostic) {
	lowered, file, warnings := front(prog, found, on, asProgram, ask, asProgram)
	if diag.Failed(warnings) {
		return mir.Program{}, file, warnings
	}
	program, diags := checked(lowered)
	if len(diags) == 0 {
		diags = warnings
	}
	return program, prog.File, diags
}

// front runs the passes up to lowering, as middle does, and returns the MIR that
// lowering made, or what an earlier pass found, with the file that the messages are
// shown against. What it returns with the MIR are warnings. whole says that the program keeps also those
// functions of the package `runtime` that it does not name and the emitter calls.
func front(prog load.Program, found []diag.Diagnostic, on target.Target, asProgram bool, ask asked, whole bool) (mir.Program, source.File, []diag.Diagnostic) {
	named, file, wrong := upToTypes(prog, found, on, asProgram, false)
	if !named.right {
		return mir.Program{}, file, wrong
	}
	_, lowered, diags := belowTypes(prog, found, named, on, asProgram, ask, whole)
	return lowered, prog.File, diags
}

// belowTypes is below, and returns what the checker learned of the program that was lowered. The bodies of the packages
// that come with cb were checked where the program asks for them. If one is missing that the program reaches after all,
// the program is checked and lowered again with every body, which takes longer and leaves nothing out.
func belowTypes(prog load.Program, found []diag.Diagnostic, named understood, on target.Target, asProgram bool, ask asked, whole bool) (understood, mir.Program, []diag.Diagnostic) {
	lowered, diags := below(prog, named, on, asProgram, ask, whole)
	missed := mir.Unread(lowered)
	if len(missed) == 0 {
		return named, lowered, diags
	}
	named, _, diags = upToTypes(prog, found, on, asProgram, true)
	if !named.right {
		return named, mir.Program{}, diags
	}
	named.missed = missed
	lowered, diags = below(prog, named, on, asProgram, ask, whole)
	if lacks := mir.Unread(lowered); len(lacks) > 0 {
		return named, mir.Program{}, mistake(lacks)
	}
	return named, lowered, diags
}

// understood is a program whose names and types were asked about. With a mistake in them its tables have
// what the checker learned all the same; a program that could not be read has no tables.
type understood struct {
	tree  syntax.Tree
	info  check.Info
	decls map[int]own.Declared // the functions with a body
	right bool                 // nothing was found wrong so far
	// missed has the functions for which the program had to be read a second time (see belowTypes).
	missed []string
}

// upToTypes runs the passes up to the checker, and returns what they learned, with what is wrong and the file
// that it is shown against. every says that no body is left to be read on demand.
func upToTypes(prog load.Program, found []diag.Diagnostic, on target.Target, asProgram bool, every bool) (understood, source.File, []diag.Diagnostic) {
	if len(prog.Packages) == 0 {
		// Loading stopped before a file of the program was read.
		return understood{}, prog.Shown, found
	}
	// What is wrong with the text of a file comes first: the imports that the loader
	// followed were read from that text.
	toks, diags := syntax.Lex(prog.File)
	tree, parseDiags := syntax.Parse(prog.File, toks)
	diags = append(diags, parseDiags...)
	if len(diags) > 0 {
		diag.Sort(diags)
		return understood{}, prog.File, diags
	}
	if len(found) > 0 {
		return understood{}, prog.Shown, found
	}
	packages, imports := []check.Package{}, []check.Import{}
	for _, p := range prog.Packages {
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held, OnDemand: !every && readOnDemand(p), Header: p.Header, Of: p.Of, Beside: int32(p.Beside)})
		for _, imp := range p.Imports {
			if imp.Package >= 0 {
				imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
			}
		}
	}
	decls := withBodies(tree) // the checker leaves those with type parameters out of the tree
	// The checker hands back the tree as the passes after it read it: a name of
	// another package is one name there.
	var info check.Info
	var checkDiags []diag.Diagnostic
	if asProgram {
		tree, info, checkDiags = check.CheckProgram(tree, packages, imports, prog.Target, on)
	} else {
		tree, info, checkDiags = check.CheckPackage(tree, packages, imports, prog.Target, on)
	}
	named := understood{tree: tree, info: info, decls: decls}
	if checkDiags = atUses(prog, checkDiags); len(checkDiags) > 0 {
		return named, prog.File, leftOut(prog, forOtherTargets(prog, checkDiags, on), on)
	}
	if wrong := info.WrongLayouts(); len(wrong) > 0 {
		return named, prog.File, mistake(wrong)
	}
	if unused := notUsed(prog, tree); len(unused) > 0 {
		return named, prog.File, unused
	}
	named.right = true
	return named, prog.File, []diag.Diagnostic{}
}

// below lowers a program whose names and types are right, and returns its MIR with the warnings, or what is
// wrong in a function with type parameters.
func below(prog load.Program, named understood, on target.Target, asProgram bool, ask asked, whole bool) (mir.Program, []diag.Diagnostic) {
	tree, info, decls := named.tree, named.info, named.decls
	// The functions with type parameters are followed first, each once, on stand in
	// types: in a program of its own, lowered from a copy of the tables, which is
	// given up when it has been followed.
	inGeneric, endless, bodies := []diag.Diagnostic{}, []diag.Diagnostic{}, []mir.Program{}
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
		endless = own.Endless(followed, decls, neverReturn(prog, followed))
		bodies = append(bodies, followed)
	}
	lowered := lower.Lower(tree, info, ask.turns)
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
		return mir.Program{}, inGeneric
	}
	// Every program is compiled with the package `runtime` and keeps what it reaches of
	// it.
	roots := []mir.Root{}
	if whole {
		roots = emit.Roots(lowered)
	}
	for i, p := range prog.Packages {
		if readOnDemand(p) {
			lowered = mir.Reached(lowered, int32(i), roots)
		}
	}
	declaredAtUses(prog, lowered)
	lowered.Libraries = libraries(tree, prog)
	lowered.Root = prog.Root
	for i, p := range prog.Packages {
		if p.Of.C != "" {
			lowered.CFiles = append(lowered.CFiles, mir.CFile{Pkg: int32(i), Name: "cb:" + p.Header + ".c", Shown: p.File.Shown, Path: p.File.Path, Text: p.Of.C})
		}
		for _, f := range p.C {
			lowered.CFiles = append(lowered.CFiles, mir.CFile{Pkg: int32(i), Name: f.Name, Shown: f.Shown, Path: f.Path})
		}
		for _, f := range p.CLeft {
			lowered.CLeft = append(lowered.CLeft, mir.CFile{Pkg: int32(i), Name: f.Name, Why: f.Why})
		}
	}
	// A library has no function main to start at: cb check checks it, and nothing
	// builds it.
	lowered.Library = !asProgram && info.Packages[info.Target].Name != "main"
	hints := []diag.Diagnostic{}
	if ask.hints != NoHints {
		bodies = append(bodies, lowered)
		// What lies beside the files of the program can only take hints away, and is read where there are some.
		hints = hint.Of(tree, info, bodies, target.Or(on).Layout, hint.Outside{}, ask.hints == AllHints)
		if len(hints) > 0 {
			hints = hint.Of(tree, info, bodies, target.Or(on).Layout, outside(prog, on), ask.hints == AllHints)
		}
	}
	return lowered, inOrder(info.Warnings, endless, own.Endless(lowered, decls, neverReturn(prog, lowered)), hints)
}

// inOrder returns the warnings of several passes in the order of the source. Two of one kind at one place
// are one, also where they are about several instances of a function.
func inOrder(warnings []diag.Diagnostic, more ...[]diag.Diagnostic) []diag.Diagnostic {
	all := []diag.Diagnostic{}
	all = append(all, warnings...)
	for _, list := range more {
		for _, d := range list {
			known := false
			for _, other := range all {
				known = known || other.Code == d.Code && other.Primary.Span == d.Primary.Span
			}
			if !known {
				all = append(all, d)
			}
		}
	}
	diag.Sort(all)
	return all
}

// withBodies returns the declarations of functions with a body, by where they begin.
func withBodies(tree syntax.Tree) map[int]own.Declared {
	decls := map[int]own.Declared{}
	for _, n := range tree.Nodes {
		if n.Kind == syntax.NodeFuncDecl && n.C != 0 {
			decls[n.Span.Start] = own.Declared{Name: tree.Node(n.A).Span, Method: n.D != 0}
		}
	}
	return decls
}

// neverReturn says which functions of C never return: those of which a header says so, and those of the
// C library that a program declares by hand.
func neverReturn(prog load.Program, lowered mir.Program) []bool {
	never := make([]bool, len(lowered.Funcs))
	for i, f := range lowered.Funcs {
		switch f.Extern {
		case "":
			continue
		case "_Exit", "_exit", "abort", "exit", "longjmp", "pthread_exit", "quick_exit", "siglongjmp":
			never[i] = true
			continue
		}
		if f.Pkg < 0 || int(f.Pkg) >= len(prog.Packages) {
			continue
		}
		for _, name := range prog.Packages[f.Pkg].Of.Ends {
			never[i] = never[i] || name == f.Extern
		}
	}
	return never
}

// libraries returns the libraries of C that the packages of a program name, each once, in the order
// in which a linker wants them. One that reads archives takes from each what the files before it lack.
// So the libraries of a package stand before those of the packages that it imports, and one that
// several packages name stands where the last of them needs it.
func libraries(tree syntax.Tree, prog load.Program) []mir.Library {
	found := []mir.Library{}
	// The packages are in the order of their initialization, each after those that it imports.
	for p := len(prog.Packages) - 1; p >= 0; p-- {
		for _, d := range tree.Directives {
			if d.Name != "link" || prog.PackageOf(prog.File.Index(d.Span.Start)) != p {
				continue
			}
			names, spans := d.Words(prog.File)
			for i, name := range names {
				found = append(found, mir.Library{Name: name, Pkg: int32(p), Span: spans[i]})
			}
		}
	}
	once := []mir.Library{}
	for i, l := range found {
		again := false
		for _, later := range found[i+1:] {
			again = again || later.Name == l.Name
		}
		if !again {
			once = append(once, l)
		}
	}
	return once
}

// checked runs the passes on MIR that follow lowering.
func checked(program mir.Program) (mir.Program, []diag.Diagnostic) {
	// The functions that cb brings with it, and that are the same in every program, are followed once,
	// by its tests (TestWhatCbHoldsPassesBothNets).
	known := []bool{}
	if !followsAll {
		known = program.Known()
	}
	if found := mir.VerifyEachBut(program, known); len(found.Problems) > 0 {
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
	if found := own.CheckNew(program, known); len(found) > 0 {
		return mir.Program{}, found
	}
	// The frees are written into the program by what the checker found, and what was
	// written is checked again: a free that is missing, or one too many, is a mistake
	// of cb that must not reach a running program.
	program = drop.Elaborate(program)
	if problems := mir.VerifyBut(program, known); len(problems) > 0 {
		return mir.Program{}, mistake(problems)
	}
	if problems := mir.VerifyFreesBut(program, known); len(problems) > 0 {
		return mir.Program{}, mistake(problems)
	}
	if problems := mir.VerifyBorrowsBut(program, known); len(problems) > 0 {
		return mir.Program{}, mistake(problems)
	}
	return program, []diag.Diagnostic{}
}

// followsAll is set by a test: every function of the program is followed, and every function of the
// packages that cb holds is kept, whether the program uses it or not.
var followsAll = false

// eachOnDemand is set by a test: the packages that a program imports are read as those that come with cb.
var eachOnDemand = false

// readOnDemand reports whether the functions of a package are read, and compiled, only where the program reaches
// them (check.Package.OnDemand).
func readOnDemand(p load.Package) bool {
	return (p.Held || eachOnDemand && p.Name != "main") && !followsAll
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
		key := d.Code + " " + strconv.Itoa(d.Primary.Span.Start) + " " + strconv.Itoa(d.Primary.Span.End)
		if d.Code != diag.CopyHeldApart {
			key += " " + d.Message
		} else if name, _, ok := strings.Cut(d.Message, "` "); ok {
			// That one has a text for a type that is copied and one for a type that is moved, and both
			// begin with the variable: it is one mistake, and is said once.
			key += " " + name
		}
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
	d.Notes = append(d.Notes, foundBy(problems)...)
	return []diag.Diagnostic{d}
}

// foundBy returns the notes that say what the verifiers found, the first few of them.
func foundBy(problems []string) []string {
	const most = 5
	notes := []string{}
	for i, problem := range problems {
		if i == most {
			notes = append(notes, strconv.Itoa(len(problems)-most)+" more findings are left out here")
			break
		}
		notes = append(notes, "the verifier found: "+problem)
	}
	return notes
}

// Front runs the whole front end on one file and returns its LLVM IR.
func Front(file source.File) (string, []diag.Diagnostic) {
	program, diags := Middle(file)
	if len(diags) > 0 {
		return "", diags
	}
	last, problems := finished(program)
	if len(problems) > 0 {
		return "", mistake(problems)
	}
	return emit.Emit(cold.Apart(mir.NeverBack(last)), emit.Options{}), diags
}

// finished returns the program that code is generated for: the one that was checked, with counted
// values handed over where a copy of them would be made only to let the original go. The frees were
// changed by that, so what was changed is asked about again.
func finished(program mir.Program) (mir.Program, []string) {
	last, changed, by := spare.Counts(program)
	// What cb holds is changed in the same way in every program, and a test asks about that, but
	// for what depends on the functions that call each other here.
	same := program.Known()
	any := false
	for i, is := range changed {
		same[i] = !is || same[i] && !by[i] && !followsAll
		any = any || !same[i]
	}
	if !any {
		return last, []string{}
	}
	if problems := mir.VerifyBut(last, same); len(problems) > 0 {
		return last, problems
	}
	if problems := mir.VerifyFreesBut(last, same); len(problems) > 0 {
		return last, problems
	}
	return last, mir.VerifyBorrowsBut(last, same)
}

// countsKept returns the warning for what the verifiers found in the program after its counts were
// spared. The mistake is in cb, and the user's program is correct and is built, so it is no error.
func countsKept(problems []string) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.CountsKept,
		Warning:   true,
		Message:   "cb could not leave out the counts that this program does not need",
		Unlocated: true,
		Notes:     []string{"the program was built, in the form that cb had checked before. It does what it says, and may be slower than it could be"},
		Help:      []string{"nothing has to be changed in the program. Please report this as a defect in cb, with the program"},
	}
	d.Notes = append(d.Notes, foundBy(problems)...)
	return d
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
	for _, d := range diags {
		switch {
		case opts.JSON:
			b.WriteString(diag.JSONWith(file, d, digests) + "\n")
		case opts.Color:
			b.WriteString(diag.RenderColor(file, d) + "\n")
		default:
			b.WriteString(diag.Render(file, d) + "\n")
		}
	}
	if !opts.JSON {
		b.WriteString("cb: found " + counted(diags) + "\n")
	}
	return b.String()
}

// counted says how many errors, warnings and hints there are, and where the first error is explained, or the first of
// the others where there is no error.
func counted(diags []diag.Diagnostic) string {
	errors, warnings, hints, first := 0, 0, 0, diags[0]
	for _, d := range diags {
		if d.Hint {
			hints++
			continue
		}
		if d.Warning {
			warnings++
			continue
		}
		if errors == 0 {
			first = d
		}
		errors++
	}
	several := func(count int, word string) string {
		if count == 1 {
			return "1 " + word
		}
		return strconv.Itoa(count) + " " + word + "s"
	}
	text := several(errors, "error")
	switch {
	case errors == 0 && warnings == 0:
		text = several(hints, "hint")
	case errors == 0 && hints > 0:
		text = several(warnings, "warning") + " and " + several(hints, "hint")
	case errors == 0:
		text = several(warnings, "warning")
	case warnings > 0:
		text += " and " + several(warnings, "warning")
	}
	text += "; run `cb explain " + first.Code + "` to read more about "
	switch {
	case len(diags) == 1:
		return text + "it"
	case errors == 1:
		return text + "the error"
	case errors > 0 && warnings > 0:
		return text + "the first error"
	}
	return text + "the first"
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
	prog, found := load.LoadFrom(opts.Texts, targets, opts.Target, headerReader{opts: opts})
	program, file, diags := middle(prog, found, opts.Target, asProgram, asked{turns: opts.Turns, hints: opts.Hints})
	if opts.Hints != NoHints && !diag.Failed(diags) {
		diags = tried(opts, program, file, diags)
	}
	return program, file, diags
}

// Check runs every pass that Build runs before it generates code, and reports what they
// find as Build does. It writes no file, and looks for clang only where the program
// imports a header of C, which clang reads. It returns the text
// for standard error and whether the package is correct. A package that is not package
// main is checked as a library: it need not be a program.
func Check(opts Options) (string, bool) {
	_, file, diags := analyze(opts, false)
	return Report(file, diags, opts) + mendable(file, diags, opts), !diag.Failed(diags)
}

// Build compiles a program. It returns the text for standard error and whether the
// build succeeded.
func Build(opts Options) (string, bool) {
	_, file, diags := built(opts)
	return Report(file, diags, opts), !diag.Failed(diags)
}

// built compiles a program, and returns it with what there is to say of it.
func built(opts Options) (mir.Program, source.File, []diag.Diagnostic) {
	program, file, warnings := analyze(opts, true)
	if diag.Failed(warnings) {
		return program, file, warnings
	}
	if program.Library {
		// Only cb check marks a library, and nothing builds one: it has no main.
		return program, file, mistake([]string{"a library reached the emitter, which needs a function main"})
	}
	how := emit.Options{Sanitize: opts.Sanitize, Races: opts.Races, Target: opts.Target, Lines: traced(opts.Target) || opts.Debug, Whole: !opts.Optimize}
	last, problems := finished(program)
	if len(problems) > 0 {
		// The plain program has passed the same verifiers, so it is built in place of the other.
		last = program
		warnings = append(warnings, countsKept(problems))
	}
	apart := cold.Apart(mir.NeverBack(last))
	opts.Target = target.Or(opts.Target)
	opts.Target.Threads = emit.StartsGoroutines(apart)
	ir := emit.Emit(apart, how)

	output := opts.Output
	if output == "" {
		output = DefaultOutput(opts.Source)
		if opts.Target.WASI {
			output += ".wasm"
		}
	}
	if host.IsDirectory(output) {
		// Caught here because the linker's own message about it reads like a defect in cb.
		return program, file, []diag.Diagnostic{{
			Code:      diag.FileError,
			Message:   "cannot write the executable `" + output + "`",
			Unlocated: true,
			Notes:     []string{"a directory with that name is in the way"},
			Help:      []string{"name another output with the flag -o"},
		}}
	}
	if opts.EmitMIR {
		if err := host.WriteFile(output+".mir", mir.Text(program)); err != nil {
			return program, file, fileError("cannot write `"+output+".mir`", err)
		}
	}
	if opts.Manifest != "" && (len(program.CFiles) > 0 || opts.Target.Static) {
		why := "a static program is linked with a second file that cb makes, and with files that cb looks for on this machine"
		if len(program.CFiles) > 0 {
			why = "the program has C files, as `" + program.CFiles[0].Shown + "`, and clang is run several times for each"
		}
		return program, file, []diag.Diagnostic{{
			Code:      diag.FileError,
			Message:   "no single command builds this program, so `--manifest` has none to write",
			Unlocated: true,
			Notes:     []string{why},
			Help:      []string{"build it without `--manifest`"},
		}}
	}
	if opts.Manifest != "" {
		warnings = append(warnings, manifest(opts, ir, output, program.Libraries)...)
		return program, file, warnings
	}
	dir, err := host.MakeTempDir("cb-build-")
	if err != nil {
		return program, file, fileError("cannot create a directory for temporary files", err)
	}
	file, linked := link(opts, apart, file, how, ir, filepath.Join(dir, DefaultOutput(opts.Source)), output)
	if err := host.RemoveAll(dir); err != nil && !diag.Failed(linked) {
		linked = fileError("cannot remove the temporary directory `"+dir+"`", err)
	}
	warnings = append(warnings, linked...)
	return program, file, warnings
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

// irFlags returns the arguments for clang that only LLVM IR needs.
//
// With -O a pass of clang is left out, "PostRA Machine Sink". The copy of a register is
// moved by it to the block that reads the register, and in LLVM 22 and 23 a landing pad
// passes for such a block: the panic is left in a register there by the unwinder, which
// the pass takes for a value of the block before. The panic is then overwritten by the
// copy, and what is freed and raised again is something else (issue 224802 of
// llvm-project).
func irFlags(opts Options) []string {
	if opts.Optimize {
		return []string{"-Wno-override-module", "-mllvm", "-disable-postra-machine-sink"}
	}
	return []string{"-Wno-override-module"}
}

// clangFlags returns the arguments that clang is given whatever it makes, and those for
// the linker alone.
func clangFlags(opts Options) (both []string, linker []string, diags []diag.Diagnostic) {
	both, linker = []string{}, []string{}
	if opts.Target.WASI {
		sysroot, diags := toolchain.FindWASISysroot()
		if len(diags) > 0 {
			return []string{}, []string{}, diags
		}
		both = append(both, "--target="+sysroot.Triple, "--sysroot="+sysroot.Path)
	}
	if opts.Optimize {
		both = append(both, "-O2")
	}
	if opts.Sanitize {
		both = append(both, "-fsanitize=address")
	}
	if opts.Races != target.NoRaces {
		both = append(both, "-fsanitize=thread")
	}
	if opts.Target.Threads && opts.Target.System == "linux" && !opts.Target.Static {
		// Before glibc 2.34 the functions for threads were in a library of their own.
		linker = append(linker, "-pthread")
	}
	if opts.Target.WASI {
		// The stack first in memory, with the size it has on other systems, and
		// memory capped: a stack pointer that runs past the low end of the stack then
		// wraps to an address no memory reaches, and the module traps (see
		// target.Wasm32).
		linker = append(linker, "-Wl,--stack-first", "-Wl,-z,stack-size="+strconv.FormatInt(opts.Target.Stack, 10), "-Wl,--max-memory="+strconv.FormatInt(opts.Target.Memory, 10))
	}
	return both, linker, []diag.Diagnostic{}
}

// line returns the arguments for the linker behind those that clang is given whatever it makes. objects
// are the files of the program, and libraries what libraryFlags returns.
//
// A static program on Linux is linked with musl, and every file is named here, since clang would take
// those of glibc. The program can lie at any address, as the others can, and what an attacker knows of
// one run says nothing of the next.
func line(musl toolchain.Musl, linker []string, output string, objects []string, libraries []string) []string {
	if musl.Libraries == "" {
		return joined(linker, []string{"-o", output}, objects, libraries)
	}
	from := func(folder string, name string) string { return folder + string(filepath.Separator) + name }
	before := []string{"-static-pie", "-nostdlib", "-Wl,--eh-frame-hdr", "-o", output, from(musl.Libraries, "rcrt1.o"), from(musl.Libraries, "crti.o"), from(musl.Unwinder, "crtbeginS.o")}
	behind := []string{"-Wl,--start-group"}
	behind = append(behind, libraries...)
	behind = append(behind, from(musl.Libraries, "libc.a"), from(musl.Unwinder, "libgcc.a"), from(musl.Unwinder, "libgcc_eh.a"), "-Wl,--end-group", from(musl.Unwinder, "crtendS.o"), from(musl.Libraries, "crtn.o"))
	return joined(before, objects, behind)
}

// joined returns the arguments of several lists as one list.
func joined(lists ...[]string) []string {
	out := []string{}
	for _, list := range lists {
		out = append(out, list...)
	}
	return out
}

// oneStep returns the arguments with which clang builds an executable from the LLVM IR
// beside it, both and linker being what clangFlags returns.
func oneStep(opts Options, both []string, linker []string, output string, libraries []mir.Library) []string {
	return joined(irFlags(opts), both, line(toolchain.Musl{}, linker, output, []string{output + ".ll"}, libraryFlags(opts, libraries)))
}

// libraryFlags returns the arguments for the linker that name the libraries of C, which stand behind
// the object files. The math library comes last: on some targets LLVM turns an operation on floating
// point numbers into a call of it.
func libraryFlags(opts Options, libraries []mir.Library) []string {
	args := []string{}
	for _, folder := range opts.Folders {
		args = append(args, "-L"+folder)
	}
	for _, l := range libraries {
		args = append(args, "-l"+l.Name)
	}
	args = append(args, "-lm")
	return args
}

// manifest writes the LLVM IR beside the executable to be, and the clang command that
// builds the executable from it. Nothing compares the frames that this makes with what the
// checks of the stack leave for them: see measured.
func manifest(opts Options, ir string, output string, libraries []mir.Library) []diag.Diagnostic {
	llPath := output + ".ll"
	if err := host.WriteFile(llPath, ir); err != nil {
		return fileError("cannot write `"+llPath+"`", err)
	}
	both, linker, diags := clangFlags(opts)
	if len(diags) > 0 {
		return diags
	}
	args := oneStep(opts, both, linker, output, libraries)
	name, _ := toolchain.ClangName()
	if err := host.WriteFile(opts.Manifest, CommandLine(name, args)+"\n"); err != nil {
		return fileError("cannot write `"+opts.Manifest+"`", err)
	}
	return []diag.Diagnostic{}
}

// link has clang turn LLVM IR into the executable: into an object file first, unless one
// is kept that clang made of the same IR, and the object file into the executable.
// The program is emitted again, as how says, when clang made a frame that is larger than
// what the checks of the stack leave for it.
// temporary is the path of the files that go between, without an extension. A function
// of C that the program declares and the linker does not find is reported where the
// program declares it, and so is a warning of the linker, which is returned beside the program. file has the files of the program, and what is returned those that a message is shown
// against, C files among them.
func link(opts Options, program mir.Program, file source.File, how emit.Options, ir string, temporary string, output string) (source.File, []diag.Diagnostic) {
	if opts.EmitLL {
		// A copy for the user. clang reads one of its own, which nothing else can change
		// before it does.
		if err := host.WriteFile(output+".ll", ir); err != nil {
			return file, fileError("cannot write `"+output+".ll`", err)
		}
	}
	t, diags := findTools(opts)
	if len(diags) > 0 {
		return file, diags
	}
	clang, musl, both, linker := t.clang, t.musl, t.both, t.linker
	libraries, diags := librariesFor(opts, musl, program.Libraries)
	if len(diags) > 0 {
		return file, diags
	}
	program.CFiles = throughC(program, opts.Target)
	made, file, diags := compileC(opts, clang, musl, both, program, file, temporary)
	if len(diags) > 0 {
		return file, diags
	}
	objectPath := temporary + ".o"
	args := joined(irFlags(opts), both, []string{"-c"})
	if measured(opts) {
		args = append(args, "-fstack-usage")
	}
	how.Frames = map[string]int64{}
	again := func() []diag.Diagnostic {
		ir = emit.Emit(program, how)
		if opts.EmitLL {
			if err := host.WriteFile(output+".ll", ir); err != nil {
				return fileError("cannot write `"+output+".ll`", err)
			}
		}
		return []diag.Diagnostic{}
	}
	if neverReturning(program, made) {
		if diags := again(); len(diags) > 0 {
			return file, diags
		}
	}
	for round, done := 1, false; !done; round++ {
		frames, diags := compile(opts, clang, args, ir, temporary, output, program)
		if len(diags) > 0 {
			return file, diags
		}
		done = true
		if measured(opts) {
			larger, wrong := emit.Larger(ir, frames, how)
			if round < mostRounds {
				for name, size := range larger {
					how.Frames[name] = size
					done = false
				}
			}
			if mode, _ := host.Getenv("CB_FRAMES"); done && wrong != "" && mode == "strict" {
				return file, mistake([]string{"a frame does not fit what the checks of the stack leave for it: " + wrong})
			}
		}
		if !done {
			if diags := again(); len(diags) > 0 {
				return file, diags
			}
		}
	}

	if len(made) > 0 || len(namedForC(program)) > 0 {
		object, err := host.ReadFile(objectPath)
		if err != nil {
			return file, fileError("cannot read `"+objectPath+"`", err)
		}
		own := namesOf(object)
		file, diags = disagreements(program, file, ir, own, made, opts.Target, reserved(opts, clang, musl, program, made, own.asks))
		if len(diags) > 0 {
			return file, diags
		}
	}
	objects := []string{objectPath}
	for _, c := range made {
		objects = append(objects, c.path)
	}
	if musl.Libraries != "" {
		if _, diags := compile(opts, clang, args, rtir.StaticText(opts.Target), temporary+".static", output, program); len(diags) > 0 {
			return file, diags
		}
		objects = append(objects, temporary+".static.o")
	}
	if opts.Debug && !traced(opts.Target) {
		objects, diags = besides(output, objects)
		if len(diags) > 0 {
			return file, diags
		}
	}
	args = joined(both, line(musl, linker, output, objects, libraries))
	out, err := host.Run(clang.Path, args)
	if err != nil || out.Code != 0 {
		if missing := missingForWASI(opts, clang); len(missing) > 0 {
			return file, missing
		}
		if file, kept := keptFrom(file, made, out.Stderr); len(kept) > 0 {
			return file, kept
		}
		if missing := noLibrary(opts, clang, both, program, out.Stderr); len(missing) > 0 {
			return file, missing
		}
		if missing := notFound(program, made, out.Stderr, opts.Target); len(missing) > 0 {
			return file, missing
		}
		if file, missing := neededByC(program, file, made, out.Stderr, opts.Target); len(missing) > 0 {
			return file, missing
		}
		return file, clangFailed(opts, clang, args, out, err, output, program)
	}
	// The linker of WebAssembly links a call that cannot work, and says so in a
	// warning. That is an error of the program, and no module is left behind.
	if wrong := mismatched(program, out.Stderr, opts.Target); len(wrong) > 0 {
		if err := host.RemoveAll(output); err != nil {
			return file, fileError("cannot remove `"+output+"`", err)
		}
		return file, wrong
	}
	return file, warned(program, out.Stderr)
}

// tools is what a program is built with.
type tools struct {
	clang  toolchain.Clang
	musl   toolchain.Musl
	both   []string // the arguments of every run of clang
	linker []string // and those of the one that links, besides
}

// findTools looks for clang, and for the C library of a static program.
func findTools(opts Options) (tools, []diag.Diagnostic) {
	both, linker, diags := clangFlags(opts)
	if len(diags) > 0 {
		return tools{}, diags
	}
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		return tools{}, diags
	}
	musl := toolchain.Musl{}
	if opts.Target.Musl() {
		musl, diags = toolchain.FindMusl(clang, opts.Target.Processor)
		if len(diags) > 0 {
			return tools{}, diags
		}
		if musl.Own {
			linker = append(linker, "-static-pie")
		} else {
			both = append(both, "--target="+musl.Triple)
		}
	}
	return tools{clang: clang, musl: musl, both: both, linker: linker}, diags
}

// mostRounds is how often a program is emitted and compiled at the most. The sizes only
// grow, and as a rule they are right at the second time. A frame that has more than its
// share after the last meets the guard below the stack at the worst, and no other memory: the
// program is right, and only the report of its overflow may be lost. The tests of cb have the
// build fail there, with CB_FRAMES=strict.
const mostRounds = 4

// measured reports whether the frames of a program are compared with what was counted for
// them. The stack of WebAssembly has no limit to compare with. The address sanitizer makes
// its frames in a way that clang reports no size for. With any sanitizer there is room for larger
// ones; one that takes more still is reported by the sanitizer itself, which finds the guard.
func measured(opts Options) bool {
	return !opts.Target.WASI && !opts.Sanitize && opts.Races == target.NoRaces
}

// compile writes the object file that clang makes of LLVM IR with the given arguments, and
// returns what clang reports of the frames, when it was asked for that.
// An object that is kept for the same IR and the same arguments is taken as it is, and
// one that clang made without a word is kept. temporary is the path of the files, without
// an extension, output is the executable to be, and libraries are those that it is linked with: a
// message names them.
func compile(opts Options, clang toolchain.Clang, args []string, ir string, temporary string, output string, program mir.Program) (string, []diag.Diagnostic) {
	llPath, objectPath := temporary+".ll", temporary+".o"
	kept, diags := keptObjects()
	if len(diags) > 0 {
		return "", diags
	}
	// With AddressSanitizer an object holds the path of the file its IR came from, which
	// is another one in every build.
	key := ""
	if kept.dir != "" && !opts.Sanitize {
		if found, known := objectKey(clang, args, ir); known {
			key = found
		}
	}
	if key == "" {
		kept = objects{}
	}
	if whole, found := kept.find(key); found {
		frames, object := unpacked(whole)
		if err := host.WriteFile(objectPath, object); err != nil {
			return "", fileError("cannot write `"+objectPath+"`", err)
		}
		return frames, []diag.Diagnostic{}
	}
	if err := host.WriteFile(llPath, ir); err != nil {
		return "", fileError("cannot write `"+llPath+"`", err)
	}
	args = joined(args, []string{"-o", objectPath, llPath})
	out, err := host.Run(clang.Path, args)
	if err != nil || out.Code != 0 {
		if missing := missingForWASI(opts, clang); len(missing) > 0 {
			return "", missing
		}
		return "", clangFailed(opts, clang, args, out, err, output, program)
	}
	if lost := dropped(out.Stderr); lost != "" {
		return "", mistake([]string{"clang left the debug line information out: " + lost})
	}
	// The sizes are a second look at what was counted: without them the program is right too.
	// An object that came without them is not kept, or no later build would look again.
	frames, whole := "", true
	if measured(opts) {
		frames, err = host.ReadFile(temporary + ".su")
		whole = err == nil
	}
	if out.Stderr == "" && whole {
		if object, err := host.ReadFile(objectPath); err == nil {
			kept.keep(key, packed(frames, object), maxObjects)
		}
	}
	return frames, []diag.Diagnostic{}
}

// missingForWASI says which part of the toolchain for WebAssembly is missing, in words of
// its own and with its package, after clang failed on a module.
func missingForWASI(opts Options, clang toolchain.Clang) []diag.Diagnostic {
	if !opts.Target.WASI {
		return []diag.Diagnostic{}
	}
	sysroot, diags := toolchain.FindWASISysroot()
	if len(diags) > 0 {
		return diags
	}
	return toolchain.WASIProblem(clang, sysroot.Triple)
}

// clangFailed returns the diagnostic for a run of clang that failed for a reason that is
// not in the program. err is set when clang did not start.
func clangFailed(opts Options, clang toolchain.Clang, args []string, out host.Output, err error, output string, program mir.Program) []diag.Diagnostic {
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
	if both, linker, diags := clangFlags(opts); opts.EmitLL && len(diags) == 0 {
		kept := "the LLVM IR is kept in `" + output + ".ll`"
		if len(program.CFiles) == 0 && !opts.Target.Musl() {
			// One command builds the program from it.
			kept += "; to build from it by hand, run: " + CommandLine(clang.Path, oneStep(opts, both, linker, output, program.Libraries))
		}
		d.Help = append(d.Help, kept)
	}
	if !opts.EmitLL {
		d.Help = append(d.Help, "build again with `cb build --emit-ll` to keep the LLVM IR that clang was given")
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
	opts.EmitLL = false
	opts.Manifest = ""
	stderr, ok := Build(opts)
	if !ok {
		if err := host.RemoveAll(dir); err != nil {
			stderr += "cb run: cannot remove the temporary directory " + dir + ": " + err.Error() + "\n"
		}
		return 1, stderr
	}
	if stderr != "" {
		// A warning stands before what the program writes.
		host.Stderr(stderr)
		stderr = ""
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
