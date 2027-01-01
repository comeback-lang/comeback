package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// The stack check.
//
// A program runs on a stack of its own, which has a fixed size, lies at an address that is
// a multiple of that size, and holds at its top the lowest address that a frame may start
// at: the limit. So a function finds the limit from the stack pointer alone. The stack of
// every goroutine is laid out so. A function
// that is entered below the limit ends the program with a trace. Under the limit there is
// room for the frame of the function that asked, for the small functions that do not ask,
// for the functions of C, and for the unwinder that makes the trace; and under the room
// there is a guard, which no address in it can be read or written through. Every frame
// touches its pages on the way down, so a frame that the room does not hold meets the
// guard and never other memory.
//
// Which functions ask is read from the finished text of the module, since the support
// routines and the functions that the emitter makes are deep or not in the same way as those
// of the program. A function does not ask when every call below it is of a function the module
// knows, none of them comes back to it, and their frames together are small. What a function
// of C needs is in the room; one that the program declared counts as unknown.

// smallFrames is the most that a function without a check and everything it calls may take,
// in bytes, as far as the text of the module tells.
const smallFrames = 4 << 10

// smallPass is the most that a function which passes a call on may take without a check, in
// bytes. Up to seven of them follow each other: a deferred call of a method value that borrows
// what it calls the method on, through an interface value, has two for the statement, two for
// the variable that holds the function value, two for the method value, and one of the method
// table.
const smallPass = 512

// passesInARow is the most functions that call each other by name and leave the question to
// what they call.
const passesInARow = 7

// frameBase is what is counted for a frame beside its slots: the return address, the
// registers that are saved, and what is kept across a call.
const frameBase = 96

// A framed is a function of the module as the search for the deep ones sees it.
type framed struct {
	name    string
	size    int64    // the slots of its frame, in bytes
	calls   []string // the functions of the module and of C that it calls, by name
	unknown bool     // it calls through a pointer
	inlined bool     // it is always a part of its caller, and never asks itself
	passes  bool     // it is there to pass a call on: cb made it for that, or it is a support routine
}

// passesOn reports whether cb made a function to pass a call on to one of the program, given
// its name and what follows its parameters: from a method table, from a function value, and
// for a deferred call. The function that it calls asks when it is deep, so it does not ask
// itself while it takes little: the report of an overflow then names the function of the
// program. One that holds a large receiver or result takes more than smallPass, and asks.
// The first part of a function in two parts is one of them, and has asked for the second.
func passesOn(name string, after string) bool {
	return strings.HasPrefix(name, thunkPrefix) || strings.HasSuffix(name, "$lent") || strings.HasSuffix(name, "$owned") || strings.HasSuffix(name, "$run") || strings.Contains(after, passing)
}

// passing marks one that has a name which a function of the program can have too. LLVM knows
// no such attribute, and leaves it alone.
const passing = ` "cb-passes-on"`

// askable marks a function of the program in one that starts goroutines: its check answers when the
// goroutine is asked to give its turn away. LLVM leaves this one alone as well.
const askable = ` "cb-askable"`

// mayBeAsked returns the mark of the function being emitted, or nothing where it is never asked. The
// functions of the package `runtime` are not, since they may hold a lock, and neither is what cb
// made by itself: it is put into the loops of the program, which would be slower for it.
func (e *emitter) mayBeAsked() string {
	if !e.on.Threads || e.hidden || e.f.Made || e.f.NoPreempt || e.f.Pkg == e.flight.held {
		return ""
	}
	return askable
}

// thunkPrefix starts the name of a function in a method table.
const thunkPrefix = "cb.thunk."

// readFrames reads the functions that a text defines.
func readFrames(text string, into []framed) []framed {
	at := -1
	oneOf := []string{}
	for _, line := range strings.Split(text, "\n") {
		if names, ok := strings.CutPrefix(line, callsOneOf); ok {
			oneOf = namesIn(names)
			continue
		}
		switch {
		case strings.HasPrefix(line, "define "):
			_, after, _ := strings.Cut(line, ")")
			name := definedName(line)
			into = append(into, framed{name: name, size: frameBase, calls: []string{}, inlined: strings.Contains(after, " alwaysinline"), passes: passesOn(name, after)})
			at = len(into) - 1
		case line == "}":
			at = -1
		case at < 0 || !strings.HasPrefix(line, "  "):
		case strings.Contains(line, " = alloca "):
			_, what, _ := strings.Cut(line, " = alloca ")
			size, _ := irSize(what)
			into[at].size += size
		case isCall(line):
			name, known := calledName(line)
			switch {
			case !known && len(oneOf) > 0:
				into[at].calls = append(into[at].calls, oneOf...)
			case !known:
				into[at].unknown = true
			case name != "":
				into[at].calls = append(into[at].calls, name)
			}
		}
		oneOf = []string{}
	}
	return into
}

// callsOneOf starts the line before a call through a pointer which can only be to one of the
// functions that the line names: a function knows what it puts off itself. Without it every
// function with a deferred call would ask, and a check in a small function that a loop calls
// keeps LLVM from working on the whole loop.
const callsOneOf = "  ; calls one of "

// namesIn returns the functions that a text names, one after the other.
func namesIn(text string) []string {
	names := []string{}
	for i := 0; i < len(text); i++ {
		if text[i] == '@' {
			end := nameEnd(text, i)
			names = append(names, strings.Trim(text[i+1:end], "\""))
			i = end - 1
		}
	}
	return names
}

// nameEnd returns where the name of a function or a value ends that starts at a place of a
// line of IR, with its `@` or `%`.
func nameEnd(line string, start int) int {
	end := start + 1
	if end < len(line) && line[end] == '"' {
		end++
		for end < len(line) && line[end] != '"' {
			end++
		}
		return min(end+1, len(line))
	}
	for end < len(line) && (line[end] == '.' || line[end] == '_' || line[end] == '$' || line[end] == '-' || line[end] >= '0' && line[end] <= '9' || line[end] >= 'a' && line[end] <= 'z' || line[end] >= 'A' && line[end] <= 'Z') {
		end++
	}
	return end
}

// calledName returns the function that a line of IR calls. It is unknown where the line calls
// through a pointer, and has no name where it is a piece of assembly.
func calledName(line string) (string, bool) {
	for i := 0; i < len(line); i++ {
		if line[i] != '@' && line[i] != '%' {
			if strings.HasPrefix(line[i:], " asm ") {
				return "", true
			}
			continue
		}
		end := nameEnd(line, i)
		if end < len(line) && line[end] == '(' {
			if line[i] == '%' {
				return "", false
			}
			return strings.Trim(line[i+1:end], "\""), true
		}
		i = end - 1
	}
	return "", false
}

// irSize returns the bytes that a value of the LLVM type at the start of a text takes, or a
// little more, and what follows the type. Every part counts as a multiple of eight bytes,
// but for the elements of an array of small numbers.
func irSize(text string) (int64, string) {
	text = strings.TrimLeft(text, " ")
	switch {
	case strings.HasPrefix(text, "["):
		number, rest, _ := strings.Cut(text[1:], " x ")
		n, _ := strconv.ParseInt(strings.TrimSpace(number), 10, 64)
		size, after := irSize(rest)
		if bits, ok := smallNumber(rest); ok {
			size = bits / 8
		}
		after = strings.TrimPrefix(strings.TrimLeft(after, " "), "]")
		if size > 0 && n > (1<<62)/size {
			return 1 << 62, after
		}
		return (n*size + 7) / 8 * 8, after
	case strings.HasPrefix(text, "{"), strings.HasPrefix(text, "<{"):
		total := int64(0)
		rest := strings.TrimLeft(strings.TrimLeft(text, "<{"), " ")
		for rest != "" && rest[0] != '}' {
			size, after := irSize(rest)
			if total > (1<<62)-size {
				size = 0
			}
			total += size
			rest = strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(after, " "), ","), " ")
		}
		return total, strings.TrimPrefix(strings.TrimPrefix(rest, "}"), ">")
	}
	end := 0
	for end < len(text) && text[end] != ',' && text[end] != ' ' && text[end] != ']' && text[end] != '}' {
		end++
	}
	return 8, text[end:]
}

// smallNumber returns the bits of the integer type at the start of a text, where that has
// fewer than 64.
func smallNumber(text string) (int64, bool) {
	if !strings.HasPrefix(text, "i") {
		return 0, false
	}
	end := 1
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	bits, err := strconv.ParseInt(text[1:end], 10, 64)
	return bits, err == nil && bits >= 8 && bits < 64
}

// deep returns the functions, by name, that ask whether the stack has room for them, and those
// that are as deep and leave the question to what they call, since they only pass a call on and
// take little. known says of a function that the module only declares that the room holds what
// it needs. The routines of the stack itself never ask: they run below the limit, or on the
// stack of the system.
func deep(functions []framed, known func(name string) bool) (asks map[string]bool, leaves map[string]bool) {
	at := map[string]int{}
	for i, f := range functions {
		at[f.name] = i
	}
	// below is what a function and all it calls take, and -1 for one that is deep. The
	// functions of a cycle of calls are deep, and so is whoever calls one. A search in
	// depth finds the cycles: a function that is left with a lower number than its own
	// belongs to one.
	n := len(functions)
	below, order, low, open := make([]int64, n), make([]int, n), make([]int, n), make([]bool, n)
	// The way that led to a function, with the call each is at, and the functions whose cycle
	// is not known yet. Each function is on either at most once.
	way, call, held := make([]int, n), make([]int, n), make([]int, n)
	next, deepest, holds := 1, 0, 0
	for start := range functions {
		if order[start] != 0 {
			continue
		}
		way[0], deepest = start, 1
		for deepest > 0 {
			i := way[deepest-1]
			f := functions[i]
			if order[i] == 0 {
				order[i], low[i], open[i] = next, next, true
				next++
				held[holds] = i
				holds++
				if f.unknown {
					below[i] = -1
				}
			}
			entered := false
			for !entered && call[i] < len(f.calls) {
				name := f.calls[call[i]]
				j, ours := at[name]
				switch {
				case !ours:
					if !known(name) {
						below[i] = -1
					}
				case order[j] == 0:
					way[deepest] = j
					deepest++
					entered = true
					continue // the call is counted once j is known
				case open[j]:
					// A call that comes back: j is on the way that led here, or in a
					// cycle with one that is.
					below[i] = -1
					if order[j] < low[i] {
						low[i] = order[j]
					}
				default:
					below[i] = deeper(below[i], below[j])
				}
				call[i]++
			}
			if entered {
				continue
			}
			if below[i] >= 0 {
				below[i] += f.size
				if below[i] > smallFrames {
					below[i] = -1
				}
			}
			if low[i] == order[i] {
				// Those that are held above i are in a cycle with it.
				alone := held[holds-1] == i
				for found := false; !found; {
					holds--
					j := held[holds]
					open[j] = false
					if !alone {
						below[j] = -1
					}
					found = j == i
				}
			}
			deepest--
			if deepest > 0 {
				up := way[deepest-1]
				call[up]++
				if low[i] < low[up] {
					low[up] = low[i]
				}
				if open[i] {
					below[up] = -1
				} else {
					below[up] = deeper(below[up], below[i])
				}
			}
		}
	}
	asks, leaves = map[string]bool{}, map[string]bool{}
	passes := make([]bool, n)
	for i, f := range functions {
		passes[i] = below[i] < 0 && !f.inlined && f.passes && f.size <= smallPass && !strings.HasPrefix(f.name, "cb.stack.")
	}
	rows := passRows(functions, at, passes)
	for i, f := range functions {
		switch {
		case below[i] >= 0 || f.inlined || strings.HasPrefix(f.name, "cb.stack."):
		case passes[i] && rows[i] <= passesInARow:
			leaves[f.name] = true
		default:
			asks[f.name] = true
		}
	}
	return asks, leaves
}

// passRows returns for each function that would leave the question to what it calls how many of
// them follow each other from it on, itself included. The number of one that is in a cycle of
// them, or leads to one, is larger than passesInARow: without a function that asks, such a
// cycle would never be stopped.
func passRows(functions []framed, at map[string]int, passes []bool) []int {
	rows := make([]int, len(functions))
	for range passesInARow + 1 {
		longer := make([]int, len(functions))
		for i, f := range functions {
			if !passes[i] {
				continue
			}
			longer[i] = 1
			for _, name := range f.calls {
				if j, ours := at[name]; ours && passes[j] && rows[j] >= longer[i] {
					longer[i] = rows[j] + 1
				}
			}
		}
		rows = longer
	}
	return rows
}

// deeper returns the larger of two needs, where -1 is the largest there is.
func deeper(a int64, b int64) int64 {
	if a < 0 || b < 0 {
		return -1
	}
	if a > b {
		return a
	}
	return b
}

// roomy reports whether the room under the limit holds what a function that the module does
// not define needs: those of LLVM, those of C that the support routines call, and what the
// package `runtime` asks the unwinder for each frame. The one that starts a panic is not
// among them, so a function that raises one asks first.
func (e *emitter) roomy(name string) bool {
	if strings.HasPrefix(name, "llvm.") {
		return true
	}
	switch name {
	case "_Unwind_GetIP", "_Unwind_GetRegionStart", "_Unwind_GetCFA", "_Unwind_GetLanguageSpecificData", "_Unwind_SetGR", "_Unwind_SetIP", "_Unwind_Resume", "exit", "_exit", "free":
		return true
	}
	_, ok := e.ofC[name]
	return ok
}

// deepOf returns the functions of the module that ask, and those that leave the question to
// what they call, given all of its text. A function that C calls always asks: nobody knows how
// much of the room under the limit the functions of C have taken that wait below it. The one at the
// border, which calls it, never does: until it has seen whose stack it runs on there is no limit to compare with.
func (e *emitter) deepOf(groups []rtir.Group, functions []string, finders []string, others []string) (asks map[string]bool, leaves map[string]bool) {
	all := []framed{}
	for _, g := range groups {
		all = readFrames(g.Text, all)
	}
	// A support routine takes little, and what is deep below it is a function that cb made for
	// a type of the program or one of the package runtime, which ask. A report can name the
	// type, and not the routine. No cycle is of support routines alone: the function that an
	// interface value or a map has for what it holds is of a type.
	for i := range all {
		all[i].passes = true
	}
	for _, list := range [][]string{functions, e.made, finders, others} {
		for _, text := range list {
			all = readFrames(text, all)
		}
	}
	if len(e.opts.Frames) > 0 {
		all = known(all, e.opts.Frames)
	}
	asks, leaves = deep(all, e.roomy)
	for _, at := range mir.CalledByC(e.p) {
		name := definedName("define void " + global(e.p.Funcs[at].Name) + "(")
		asks[name] = true
		delete(leaves, name)
		delete(asks, e.borderName(at))
		delete(leaves, e.borderName(at))
	}
	return asks, leaves
}

// returnAddress is what a call takes beside the frame that clang reports, on the processors
// that push the address of the caller.
const returnAddress = 8

// known returns functions with the sizes that their frames turned out to have, where these
// are larger than their slots. The size of a function in two parts is that of the part that
// holds its variables.
func known(functions []framed, sizes map[string]int64) []framed {
	parts := map[string]int64{}
	for i, f := range functions {
		size, whole := sizes[f.name]+returnAddress, true
		for _, name := range f.calls {
			if strings.HasPrefix(name, partPrefix) {
				parts[name], whole = size, false
			}
		}
		if whole && size > f.size {
			functions[i].size = size
		}
	}
	for i, f := range functions {
		if size := parts[f.name]; size > f.size {
			functions[i].size = size
		}
	}
	return functions
}

// plain returns the text of functions without what describes them to a trace.
func plain(text string) string {
	const start = " prefix " + rtir.PrefixType + " { "
	for {
		before, after, ok := strings.Cut(text, start)
		if !ok {
			return text
		}
		_, after, _ = strings.Cut(after, " }")
		text = before + after
	}
}

// leavesIt is the line in a function that is deep and does not ask, for whoever reads the
// module: it takes little, and what it calls asks.
const leavesIt = "  ; passes a call on, and takes too little to ask"

// asking returns the text of functions with a check in each one that asks, and with a line that
// says so in each one that leaves it to others.
func (e *emitter) asking(text string, asks map[string]bool, leaves map[string]bool) string {
	if len(asks) == 0 && len(leaves) == 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines)+16)
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		out = append(out, line)
		if !strings.HasPrefix(line, "define ") || i+1 >= len(lines) || lines[i+1] != "entry:" {
			continue
		}
		if leaves[definedName(line)] {
			out = append(out, "entry:", leavesIt)
			i++
			continue
		}
		if !asks[definedName(line)] {
			continue
		}
		out = append(out, "entry:")
		i++
		// The slots stay in the first block, or they would be no part of the frame. The parameters go into
		// theirs in front of the check: a debugger stops in a function at its first instruction that has a
		// line, which is one of the check, and shows the parameters there.
		first, given := []string{}, []string{}
		for i++; i < len(lines) && strings.HasPrefix(lines[i], "  "); i++ {
			switch {
			case strings.Contains(lines[i], " = alloca "):
				out = append(out, lines[i])
			case keepsParameter(lines[i]):
				given = append(given, lines[i])
			default:
				first = append(first, lines[i])
			}
		}
		out = append(out, given...)
		out = append(out, e.check(line)...)
		out = append(out, first...)
		for ; i < len(lines) && lines[i] != "}"; i++ {
			rest := lines[i]
			if strings.Contains(rest, " = phi ") {
				rest = strings.ReplaceAll(rest, "%entry ]", "%cb.in ]")
			}
			out = append(out, rest)
		}
		if i < len(lines) {
			out = append(out, lines[i])
		}
	}
	return strings.Join(out, "\n")
}

// keepsParameter reports whether a line puts a parameter into its slot, or says to a debugger where a
// variable is.
func keepsParameter(line string) bool {
	if strings.HasPrefix(line, "  #dbg_declare(") {
		return true
	}
	what, where, ok := strings.Cut(line, ", ptr %l")
	if !ok || !strings.HasPrefix(line, "  store ") || strings.Trim(where, "0123456789") != "" {
		return false
	}
	at := strings.LastIndex(what, " %p")
	return at > 0 && what[at+3:] != "" && strings.Trim(what[at+3:], "0123456789") == ""
}

// check returns the check that a function makes once its slots are there. define is the line
// that its definition starts with.
func (e *emitter) check(define string) []string {
	at := ""
	if _, scope, ok := strings.Cut(define, " !dbg "); ok {
		scope, _, _ = strings.Cut(scope, " ")
		at = ", !dbg " + e.node("!DILocation(line: "+e.lineOf(scope)+", scope: "+scope+")")
	}
	size := strconv.FormatInt(e.on.Stack, 10)
	last := strconv.FormatInt(e.on.Stack-1, 10)
	number := numberOf(define)
	word, load, weights := rtir.StackLimit, "load i64, ptr %cb.kept", ""
	slow := []string{"  call void @cb.stack.over(i64 " + number + ") noinline" + at, "  unreachable"}
	switch {
	case strings.Contains(define, askable):
		// Another thread writes the word when it asks, so the load is atomic; it needs no order.
		load, weights = "load atomic i64, ptr %cb.kept monotonic, align 8", ", !prof "+e.seldom()
		slow = []string{"  " + rtir.StackAsk(e.on, number) + at, "  br label %cb.in"}
	case e.on.Threads:
		word = rtir.StackLeast
	}
	lines := []string{
		"  %cb.fp = call ptr @llvm.frameaddress.p0(i32 0)" + at,
		"  %cb.at = ptrtoint ptr %cb.fp to i64",
		"  %cb.last = or i64 %cb.at, " + last,
		"  %cb.cell = sub i64 %cb.last, " + strconv.Itoa(word-1),
		"  %cb.kept = inttoptr i64 %cb.cell to ptr",
		"  %cb.limit = " + load + " ; the top of the stack of " + size + " bytes",
		"  %cb.low = icmp ult i64 %cb.at, %cb.limit",
		"  br i1 %cb.low, label %cb.slow, label %cb.in" + weights,
		"cb.slow:",
	}
	lines = append(lines, slow...)
	lines = append(lines, "cb.in:")
	return lines
}

// seldom returns the node that says of a branch that its first way is hardly ever taken.
func (e *emitter) seldom() string {
	if e.rarely == "" {
		e.rarely = e.node("!{!\"branch_weights\", i32 1, i32 1048575}")
	}
	return e.rarely
}

// lineOf returns the line of a function, given the node of its subprogram.
func (e *emitter) lineOf(scope string) string {
	at, err := strconv.Atoi(strings.TrimPrefix(scope, "!"))
	if err != nil || at < 0 || at >= len(e.lines.nodes) {
		broken("a function whose subprogram is no node of the module")
	}
	_, after, _ := strings.Cut(e.lines.nodes[at], ", line: ")
	line, _, _ := strings.Cut(after, ",")
	return line
}

// firstFrame is the function that a program begins with on its own stack. It never asks: it is
// entered once, while the whole of the stack is free.
const firstFrame = "cb.main"

// onItsStack returns the entry of the program as the function that runs on the stack of the
// program, and the one that the system starts, which makes that stack.
func (e *emitter) onItsStack(entry string) string {
	const inner = "@" + firstFrame
	entry = strings.Replace(entry, "define i32 "+e.entryName()+"()", "define internal i32 "+inner+"()", 1)
	return entry + "\n\ndefine i32 " + e.entryName() + "()" + e.attributes() + " {\nentry:\n" +
		"  %status = call i32 " + e.rt("cb.stack.start") + "(ptr " + inner + ")\n" +
		"  ret i32 %status\n}"
}

// announced returns what the definition of the function being emitted says of itself: the
// number of a record with its name and its place, which stands before its first instruction.
// A trace names a frame by it whose call has no record of its own.
func (e *emitter) announced() string {
	if !e.personal || !e.flight.unwinds {
		return ""
	}
	about := description{marks: markHidden}
	if !e.hidden && !e.f.Made && e.f.Pkg != e.flight.held && !forCursor(written(e.f)) {
		_, line, column := e.p.File.Where(e.f.Span.Start)
		about = description{function: e.shownName(), file: e.fileName(e.f.Span.Start), line: line, column: column, marks: markWhole}
	}
	return e.numbered(about)
}

// numbered returns what the definition of a function says that a description is about.
func (e *emitter) numbered(about description) string {
	return announcement + strconv.Itoa(e.listed(about)) + " }"
}

// listed returns the place of a description in the table, which has each once.
func (e *emitter) listed(about description) int {
	number, ok := e.described[about]
	if !ok {
		number = len(e.describedList)
		e.described[about] = number
		e.describedList = append(e.describedList, about)
	}
	return number
}

// doing names what a function that cb made for a type does: "freeing a `Tree`".
func (e *emitter) doing(what string, t types.Type) string {
	name := e.p.Types.String(t)
	return what + " " + strings.TrimSuffix(article(name), name) + "`" + name + "`"
}

// A work is what a function does that cb made for the values of a type, for the report of an
// overflow. A trace leaves the function out.
type work struct {
	of     types.Type // the type that it was made for
	number int        // the place of its record
	plain  string     // what it does, without the name of a type
	shared bool       // a type with another name asked for it too
}

// Why work on values takes stack.
const (
	whyFreeing   = "what a value owns is freed before the value"
	whyCopying   = "what a value owns is copied with the value"
	whyComparing = "values are compared with all that they hold"
	whyHashing   = "a value is hashed with all that it holds"
)

// frees returns what the definition of a function that frees what a value of a type owns says
// of itself, given its name.
func (e *emitter) frees(name string, t types.Type) string {
	return e.works(name, t, e.doing("freeing", t), "freeing a value", whyFreeing)
}

// freesFunc is frees for a function that frees what a function value of a type captured.
func (e *emitter) freesFunc(name string, t types.Type) string {
	return e.works(name, t, e.doing("freeing", t), "freeing a function value", whyFreeing)
}

// takesOut is frees for a function that takes an entry out of a map.
func (e *emitter) takesOut(name string, m types.Type) string {
	return e.works(name, m, "deleting an entry of a `"+e.p.Types.String(m)+"`", "deleting an entry of a map", whyFreeing)
}

// copies is frees for a function that copies a value.
func (e *emitter) copies(name string, t types.Type) string {
	return e.works(name, t, e.doing("copying", t), "copying a value", whyCopying)
}

// compares is frees for a function that compares two values.
func (e *emitter) compares(name string, t types.Type) string {
	return e.works(name, t, "comparing two values of the type `"+e.p.Types.String(t)+"`", "comparing two values", whyComparing)
}

// mixes is frees for a function that hashes a value.
func (e *emitter) mixes(name string, t types.Type) string {
	return e.works(name, t, e.doing("hashing", t), "hashing a value", whyHashing)
}

func (e *emitter) works(name string, t types.Type, what string, plain string, why string) string {
	if !e.flight.unwinds {
		return ""
	}
	about := description{function: why, file: what, marks: markHidden | markValue}
	e.worked[name] = work{of: t, number: e.listed(about), plain: plain}
	return e.numbered(about)
}

// again returns the name of a function that cb made for the values of a type, which another
// type may ask for: `type Crate Box` has the function of `Box`. Its record names no type then,
// since a report would name the wrong one.
func (e *emitter) again(name string, t types.Type) string {
	w, ok := e.worked[name]
	if !ok || w.shared || w.of == t || e.p.Types.String(w.of) == e.p.Types.String(t) {
		return name
	}
	w.shared = true
	e.worked[name] = w
	e.describedList[w.number].file = w.plain
	return name
}

// numberOf returns the number in a definition that says what it is about, or -1.
func numberOf(define string) string {
	_, about, ok := strings.Cut(define, announcement)
	if !ok {
		return "-1"
	}
	number, _, _ := strings.Cut(about, " }")
	return number
}

// announcement is what stands before the number of a record in the definition of a function.
var announcement = " prefix " + rtir.PrefixType + " { i64 " + strconv.Itoa(rtir.PrefixMark) + ", i64 "

// description is what the record of a function says: its name and its place, or that a trace
// leaves it out.
type description struct {
	function string
	file     string
	line     int
	column   int
	marks    int
}

// descriptions adds the records that announced numbers, and returns their table.
func (e *emitter) descriptions() string {
	name := "@cb.functions"
	items := []string{}
	for _, about := range e.describedList {
		record := e.record(about.function, about.file, about.line, about.column, about.marks)
		items = append(items, "i32 trunc (i64 sub (i64 ptrtoint (ptr "+record+" to i64), i64 ptrtoint (ptr "+name+" to i64)) to i32)")
	}
	return name + " = internal constant [" + strconv.Itoa(len(items)) + " x i32] [" + strings.Join(items, ", ") + "]"
}
