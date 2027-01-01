package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Debug line information: what a debugger, a profiler and `addr2line` turn an address of
// the program into a line with. The report of a panic needs none of it (see unwind.go).
//
// LLVM drops all of it, and clang still succeeds, when one call in a function that has a
// subprogram has no location, or when a function without a subprogram ends up between two
// that have one once calls are inlined. So every function of the module has a subprogram,
// the support routines and the functions that the compiler makes too, and every call a
// location. The build takes a remark of clang about it as a mistake of cb.
//
// The instructions of a function of the program get the line of the statement they come
// from as they are written: see located. Everything else gets a subprogram that is marked as
// made, and calls at line 0, which says that no line stands for them, in one pass over the
// finished module: see locate.
//
// Files are named as a panic names them, below the root of their module, and the folder of
// the build is written as `.`: no folder of the machine is in the program.

// lines holds the debug information of the module.
type lines struct {
	wanted bool
	nodes  []string          // the metadata nodes, by number
	files  map[string]string // the node of each file, by name
	places map[string]string // the node of each place of the function being emitted
	scope  string            // the node of that function, or "" for one without a place
	here   string            // what the instructions being written end with

	// What describe.go writes.
	scopes     scopes                // the blocks of that function
	types      map[types.Type]string // the node of each type
	references map[types.Type]string // and that of a place of it
	table      string                // that of a method table
	globals    []string              // those of the package variables
}

// The first nodes of every module.
const (
	unitNode      = "!0"
	signatureNode = "!1"
)

// begin makes the nodes that every module has.
func (e *emitter) begin(file string) {
	e.lines = lines{wanted: e.opts.Lines, nodes: []string{}, files: map[string]string{}, places: map[string]string{}, types: map[types.Type]string{}, references: map[types.Type]string{}, globals: []string{}}
	if !e.lines.wanted {
		return
	}
	e.node("distinct !DICompileUnit(language: DW_LANG_C99, file: !3, producer: \"cb\", isOptimized: false, runtimeVersion: 0, emissionKind: FullDebug, splitDebugInlining: false, nameTableKind: None)")
	e.node("!DISubroutineType(types: !2)")
	e.node("!{null}")
	e.fileNode(file)
}

// node adds a metadata node and returns its name.
func (e *emitter) node(text string) string {
	e.lines.nodes = append(e.lines.nodes, text)
	return "!" + strconv.Itoa(len(e.lines.nodes)-1)
}

// fileNode returns the node of a file.
func (e *emitter) fileNode(name string) string {
	if at, ok := e.lines.files[name]; ok {
		return at
	}
	at := e.node("!DIFile(filename: " + llvmir.String(name) + ", directory: \".\")")
	e.lines.files[name] = at
	return at
}

// subprogram returns the node of a function. made is set for one that the program did not
// write.
func (e *emitter) subprogram(name string, file string, line int, made bool) string {
	flags := ""
	if made {
		flags = ", flags: DIFlagArtificial"
	}
	at, number := e.fileNode(file), strconv.Itoa(line)
	return e.node("distinct !DISubprogram(name: " + llvmir.String(name) + ", scope: " + at + ", file: " + at + ", line: " + number + ", type: " + signatureNode + ", scopeLine: " + number + flags + ", spFlags: DISPFlagLocalToUnit | DISPFlagDefinition, unit: " + unitNode + ")")
}

// unplaced reports whether the function being emitted belongs to no place of the program. That is so for what cb makes on
// the way, and for a function of C: the function that only calls it is put where the program calls that, and its
// instructions then have the place of that call.
func (e *emitter) unplaced() bool {
	return !e.lines.wanted || e.hidden || e.f.Extern != ""
}

// enter starts the function being emitted.
func (e *emitter) enter() {
	if e.unplaced() {
		return
	}
	_, line, _ := e.p.File.Where(e.f.Span.Start)
	name := e.shownName()
	if e.f.Made {
		name = written(e.f)
	}
	e.lines.scope = e.subprogram(name, e.fileName(e.f.Span.Start), line, e.f.Made)
	e.lines.places = map[string]string{}
	e.lines.scopes = e.scoped()
	e.at(e.f.Span)
}

// at has the instructions that follow belong to a place of the program. A statement that
// the compiler made has none, which line 0 says.
func (e *emitter) at(span source.Span) {
	if e.unplaced() {
		return
	}
	line, column, scope := 0, 0, e.lines.scope
	if span.Start >= 0 && span.End > span.Start {
		_, line, column = e.stands(span.Start)
		scope = e.scopeNode(e.lines.scopes.scopeAt(span.Start))
	}
	e.lines.here = e.place(line, column, scope)
}

// stands returns where a position stands: the file, the line, and the column, which is 0 where LLVM has no room for it.
func (e *emitter) stands(position int) (string, int, int) {
	file, line, column := e.p.File.Where(position)
	if column > 1<<16-1 {
		column = 0
	}
	return file, line, column
}

// place returns what an instruction of a function ends with to stand at a place.
func (e *emitter) place(line int, column int, scope string) string {
	key := strconv.Itoa(line) + ":" + strconv.Itoa(column)
	if at, ok := e.lines.places[key]; ok {
		return at
	}
	text := ", !dbg " + e.node("!DILocation(line: "+strconv.Itoa(line)+", column: "+strconv.Itoa(column)+", scope: "+scope+")")
	e.lines.places[key] = text
	return text
}

// located returns what the instruction being written ends with.
func (e *emitter) located() string {
	if e.unplaced() {
		return ""
	}
	return e.lines.here
}

// entered returns what the definition of the function being emitted has for its
// subprogram.
func (e *emitter) entered() string {
	if e.unplaced() {
		return ""
	}
	return " !dbg " + e.lines.scope
}

// enteredFirst returns what the definition of the part of a function that asks for the room of the other part has for its
// subprogram, and what its calls end with. It has the line of the function, since a debugger steps into no function
// without one. Its name ends in asksRoom, by which the plug in of `cb debug` knows it, and goes on into the other part.
func (e *emitter) enteredFirst() (string, string) {
	if e.unplaced() {
		return "", ""
	}
	_, line, column := e.stands(e.f.Span.Start)
	scope := e.subprogram(e.shownName()+asksRoom, e.fileName(e.f.Span.Start), line, true)
	return " !dbg " + scope, ", !dbg " + e.node("!DILocation(line: "+strconv.Itoa(line)+", column: "+strconv.Itoa(column)+", scope: "+scope+")")
}

// asksRoom ends the name that debug information has for such a part.
const asksRoom = "$room"

// locate gives every function of the finished module that has no subprogram one, and its
// calls a location, and adds the nodes. One that is put into each place that calls it needs none.
func (e *emitter) locate(module string) string {
	if !e.lines.wanted {
		return module + e.nodes()
	}
	const made = "cb:made" // the file of what no file holds
	var b strings.Builder
	inside, here := false, ""
	for _, line := range strings.Split(strings.TrimRight(module, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "define ") && strings.HasSuffix(line, " {"):
			inside, here = !strings.Contains(line, " !dbg !") && !strings.Contains(line, " alwaysinline"), ""
			if inside {
				scope := e.subprogram(definedName(line), made, 0, true)
				here = ", !dbg " + e.node("!DILocation(line: 0, scope: "+scope+")")
				line = strings.TrimSuffix(line, " {") + " !dbg " + scope + " {"
			}
		case line == "}":
			inside = false
		case inside && isCall(line):
			line += here
		}
		b.WriteString(line + "\n")
	}
	e.complete()
	versions := e.node("!{i32 2, !\"Debug Info Version\", i32 3}")
	b.WriteString("\n!llvm.dbg.cu = !{" + unitNode + "}\n!llvm.module.flags = !{" + versions + "}\n")
	return b.String() + e.nodes()
}

// complete adds to the node of the program the package variables, the types of the values that an interface
// value may hold, and that of the storage of the scheduler: no variable may have such a type, and a debugger
// looks it up by its name.
func (e *emitter) complete() {
	for _, t := range e.typeList {
		e.typeNode(t)
	}
	kept := []string{}
	for _, t := range e.typeList {
		kept = append(kept, e.lines.types[t])
	}
	if schedule := e.schedule(); schedule != "" {
		kept = append(kept, schedule)
	}
	more := ""
	if len(kept) > 0 {
		more += ", retainedTypes: " + e.node("!{"+strings.Join(kept, ", ")+"}")
	}
	if len(e.lines.globals) > 0 {
		more += ", globals: " + e.node("!{"+strings.Join(e.lines.globals, ", ")+"}")
	}
	e.lines.nodes[0] = strings.TrimSuffix(e.lines.nodes[0], ")") + more + ")"
}

// nodes returns the lines that define the metadata nodes. A module without debug information has one
// where a branch is hardly ever taken.
func (e *emitter) nodes() string {
	var b strings.Builder
	for i, text := range e.lines.nodes {
		b.WriteString("!" + strconv.Itoa(i) + " = " + text + "\n")
	}
	return b.String()
}

// definedName returns the name of the function that a line of IR defines.
func definedName(line string) string {
	_, after, _ := strings.Cut(line, "@")
	if strings.HasPrefix(after, "\"") {
		name, _, _ := strings.Cut(after[1:], "\"")
		return name
	}
	name, _, _ := strings.Cut(after, "(")
	return name
}

// isCall reports whether a line of IR is a call.
func isCall(line string) bool {
	text := strings.TrimSpace(line)
	if strings.HasPrefix(text, "%") {
		_, after, found := strings.Cut(text, " = ")
		if !found {
			return false
		}
		text = after
	}
	for _, word := range []string{"call ", "tail call ", "invoke "} {
		if strings.HasPrefix(text, word) {
			return true
		}
	}
	return false
}
