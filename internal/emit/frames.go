package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// The frames as they were made.
//
// Which functions ask whether the stack has room for them, and which are asked for from
// outside, is decided before clang makes the frames, from the slots alone. A frame holds
// more than its slots: what clang keeps between two instructions, and the slots of the
// functions that it merged into this one. So the sizes that clang reports are compared
// with what was counted, and where a frame does not fit what the checks leave for it, the
// program is emitted again with the sizes known.

// A checked is what the text of a function in a finished module says of the stack.
type checked struct {
	asks   bool   // it compares the stack pointer with the limit
	leaves bool   // it is as deep, and leaves that to what it calls
	needs  int64  // the room it asks for before it calls the function that holds its variables
	inner  string // that function
}

// partPrefix starts the name of the function that holds the variables of a large one.
const partPrefix = "cb.frame."

// Larger compares the sizes that clang reports for the frames of a module, one on a line,
// with what the module leaves for them. It says of the first frame that does not fit what
// is wrong, and nothing when they all fit. It returns all that are larger than the options
// say, by the name of the function: Emit makes a module where they fit when they are among its
// options. Which of them does not fit is not told apart, since a frame that fits by its own
// size may not fit with those of the functions around it.
func Larger(ir string, report string, opts Options) (map[string]int64, string) {
	on := target.Or(opts.Target)
	functions := readFrames(ir, []framed{})
	texts := readChecks(ir)
	at := map[string]int{}
	for i, f := range functions {
		at[f.name] = i
	}
	made, stray := reported(report, functions)
	// The functions that do not ask, with all they call, stay within what was counted for
	// them. They are in no cycle of calls. The one that the program begins with may take more:
	// nothing is on the stack before it.
	below := make([]int64, len(functions))
	wrong := []string{}
	for i, f := range functions {
		if strings.HasPrefix(f.name, "cb.stack.") {
			continue
		}
		text := texts[f.name]
		switch {
		case !text.asks && !text.leaves && !f.inlined && f.name != firstFrame && unasked(functions, texts, at, made, below, i) > smallFrames:
			wrong = append(wrong, f.name+" does not ask, and takes "+strconv.FormatInt(below[i], 10)+" bytes with what it calls")
		case text.leaves && made[f.name] > smallPass:
			wrong = append(wrong, f.name+" passes a call on and does not ask, and takes "+strconv.FormatInt(made[f.name], 10)+" bytes")
		case !strings.HasPrefix(f.name, partPrefix) && made[f.name] > on.LargeFrame():
			wrong = append(wrong, f.name+" takes "+strconv.FormatInt(made[f.name], 10)+" bytes, and is not in two parts")
		case text.inner != "" && made[text.inner]-text.needs > on.LargeFrame():
			wrong = append(wrong, f.name+" asks for "+strconv.FormatInt(text.needs, 10)+" bytes, and takes "+strconv.FormatInt(made[text.inner], 10))
		}
	}
	if stray != "" {
		wrong = append(wrong, stray)
	}
	out := map[string]int64{}
	if len(wrong) == 0 {
		return out, ""
	}
	for _, f := range functions {
		size := made[f.name]
		if inner := texts[f.name].inner; inner != "" {
			size = made[inner]
		}
		if !strings.HasPrefix(f.name, partPrefix) && size > opts.Frames[f.name] {
			out[f.name] = size
		}
	}
	return out, wrong[0]
}

// unasked returns what a function that does not ask takes of the stack, with all that it
// calls and that does not ask either. below keeps what is known, 0 where nothing is yet.
func unasked(functions []framed, texts map[string]checked, at map[string]int, made map[string]int64, below []int64, i int) int64 {
	if below[i] > 0 {
		return below[i]
	}
	below[i] = 1 // for a function that comes back to itself, of which there is none here
	most := int64(0)
	for _, name := range functions[i].calls {
		j, ours := at[name]
		if ours && !texts[name].asks && !strings.HasPrefix(name, "cb.stack.") {
			most = deeper(most, unasked(functions, texts, at, made, below, j))
		}
	}
	below[i] = made[functions[i].name] + returnAddress + most
	return below[i]
}

// readChecks reads what the functions of a finished module say of the stack.
func readChecks(ir string) map[string]checked {
	const question = "  call void @cb.stack.room(i64 "
	out := map[string]checked{}
	name := ""
	for _, line := range strings.Split(ir, "\n") {
		switch {
		case strings.HasPrefix(line, "define "):
			name = definedName(line)
		case line == "}":
			name = ""
		case name == "" || !strings.HasPrefix(line, "  "):
		case strings.HasPrefix(line, "  %cb.low = "):
			f := out[name]
			f.asks = true
			out[name] = f
		case line == leavesIt:
			f := out[name]
			f.leaves = true
			out[name] = f
		case strings.HasPrefix(line, question):
			number, _, _ := strings.Cut(strings.TrimPrefix(line, question), ",")
			needs, err := strconv.ParseInt(number, 10, 64)
			if err != nil {
				broken("a question for room that names no number of bytes: " + line)
			}
			f := out[name]
			f.needs = needs
			out[name] = f
		case strings.Contains(line, " @"+partPrefix) && isCall(line):
			// Whatever the function returns: its first part hands that on.
			f := out[name]
			f.inner, _ = calledName(line)
			out[name] = f
		}
	}
	return out
}

// reported reads the sizes that clang reports: the place of a function, a colon and its
// name, then a tab, the bytes of its frame, and a tab. A function that is no longer there,
// since it was merged into all its callers, has no line. One that clang made of another has
// the name of that one with a suffix, as `main.f.specialized.1`, and counts for it. A line
// whose function is not known is returned too, when its frame is not small.
func reported(report string, functions []framed) (map[string]int64, string) {
	out, stray := map[string]int64{}, ""
	names := map[string]string{} // as clang writes them, which escapes nothing
	for _, f := range functions {
		names[unescaped(f.name)] = f.name
	}
	for _, line := range strings.Split(report, "\n") {
		place, rest, ok := strings.Cut(line, "\t")
		number, _, _ := strings.Cut(rest, "\t")
		size, err := strconv.ParseInt(number, 10, 64)
		if !ok || err != nil {
			continue
		}
		// The place and the name may both hold colons.
		found := ""
		for rest, more := place, true; more && found == ""; {
			_, rest, more = strings.Cut(rest, ":")
			if more {
				found = names[rest]
			}
		}
		for rest, more := place, true; more && found == ""; {
			_, rest, more = strings.Cut(rest, ":")
			for end := strings.LastIndex(rest, "."); more && end > 0 && found == ""; end = strings.LastIndex(rest[:end], ".") {
				found = names[rest[:end]]
			}
		}
		if found == "" {
			if size > smallPass && stray == "" {
				stray = "clang reports " + strconv.FormatInt(size, 10) + " bytes for a function that the module does not have: " + place
			}
			continue
		}
		if size > out[found] {
			out[found] = size
		}
	}
	return out, stray
}

// unescaped returns a name as it is, given how a module spells it between quotes: there a
// byte that is no plain character is a backslash and two digits.
func unescaped(name string) string {
	if !strings.Contains(name, "\\") {
		return name
	}
	out := []byte{}
	for i := 0; i < len(name); i++ {
		if name[i] == '\\' && i+2 < len(name) {
			if n, err := strconv.ParseUint(name[i+1:i+3], 16, 8); err == nil {
				out = append(out, byte(n))
				i += 2
				continue
			}
		}
		out = append(out, name[i])
	}
	return string(out)
}
