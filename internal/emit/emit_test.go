package emit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/cuts"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
)

// made is a program of the run suite as the checks of TestEveryRunProgram are given it: its
// MIR, and its IR for each set of options that one of them reads.
type made struct {
	path   string
	text   string
	mir    mir.Program
	plain  string // without options
	marked string // for the sanitizer
	placed string // with debug line information
}

// TestEveryRunProgram holds every program of the run suite to the rules that the checks
// state. A program is compiled once and emitted once for each set of options, every check
// is given what came out, and then it is let go. So no more programs are in memory than
// are checked side by side: the MIR of the whole suite takes more than a gigabyte.
func TestEveryRunProgram(t *testing.T) {
	checks := []struct {
		name string
		// check returns how many places it looked at, and least is the smallest number of
		// them in the whole suite: with fewer, the check no longer finds what it is for.
		check func(t *testing.T, p made) int
		least int
	}{
		{"IRKeepsToDefinedBehavior", irKeepsToDefinedBehavior, 100},
		{"EmitIsDeterministic", emitIsDeterministic, 100},
		{"SanitizeMarksEveryFunction", sanitizeMarksEveryFunction, 100},
		{"RacesAreWatchedInTheProgram", racesAreWatchedInTheProgram, 10},
		{"SecondCheckIsAtEveryUse", secondCheckIsAtEveryUse, 100},
		{"EveryFunctionProbesItsFrame", everyFunctionProbesItsFrame, 100},
		{"TagIsCheckedAtEveryUse", tagIsCheckedAtEveryUse, 100},
		{"TypeIsCheckedAtEveryUse", typeIsCheckedAtEveryUse, 60},
		{"EveryCallHasAPlace", everyCallHasAPlace, 100},
		{"CallsStandWhereTheirRecordsSay", callsStandWhereTheirRecordsSay, 100},
		{"EveryPadHasOneCall", everyPadHasOneCall, 1000},
	}
	paths, err := filepath.Glob("../../tests/run/*.cb")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no programs found: %v", err)
	}
	looked := make([]atomic.Int64, len(checks))
	var ran atomic.Int64
	t.Run("of", func(t *testing.T) {
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				t.Parallel()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				program := lowered(t, path, string(data))
				p := made{
					path:   path,
					text:   string(data),
					mir:    program,
					plain:  emit.Emit(program, emit.Options{}),
					marked: emit.Emit(program, emit.Options{Sanitize: true}),
					placed: emit.Emit(program, emit.Options{Lines: true}),
				}
				for i, c := range checks {
					t.Run(c.name, func(t *testing.T) {
						looked[i].Add(int64(c.check(t, p)))
						ran.Add(1)
					})
				}
			})
		}
	})
	// With -run, a part of the suite can be asked for, whose numbers say nothing.
	if int(ran.Load()) != len(paths)*len(checks) {
		return
	}
	for i, c := range checks {
		if n := looked[i].Load(); n < int64(c.least) {
			t.Errorf("%s looked at only %d places of the run suite, and at least %d are expected; it no longer finds what it is for", c.name, n, c.least)
		}
	}
}

// lowered returns the MIR of a program.
func lowered(t *testing.T, path string, text string) mir.Program {
	t.Helper()
	program, diags := build.Middle(source.New(path, text))
	if len(diags) != 0 {
		t.Fatalf("%s: %s", path, diags[0].Message)
	}
	return program
}

func emitText(t *testing.T, path string, text string, opts emit.Options) string {
	t.Helper()
	program, diags := build.MiddleFor(source.New(path, text), target.Or(opts.Target))
	if len(diags) != 0 {
		t.Fatalf("%s: %s", path, diags[0].Message)
	}
	return emit.Emit(program, opts)
}

// own returns the IR without comments and without the text of string constants,
// which may hold any words.
func own(ir string) string {
	lines := []string{}
	for _, line := range strings.Split(ir, "\n") {
		if strings.Contains(line, " constant [") || strings.HasPrefix(line, "source_filename") {
			continue
		}
		code, _, _ := strings.Cut(line, ";")
		lines = append(lines, code)
	}
	return strings.Join(lines, "\n")
}

// irKeepsToDefinedBehavior holds the IR of a run program to the rules that
// make it mean the same on every target and at every level of optimization.
func irKeepsToDefinedBehavior(t *testing.T, p made) int {
	undefined := regexp.MustCompile(`\b(nsw|nuw|exact|undef)\b|= (fptosi|fptoui) `)
	// An operation whose second operand is not a constant.
	raw := regexp.MustCompile(`= (sdiv|srem|udiv|urem|shl|lshr|ashr) [^,]+, %`)
	ir := p.plain
	code := own(ir)
	if strings.Contains(code, "target triple") || strings.Contains(code, "target datalayout") {
		t.Errorf("%s: the IR names a target", p.path)
	}
	// Integer arithmetic wraps, and a conversion from a float saturates: LLVM
	// must never be told that an overflow cannot happen.
	if m := undefined.FindString(code); m != "" {
		t.Errorf("%s: the IR uses `%s`, whose result is not always defined", p.path, m)
	}
	// Division and shifts are defined in LLVM only for some operands, so each
	// stands behind a guard: a branch for a division, a select for a shift.
	lines := strings.Split(code, "\n")
	for i, line := range lines {
		m := raw.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		guarded := false
		for back := i - 1; back >= 0 && back >= i-20; back-- {
			if strings.Contains(lines[back], "icmp") {
				guarded = true
			}
		}
		for ahead := i + 1; ahead < len(lines) && ahead <= i+3; ahead++ {
			if strings.Contains(lines[ahead], "select i1") {
				guarded = true
			}
		}
		if !guarded {
			t.Errorf("%s: `%s` stands without a guard:\n%s", p.path, m[1], strings.TrimSpace(line))
		}
	}
	return 1
}

// emitIsDeterministic makes the program anew: the passes before the emitter run again too.
// Once is enough for each of the hundreds of programs, since cb runs on one thread and cbvet
// lets no order of a map reach a result (CG02, CG14).
func emitIsDeterministic(t *testing.T, p made) int {
	if again := emit.Emit(lowered(t, p.path, p.text), emit.Options{}); again != p.plain {
		t.Fatalf("%s: two runs of the emitter give different IR", p.path)
	}
	return 1
}

// TestOnlyWhatIsUsed checks that a program carries the support routines it calls
// and no others.
func TestOnlyWhatIsUsed(t *testing.T) {
	hello := emitText(t, "hello.cb", "package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n", emit.Options{})
	for _, absent := range []string{"@cb.map.", "@cb.slice.", "@cb.string.", "@cb.panic.", "@cb.alloc", "@cb.hash.", "@calloc", "@getentropy"} {
		if strings.Contains(hello, absent) {
			t.Errorf("Hello World carries %s", absent)
		}
	}
	counts := emitText(t, "counts.cb", "package main\n\nfunc main() {\n\tm := map[string]int{}\n\tm[\"a\"]++\n\tprintln(len(m))\n}\n", emit.Options{})
	for _, present := range []string{"define internal ptr @cb.map.entry(", "define internal i64 @cb.hash.bytes(", "@cb.map.type.0 = internal constant", "declare i32 @getentropy(ptr, i64)"} {
		if !strings.Contains(counts, present) {
			t.Errorf("a program with a map lacks %s", present)
		}
	}
}

// bare reports whether a line of the IR opens one of the routines that go from one stack to
// another, or to one of these. They are written in the instructions of the machine, have no frame to probe, and
// touch no memory that the sanitizer watches.
func bare(line string) bool {
	name, found := strings.CutPrefix(line, "define internal ")
	if !found || !strings.Contains(line, " naked ") {
		return false
	}
	return strings.HasPrefix(name, "i32 @cb.stack.enter(") || strings.HasPrefix(name, "void @cb.go.change(") ||
		strings.HasPrefix(name, "void @cb.go.begin(") || strings.HasPrefix(name, "void @cb.stack.ask(") ||
		strings.HasPrefix(name, "void @cb.stack.asked(")
}

// sanitizeMarksEveryFunction: the sanitizer only watches the functions that are
// marked for it, and the support routines are where it is needed most.
func sanitizeMarksEveryFunction(t *testing.T, p made) int {
	ir := p.marked
	for _, line := range strings.Split(ir, "\n") {
		if strings.HasPrefix(line, "define ") && !bare(line) && !strings.Contains(line, " sanitize_address ") {
			t.Fatalf("%s: a function is not marked for the sanitizer: %s", p.path, line)
		}
	}
	if plain := p.plain; strings.Contains(plain, "sanitize_address") {
		t.Fatalf("%s: a build without the sanitizer is marked for it", p.path)
	}
	return 1
}

// racesAreWatchedInTheProgram: where the thread sanitizer watches a program and not what runs its
// goroutines, each function says which of the two it belongs to. Without a word the sanitizer
// watches the atomic operations of a function all the same, and those of the scheduler would put
// all goroutines in an order. And nothing belongs to a thread in any program: a goroutine goes on
// on another one than it began on.
func racesAreWatchedInTheProgram(t *testing.T, p made) int {
	for _, ir := range []string{p.plain, p.marked} {
		if strings.Contains(ir, "thread_local") {
			t.Fatalf("%s: a variable belongs to a thread", p.path)
		}
		if strings.Contains(ir, "sanitize_thread") || strings.Contains(ir, "disable_sanitizer_instrumentation") {
			t.Fatalf("%s: a build without the thread sanitizer is marked for it", p.path)
		}
	}
	if !emit.StartsGoroutines(p.mir) {
		return 0
	}
	const watched, not = " sanitize_thread ", " disable_sanitizer_instrumentation "
	for _, races := range []target.Races{target.ProgramRaces, target.AllRaces} {
		for _, line := range strings.Split(emit.Emit(p.mir, emit.Options{Races: races}), "\n") {
			if !strings.HasPrefix(line, "define ") || bare(line) || strings.HasPrefix(line, "define ptr @__tsan_default_options(") || strings.Contains(line, "@_ZN6__tsan8OnReport") {
				continue
			}
			want, other := watched, not
			if races == target.ProgramRaces && strings.Contains(line, "@runtime.") {
				want, other = not, watched
			}
			if races == target.ProgramRaces && !strings.Contains(line, "@runtime.") && !strings.Contains(line, "@main.") {
				if strings.Contains(line, watched) == strings.Contains(line, not) {
					t.Fatalf("%s: nothing says whether a routine is watched: %s", p.path, line)
				}
				continue
			}
			if !strings.Contains(line, want) || strings.Contains(line, other) {
				t.Fatalf("%s: a function is not marked with%sfor the thread sanitizer: %s", p.path, want, line)
			}
		}
	}
	return 1
}

// TestSanitizerMarks: a build for the sanitizer marks the storage that holds no value
// any longer, so that a borrow that outlived it stops the program: a local whose scope
// ended, one that a value moved out of, one that a call took over, and the room of a
// slice past its length once it was cut short. Every mark is taken off again where the
// local is given a value, where the slice grows, and where the function returns. A
// build without the sanitizer has none of it.
func TestSanitizerMarks(t *testing.T) {
	text := `package main

type T struct {
	tag int
	xs  []int
}

func keep(t sink T) int {
	return len(t.xs)
}

func main() {
	a := T{tag: 1, xs: []int{1, 2, 3}}
	b := a
	n := keep(b)
	for i := 0; i < 2; i++ {
		c := []int{i, n}
		c = c[:1]
		c = append(c, 7)
		n += len(c)
	}
	println(n)
}
`
	ir := emitText(t, "marks.cb", text, emit.Options{Sanitize: true})
	body := ir[strings.Index(ir, "@main.main("):]
	body = body[:strings.Index(body, "\n}\n")]
	const poison, unpoison = "call void @__asan_poison_memory_region(ptr ", "call void @__asan_unpoison_memory_region(ptr "
	// Every local that is marked is unmarked again after the last mark, before the
	// function returns: the temporaries of the literals, a, which moved into b, b,
	// which keep took over, and the variables of the loop.
	last := strings.LastIndex(body, "ret void")
	end := strings.LastIndex(body[:last], poison)
	marked := map[string]bool{}
	for _, m := range regexp.MustCompile(`__asan_poison_memory_region\(ptr (%l\d+),`).FindAllStringSubmatch(body, -1) {
		marked[m[1]] = true
	}
	if len(marked) < 6 {
		t.Errorf("main.main marks %d locals, and has more that end or are moved from:\n%s", len(marked), body)
	}
	for local := range marked {
		if end < 0 || !strings.Contains(body[end:last], unpoison+local+",") {
			t.Errorf("the mark on %s is still there where main.main returns:\n%s", local, body)
		}
	}
	// The slice that is cut short marks its tail, and the one that grows takes the
	// mark off before the routine writes there.
	cut := strings.Index(body, "@cb.slice.grow(")
	if cut < 0 || !strings.Contains(body[:cut], poison+"%t") || !strings.Contains(body[:cut], unpoison+"%t") {
		t.Errorf("the room past the length of a slice is not marked and unmarked:\n%s", body)
	}
	if plain := emitText(t, "marks.cb", text, emit.Options{}); strings.Contains(plain, "__asan") {
		t.Errorf("a build without the sanitizer has marks for it")
	}
}

// TestPopMarksWhatItLeaves: the element that `pop` moves out leaves its place in the room
// of the slice, past the length. A build for the sanitizer marks that place, as it marks
// the room of a slice that is cut short, so that a borrow which outlived the element stops
// the program; and it takes the mark off before the slice grows into the room again.
func TestPopMarksWhatItLeaves(t *testing.T) {
	text := `package main

func main() {
	xs := []int{1, 2, 3}
	pop(&xs)
	xs = append(xs, 4)
	println(len(xs))
}
`
	ir := emitText(t, "left.cb", text, emit.Options{Sanitize: true})
	body := ir[strings.Index(ir, "@main.main("):]
	body = body[:strings.Index(body, "\n}\n")]
	have, grow := strings.Index(body, "\nhave"), strings.Index(body, "@cb.slice.grow(")
	if have < 0 || grow < have {
		t.Fatalf("main.main does not take an element out and grow then:\n%s", body)
	}
	marked := strings.Index(body[have:grow], "call void @__asan_poison_memory_region(ptr %t")
	if marked < 0 || !strings.Contains(body[have+marked:grow], "call void @__asan_unpoison_memory_region(ptr %t") {
		t.Errorf("the place that pop leaves is not marked, or the mark is there when the slice grows:\n%s", body)
	}
	if plain := emitText(t, "left.cb", text, emit.Options{}); strings.Contains(plain, "__asan") {
		t.Errorf("a build without the sanitizer has marks for it")
	}
}

// TestWhatACallLends: a function that lends its caller a place returns the address of it, and
// an optional of such an address is the one word of the address, null for `none`. So the
// address is never null, also for a value without size, which may stand in a slice without
// storage, and it is checked where the caller reaches the place, as a pointer is. A window
// that a call lends is the slice itself, whose optional has a word of its own for `none`.
func TestWhatACallLends(t *testing.T) {
	text := `package main

type nothing struct{}

type box struct {
	all  []nothing
	nums []int
	rows [][]int
}

func (b box) First() nothing from b { return b.all[0] }

func (b box) Num(i int) int? from b {
	if i < len(b.nums) {
		return b.nums[i]
	}
	return none
}

func (b box) Row(i int) []int? from b { return b.rows[i] }

func (n nothing) Say() int { return 1 }

func main() {
	b := box{all: []nothing{nothing{}}, nums: []int{4}, rows: [][]int{[]int{5}}}
	println(b.First().Say())
	if n := &b.Num(0) {
		println(n)
	}
	if r := &b.Row(0) {
		println(len(r))
	}
}
`
	ir := own(emitText(t, "lent.cb", text, emit.Options{}))
	function := func(name string) string {
		at := strings.Index(ir, name+"(")
		for at >= 0 && !strings.HasPrefix(ir[strings.LastIndex(ir[:at], "\n")+1:], "define ") {
			next := strings.Index(ir[at+1:], name+"(")
			if next < 0 {
				t.Fatalf("no function %s", name)
			}
			at += 1 + next
		}
		start := strings.LastIndex(ir[:at], "\n") + 1
		return ir[start : start+strings.Index(ir[start:], "\n}\n")]
	}
	if first := function("box.First"); !strings.Contains(first, "store ptr inttoptr (i64 1 to ptr), ptr %l") {
		t.Errorf("the address of a value without size may be null:\n%s", first)
	}
	if num := function("box.Num"); !strings.Contains(num, "store ptr null, ptr %l") || !regexp.MustCompile(`store ptr %t\d+, ptr %l\d`).MatchString(num) {
		t.Errorf("an optional of an address is not the address:\n%s", num)
	}
	if row := function("box.Row"); regexp.MustCompile(`store ptr \S+, ptr %r0`).MatchString(row) || !strings.Contains(row, "ptr %r0") {
		t.Errorf("an optional of a window is one address:\n%s", row)
	}
	if !regexp.MustCompile(`(%t\d+) = load ptr, ptr %\S+\n\s*(%t\d+) = icmp ne ptr (%t\d+), null`).MatchString(function("@main.main")) {
		t.Errorf("the caller does not check the address it was lent:\n%s", function("@main.main"))
	}
}

// TestEveryCutBuilds runs the whole front end on every test program cut at every
// byte. Most cuts are not programs, and the few that are (a program that ends early
// and still makes sense) must go all the way to LLVM IR: the passes after the checker
// have no way to report a program they cannot handle, so they must handle every
// program the checker accepts, and the verifier must find nothing wrong with what
// they make of it. The whole programs of the run and of the fail suite are left out: TestEveryRunProgram
// and the golden suite build them.
func TestEveryCutBuilds(t *testing.T) {
	paths := []string{}
	for _, pattern := range []string{"../../tests/run/*.cb", "../../tests/fail/*.cb", "../../tests/mir/*.cb", "../syntax/testdata/parse/*/*.cb"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, found...)
	}
	if len(paths) < 100 {
		t.Fatalf("found only %d test programs", len(paths))
	}
	// The programs are shared out among the processors: there are tens of thousands of
	// cuts, and the package `runtime` is compiled with each of them.
	var built atomic.Int64
	var left atomic.Int64
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for at := int(left.Add(1)) - 1; at < len(paths); at = int(left.Add(1)) - 1 {
				built.Add(int64(everyCut(t, paths[at])))
			}
		})
	}
	workers.Wait()
	if n := built.Load(); n < 100 {
		t.Errorf("only %d cuts of %d programs were built; the test checks too little", n, len(paths))
	}
}

// everyCut runs the front end on a test program cut at every byte, and returns how many
// of the cuts were programs.
func everyCut(t *testing.T, path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
		return 0
	}
	text := string(data)
	built := 0
	open := cuts.Open(text)
	last := cuts.Program{}
	whole := cuts.Program{} // what is built elsewhere
	if suite := filepath.Base(filepath.Dir(path)); suite == "run" || suite == "fail" {
		toks, _ := syntax.Lex(source.New(path, text))
		whole = cuts.ProgramOf(cuts.Closed, toks)
	}
	message := ""
	main := strings.Index(text, "func main(")
	for cut := 0; cut <= len(text); cut++ {
		// A cut that leaves a bracket open is no program, and one that ends before `main`
		// is refused by the checker, whose own tests are given every cut. The loader reads
		// the package `runtime` each time, so only one in a thousand of these goes there.
		if (open[cut] != cuts.Closed || main < 0 || cut < main) && cut%1024 != 0 {
			continue
		}
		src := source.New(path, text[:cut])
		toks, wrong := syntax.Lex(src)
		if _, found := syntax.Parse(src, toks); len(wrong)+len(found) > 0 && cut%1024 != 0 {
			continue
		}
		// A cut inside a comment or a space is the program of the cut before it.
		tokens := cuts.ProgramOf(cuts.Closed, toks)
		if tokens == last || tokens == whole {
			continue
		}
		last = tokens
		program, diags := build.Middle(src)
		if len(diags) != 0 {
			if diags[0].Code == "E0305" && diags[0].Message != message {
				message = diags[0].Message
				t.Errorf("%s cut at byte %d: %s\n  %s", path, cut, diags[0].Message, strings.Join(diags[0].Notes, "\n  "))
			}
			continue
		}
		if ir := emit.Emit(program, emit.Options{}); !strings.Contains(ir, "define i32 @main()") {
			t.Errorf("%s cut at byte %d: the IR has no entry point", path, cut)
		}
		built++
	}
	return built
}

// unchecked returns the program of a source text with the checks of the given kinds
// taken out of its MIR: what lowering would produce if it forgot them.
func unchecked(t *testing.T, text string, kinds []mir.PanicKind) mir.Program {
	t.Helper()
	program, diags := build.Middle(source.New("unchecked.cb", text))
	if len(diags) != 0 {
		t.Fatalf("%s", diags[0].Message)
	}
	removed := 0
	for fi := range program.Funcs {
		for bi := range program.Funcs[fi].Blocks {
			term := program.Funcs[fi].Blocks[bi].Term
			if term.Kind != mir.TermAssert {
				continue
			}
			for _, kind := range kinds {
				if term.Panic == kind {
					program.Funcs[fi].Blocks[bi].Term = mir.Term{Kind: mir.TermGoto, Then: term.Then, Span: term.Span}
					removed++
				}
			}
		}
	}
	if removed == 0 {
		t.Fatal("the program has no check of these kinds to take out")
	}
	return program
}

// TestSecondCheckStopsWhatLoweringMissed takes the checks of an index, of the bounds
// of a window and of the index into an array out of a program, as a mistake in
// lowering would, and runs it. The program must stop with a message, at the use,
// before it reads or writes outside a buffer: memory safety does not rest on
// lowering alone. It is skipped where no clang is installed.
func TestSecondCheckStopsWhatLoweringMissed(t *testing.T) {
	clang := os.Getenv("CB_CLANG")
	if clang == "" {
		clang = "clang"
	}
	if _, err := exec.LookPath(clang); err != nil {
		t.Skip("no clang on this machine")
	}
	cases := []struct {
		name  string
		text  string
		kinds []mir.PanicKind
	}{
		{"index of a slice", "package main\n\nfunc main() {\n\ts := []int{1, 2, 3}\n\ti := 5\n\tprintln(s[i])\n}\n", []mir.PanicKind{mir.PanicIndex}},
		{"store through an index", "package main\n\nfunc main() {\n\ts := []int{1, 2, 3}\n\ti := -1\n\ts[i] = 9\n\tprintln(s[0])\n}\n", []mir.PanicKind{mir.PanicIndex}},
		{"index of a string", "package main\n\nfunc main() {\n\ts := \"abc\"\n\ti := 3\n\tprintln(s[i])\n}\n", []mir.PanicKind{mir.PanicIndex}},
		{"index of an array", "package main\n\nfunc main() {\n\tvar a [4]int\n\ti := 4\n\ta[i] = 1\n\tprintln(a[0])\n}\n", []mir.PanicKind{mir.PanicIndex}},
		{"high bound of a window", "package main\n\nfunc main() {\n\ts := []int{1, 2, 3}\n\tn := 7\n\tw := s[1:n]\n\tprintln(len(w))\n}\n", []mir.PanicKind{mir.PanicSliceHigh, mir.PanicSliceLow}},
		{"bounds out of order", "package main\n\nfunc main() {\n\ts := \"abcdef\"\n\ta, b := 4, 2\n\tprintln(s[a:b])\n}\n", []mir.PanicKind{mir.PanicSliceHigh, mir.PanicSliceLow}},
		{"window of an array", "package main\n\nfunc main() {\n\tvar a [4]int\n\tn := 9\n\tprintln(len(a[:n]))\n}\n", []mir.PanicKind{mir.PanicSliceHigh, mir.PanicSliceLow}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, level := range []string{"-O0", "-O2"} {
				ir := emit.Emit(unchecked(t, c.text, c.kinds), emit.Options{})
				dir := t.TempDir()
				ll, bin := filepath.Join(dir, "p.ll"), filepath.Join(dir, "p")
				if err := os.WriteFile(ll, []byte(ir), 0o644); err != nil {
					t.Fatal(err)
				}
				if out, err := exec.Command(clang, "-Wno-override-module", level, "-o", bin, ll, "-lm").CombinedOutput(); err != nil {
					t.Fatalf("clang %s: %v\n%s", level, err, out)
				}
				var stderr strings.Builder
				cmd := exec.Command(bin)
				cmd.Stderr = &stderr
				err := cmd.Run()
				exit, ok := err.(*exec.ExitError)
				if !ok || exit.ExitCode() != 2 {
					t.Errorf("%s: the program did not stop with status 2: %v\n%s", level, err, stderr.String())
				}
				if want := "fatal error: cb made a mistake in main.main: "; !strings.HasPrefix(stderr.String(), want) {
					t.Errorf("%s: standard error is %q, want it to start with %q", level, stderr.String(), want)
				}
			}
		})
	}
}

// secondCheckIsAtEveryUse looks at the IR of a run program: each address
// computed from an index that is not a constant is preceded by a comparison that
// leaves to the block of the second check. The one other form is a loop the emitter
// writes itself, over the elements of a slice it frees or copies: there the index is
// the loop's own, compared with the end of the stretch before every element. And `pop`
// computes its index itself, as the length less one, behind a branch on a length of 0. A loop that
// takes its operand over computes the next one as the number of the elements that have left, behind a
// comparison with the length.
func secondCheckIsAtEveryUse(t *testing.T, p made) int {
	checked := 0
	element := regexp.MustCompile(`^element\d+:$`)
	// The element of a slice or a string at a variable index: the pointer to the
	// elements was loaded, then indexed with a value.
	indexed := regexp.MustCompile(`^  %t\d+ = getelementptr inbounds .*, ptr %t\d+, i64 %t\d+$`)
	lines := strings.Split(own(p.plain), "\n")
	inProgram := false
	for i, line := range lines {
		if strings.HasPrefix(line, "define ") {
			inProgram = strings.Contains(line, "@main.")
		}
		if !inProgram || !indexed.MatchString(line) {
			continue
		}
		guarded := false
		for j := i - 1; j >= 0 && j >= i-8; j-- {
			if strings.Contains(lines[j], ", label %unchecked") {
				guarded = true
				break
			}
		}
		if i >= 2 && element.MatchString(lines[i-1]) && strings.Contains(lines[i-2], "br i1 ") && strings.Contains(lines[i-3], " = icmp ult i64 ") {
			guarded = true
		}
		guarded = guarded || popped(lines, i) || nextTaken(lines, i)
		if !guarded {
			t.Errorf("%s: an address is computed from an index without the second check before it:\n%s", p.path, line)
		}
		checked++
	}
	return checked
}

// popped reports whether the address at a line of the IR is that of the element which
// `pop` moves out: its index is a length less one, and the block starts where a branch has
// found that this length is not 0.
func popped(lines []string, at int) bool {
	index := regexp.MustCompile(`, i64 (%t\d+)$`).FindStringSubmatch(lines[at])
	for i := at - 1; i >= 2 && i >= at-8 && index != nil; i-- {
		length := regexp.MustCompile(`^  (%t\d+) = sub i64 (%t\d+), 1$`).FindStringSubmatch(lines[i])
		if length == nil || length[1] != index[1] {
			continue
		}
		block := strings.TrimSuffix(lines[i-1], ":")
		left := regexp.MustCompile(`^  br i1 (%t\d+), label %none\d+, label %(have\d+)$`).FindStringSubmatch(lines[i-2])
		return left != nil && left[2] == block && strings.Contains(lines[i-3], left[1]+" = icmp eq i64 "+length[2]+", 0")
	}
	return false
}

// nextTaken reports whether the address at a line of the IR is that of the element which a loop moves
// out of what it has taken over: the block starts where a branch has found that the index, a number
// that was kept beside the elements, is less than their number.
func nextTaken(lines []string, at int) bool {
	index := regexp.MustCompile(`, i64 (%t\d+)$`).FindStringSubmatch(lines[at])
	for i := at - 1; i >= 3 && i >= at-8 && index != nil; i-- {
		if !strings.HasSuffix(lines[i], ":") {
			continue
		}
		have := regexp.MustCompile(`^  br i1 (%t\d+), label %(have\d+), label %none\d+$`).FindStringSubmatch(lines[i-1])
		return have != nil && have[2]+":" == lines[i] && strings.HasPrefix(lines[i-2], "  "+have[1]+" = icmp ult i64 "+index[1]+", ") &&
			strings.HasPrefix(lines[i-3], "  "+index[1]+" = load i64, ptr %gone")
	}
	return false
}

// everyPadHasOneCall: a landing pad that several calls share has to choose its values by
// the call that the panic came out of, and LLVM may give it one that is written only after
// that call has returned. So each call has a pad of its own, which begins with the panic.
func everyPadHasOneCall(t *testing.T, p made) int {
	pads := 0
	for _, ir := range []string{p.plain, p.marked, p.placed} {
		for _, function := range strings.Split(ir, "\ndefine ")[1:] {
			lines := strings.Split(function, "\n")
			calls := map[string]int{}
			for _, line := range lines {
				if _, pad, found := strings.Cut(line, " unwind label %"); found {
					pad, _, _ = strings.Cut(pad, ",")
					calls[pad]++
				}
			}
			for i, line := range lines {
				if !strings.Contains(line, " = landingpad ") {
					continue
				}
				pads++
				label, found := strings.CutSuffix(lines[i-1], ":")
				if !found {
					t.Fatalf("%s: something stands in a landing pad before the panic: %s", p.path, lines[i-1])
				}
				if calls[label] != 1 {
					t.Fatalf("%s: the landing pad %s belongs to %d calls, want 1", p.path, label, calls[label])
				}
			}
		}
	}
	return pads
}

// everyFunctionProbesItsFrame: a frame that is larger than the guard below the
// stack could step over it into other memory. Every function of a program, the support
// routines included, is told to touch each page on its way down.
func everyFunctionProbesItsFrame(t *testing.T, p made) int {
	for _, ir := range []string{p.plain, p.marked} {
		for _, line := range strings.Split(ir, "\n") {
			if strings.HasPrefix(line, "define ") && !bare(line) && !strings.Contains(line, ` "probe-stack"="inline-asm"`) {
				t.Fatalf("%s: a function that does not probe its frame: %s", p.path, line)
			}
		}
	}
	return 1
}

// TestWhoIsAsked: in a program that starts goroutines the check of a function answers when its
// goroutine is asked to give its turn away. Functions of the package runtime may hold a lock, and
// look at the end of the stack alone, which stands beside the word with the request. So does every
// function of a program that starts none.
func TestWhoIsAsked(t *testing.T) {
	const text = `package main

type Tree struct {
	left  *Tree?
	right *Tree?
}

func deep(n int) int {
	if n == 0 {
		return 0
	}
	return deep(n-1) + 1
}

func main() {
	t := Tree{left: new(Tree{}), right: none}
	STARTdeep(3)
	println(deep(4), t.left == none)
}
`
	asks := regexp.MustCompile(`%cb\.cell = sub i64 %cb\.last, ` + strconv.Itoa(rtir.StackLimit-1) + `\n.*\n  %cb\.limit = load atomic i64, ptr %cb\.kept monotonic, align 8 `)
	looks := regexp.MustCompile(`%cb\.cell = sub i64 %cb\.last, ` + strconv.Itoa(rtir.StackLeast-1) + `\n.*\n  %cb\.limit = load i64, ptr %cb\.kept `)
	single := regexp.MustCompile(`%cb\.cell = sub i64 %cb\.last, ` + strconv.Itoa(rtir.StackLimit-1) + `\n.*\n  %cb\.limit = load i64, ptr %cb\.kept `)
	for _, start := range []string{"go ", "_ = "} {
		ir := emitText(t, "asks.cb", strings.Replace(text, "START", start, 1), emit.Options{})
		seen := map[string]int{}
		for _, function := range strings.Split(ir, "\ndefine ")[1:] {
			body, _, _ := strings.Cut(function, "\n}")
			name := strings.SplitN(strings.SplitN(body, "@", 2)[1], "(", 2)[0]
			if !strings.Contains(body, "%cb.limit = ") {
				continue
			}
			from, _, _ := strings.Cut(name, ".")
			want := single
			switch {
			case start == "go " && from == "main":
				want = asks
			case start == "go ":
				want = looks
			}
			if !want.MatchString(body) || strings.Contains(body, "@cb.stack.ask") != (want == asks) {
				t.Errorf("%s: the check of `%s` is not the one that was expected:\n%s", start, name, body)
			}
			seen[from]++
		}
		if seen["main"] == 0 || seen["cb"] == 0 || start == "go " && seen["runtime"] == 0 {
			t.Errorf("%s: functions with a check are missing: %v", start, seen)
		}
		if got := strings.Contains(ir, "@cb.stack.ask("); got != (start == "go ") {
			t.Errorf("%s: that the routine which answers is there is %v", start, got)
		}
	}
}

// TestDeferredCallsAreKnown: a function that puts off small calls is small itself, and does not
// ask whether the stack has room. One that puts off a deep call, or itself, does.
func TestDeferredCallsAreKnown(t *testing.T) {
	ir := emitText(t, "deferred.cb", `package main

func bump(n inout int) {
	n++
}

func deep(n int) int {
	if n == 0 {
		return 0
	}
	return deep(n-1) + 1
}

func small(n inout int, twice bool) {
	defer bump(&n)
	if twice {
		defer bump(&n)
	}
}

func large(n inout int) {
	defer bump(&n)
	defer deep(n)
}

func itself(n int) {
	if n > 0 {
		defer itself(n - 1)
	}
}

func through(f func()) {
	defer f()
}

func main() {
	n := 0
	small(&n, true)
	large(&n)
	itself(4)
	through(func() { println("called") })
	println(n)
}
`, emit.Options{})
	all := definitions(ir)
	for name, asks := range map[string]bool{"main.bump": false, "main.deep": true, "main.small": false, "main.large": true, "main.itself": true, "main.through": true} {
		if all[name] == "" {
			t.Errorf("`%s` is not in the program", name)
		}
		if got := strings.Contains(all[name], "@cb.stack.over("); got != asks {
			t.Errorf("`%s` asks for room: %v, want %v\n%s", name, got, asks, all[name])
		}
	}
}

// TestLargeFrameAsksFirst: a function whose variables take much room is emitted as
// two. The one under its name asks whether the stack has the room before the frame
// exists, and the one that holds the frame is never merged into its caller, where the
// question would come too late. A function with a small frame stays one.
// TestFrameTooLargeIsNeverEntered: no stack holds 2 GiB of variables, and past 4 GiB a
// frame is not even laid out right on every target. A function that needs so much
// reports it whenever it is called, and the part that would hold the frame is not
// in the program at all. The account of the room cannot wrap to a small number.
func TestFrameTooLargeIsNeverEntered(t *testing.T) {
	ir := emitText(t, "frame.cb", `package main

type Block [1 << 28]int

type Wide [1 << 30][128]int

func big() int {
	var a Block
	a[0] = 1
	return a[0]
}

func wide() int {
	var a, b, c, d, e, f, g, h Wide
	a[0][0], b[0][0], c[0][0], d[0][0], e[0][0], f[0][0], g[0][0], h[0][0] = 1, 2, 3, 4, 5, 6, 7, 8
	return a[0][0] + b[0][0] + c[0][0] + d[0][0] + e[0][0] + f[0][0] + g[0][0] + h[0][0]
}

var grid [70000]int = fill()

func fill() [70000]int {
	var t [70000]int
	return t
}

func init() {
	var q [100000]int
	q[1] = grid[1]
	println(q[1])
}

func main() {
	println(len(grid))
	if len(grid) == 0 {
		println(big(), wide())
	}
}
`, emit.Options{})
	for _, want := range []string{
		"  call void @cb.stack.room(i64 2147483",
		"  call void @cb.stack.room(i64 8796093022",
		"\"`main.big` needs 2147483",
		"\"`main.wide` needs 8796093022",
		"\"`main.fill` needs 560000 bytes of stack",
		"\"`main.init` needs 8000",
		"\"setting the package variables needs 560000 bytes of stack",
	} {
		if !strings.Contains(ir, want) {
			t.Errorf("the IR does not hold %q", want)
		}
	}
	for _, name := range []string{"main.big", "main.wide"} {
		if body := strings.Split(definitions(ir)[name], "\n"); len(body) != 6 || !strings.HasPrefix(body[3], "  call void @cb.stack.room(") || body[4] != "  unreachable" {
			t.Errorf("`%s` does more than to report that no stack holds it:\n%s", name, strings.Join(body, "\n"))
		}
	}
	for _, line := range strings.Split(ir, "\n") {
		if strings.Contains(line, "alloca") && (strings.Contains(line, "[268435456 x i64]") || strings.Contains(line, "[1073741824 x [128 x i64]]")) {
			t.Errorf("a frame that is never entered is still in the program: %s", line)
		}
	}
	if strings.Contains(ir, "main.init.0` needs") || strings.Contains(ir, "$init` needs") {
		t.Error("a message names a function by a name the program does not have")
	}
}

func TestLargeFrameAsksFirst(t *testing.T) {
	ir := emitText(t, "frame.cb", `package main

type Table [20000]int

func (t Table) First() int { return t[0] }

type Firster interface{ First() int }

func big(n int) int {
	var a [100000]int
	a[n] = n
	return a[n]
}

func small(n int) int {
	var a [100]int
	a[n] = n
	return a[n]
}

func main() {
	var t Table
	var f Firster = t
	println(big(1), small(1), f.First())
}
`, emit.Options{})
	for _, want := range []string{
		"  call void @cb.stack.room(i64 8000",
		"\"`main.big` needs 8000",
		"\"a call of `main.Table.First` through an interface needs 160000 bytes of stack",
	} {
		if !strings.Contains(ir, want) {
			t.Errorf("the IR does not hold %q", want)
		}
	}
	all := definitions(ir)
	for name, asks := range map[string]string{"main.big": "  call void @cb.stack.room(i64 8000", "cb.thunk.0": "  call void @cb.stack.room(i64 160000, "} {
		body := strings.Split(all[name], "\n")
		if len(body) < 4 || !strings.Contains(body[0], ") noinline ") || !strings.HasPrefix(body[3], asks) {
			t.Errorf("`%s` does not ask first, in a function of its own:\n%s", name, strings.Join(body, "\n"))
		}
	}
	frames := 0
	for _, line := range strings.Split(ir, "\n") {
		if strings.HasPrefix(line, "define internal ") && strings.Contains(line, " @cb.frame.") {
			frames++
			if !strings.Contains(line, " noinline ") {
				t.Errorf("a function that holds a large frame may be merged into its caller: %s", line)
			}
		}
	}
	// big, main (it holds a Table and its copies), the method and its thunk.
	if frames < 3 {
		t.Errorf("%d functions were emitted in two parts, want at least big, main and the thunk", frames)
	}
	if strings.Contains(all["main.small"], "@cb.stack.room(") {
		t.Error("a function with a small frame asks for room")
	}
	if plain := emitText(t, "plain.cb", "package main\n\nfunc main() {\n\tprintln(1)\n}\n", emit.Options{}); strings.Contains(plain, "cb.stack") {
		t.Error("a program without a large frame carries the routines that ask for room")
	}
}
