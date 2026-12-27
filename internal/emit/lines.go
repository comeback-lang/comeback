package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/source"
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
}

// The first nodes of every module.
const (
	unitNode      = "!0"
	signatureNode = "!1"
)

// begin makes the nodes that every module has.
func (e *emitter) begin(file string) {
	e.lines = lines{wanted: e.opts.Lines, nodes: []string{}, files: map[string]string{}, places: map[string]string{}}
	if !e.lines.wanted {
		return
	}
	e.node("distinct !DICompileUnit(language: DW_LANG_C99, file: !3, producer: \"cb\", isOptimized: false, runtimeVersion: 0, emissionKind: FullDebug)")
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

// enter starts the function being emitted.
func (e *emitter) enter() {
	if !e.lines.wanted {
		return
	}
	_, line, _ := e.p.File.Where(e.f.Span.Start)
	name := e.shownName()
	if e.f.Made {
		name = written(e.f)
	}
	e.lines.scope = e.subprogram(name, e.fileName(e.f.Span.Start), line, e.f.Made)
	e.lines.places = map[string]string{}
	e.at(e.f.Span)
}

// at has the instructions that follow belong to a place of the program. A statement that
// the compiler made has none, which line 0 says.
func (e *emitter) at(span source.Span) {
	if !e.lines.wanted || e.hidden {
		return
	}
	line, column := 0, 0
	if span.Start >= 0 && span.End > span.Start {
		_, line, column = e.p.File.Where(span.Start)
	}
	e.lines.here = e.place(line, column, e.lines.scope)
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
	if !e.lines.wanted || e.hidden {
		return ""
	}
	return e.lines.here
}

// entered returns what the definition of the function being emitted has for its
// subprogram.
func (e *emitter) entered() string {
	if !e.lines.wanted || e.hidden {
		return ""
	}
	return " !dbg " + e.lines.scope
}

// locate gives every function of the finished module that has no subprogram one, and its
// calls a location, and adds the nodes.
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
			inside, here = !strings.Contains(line, " !dbg !"), ""
			if inside {
				name, file, at := definedName(line), made, 0
				if (name == e.entryName()[1:] || name == "cb.main") && int(e.p.Main) < len(e.p.Funcs) {
					// What calls the function main of the program stands beside it: a
					// debugger shows it as the last frame.
					file = e.mainFile()
					_, at, _ = e.p.File.Where(e.p.Funcs[e.p.Main].Span.Start)
				}
				scope := e.subprogram(name, file, at, true)
				here = ", !dbg " + e.node("!DILocation(line: "+strconv.Itoa(at)+", scope: "+scope+")")
				line = strings.TrimSuffix(line, " {") + " !dbg " + scope + " {"
			}
		case line == "}":
			inside = false
		case inside && isCall(line):
			line += here
		}
		b.WriteString(line + "\n")
	}
	versions := e.node("!{i32 2, !\"Debug Info Version\", i32 3}")
	b.WriteString("\n!llvm.dbg.cu = !{" + unitNode + "}\n!llvm.module.flags = !{" + versions + "}\n")
	return b.String() + e.nodes()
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
