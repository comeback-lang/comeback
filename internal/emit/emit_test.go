package emit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// programs returns every program of the run suite.
func programs(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob("../../tests/run/*.cb")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no programs found: %v", err)
	}
	texts := map[string]string{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		texts[path] = string(data)
	}
	return texts
}

func emitText(t *testing.T, path string, text string, opts emit.Options) string {
	t.Helper()
	program, diags := build.Middle(source.New(path, text))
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

// TestIRKeepsToDefinedBehavior holds the IR of every run program to the rules that
// make it mean the same on every target and at every level of optimization.
func TestIRKeepsToDefinedBehavior(t *testing.T) {
	undefined := regexp.MustCompile(`\b(nsw|nuw|exact|undef)\b|= (fptosi|fptoui) `)
	// An operation whose second operand is not a constant.
	raw := regexp.MustCompile(`= (sdiv|srem|udiv|urem|shl|lshr|ashr) [^,]+, %`)
	for path, text := range programs(t) {
		ir := emitText(t, path, text, emit.Options{})
		code := own(ir)
		if strings.Contains(code, "target triple") || strings.Contains(code, "target datalayout") {
			t.Errorf("%s: the IR names a target", path)
		}
		// Integer arithmetic wraps, and a conversion from a float saturates: LLVM
		// must never be told that an overflow cannot happen.
		if m := undefined.FindString(code); m != "" {
			t.Errorf("%s: the IR uses `%s`, whose result is not always defined", path, m)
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
				t.Errorf("%s: `%s` stands without a guard:\n%s", path, m[1], strings.TrimSpace(line))
			}
		}
	}
}

func TestEmitIsDeterministic(t *testing.T) {
	for path, text := range programs(t) {
		first := emitText(t, path, text, emit.Options{})
		for i := 0; i < 3; i++ {
			if again := emitText(t, path, text, emit.Options{}); again != first {
				t.Fatalf("%s: two runs of the emitter give different IR", path)
			}
		}
	}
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

// TestSanitizeMarksEveryFunction: the sanitizer only watches the functions that are
// marked for it, and the support routines are where it is needed most.
func TestSanitizeMarksEveryFunction(t *testing.T) {
	for path, text := range programs(t) {
		ir := emitText(t, path, text, emit.Options{Sanitize: true})
		for _, line := range strings.Split(ir, "\n") {
			if strings.HasPrefix(line, "define ") && !strings.HasSuffix(line, " sanitize_address {") {
				t.Fatalf("%s: a function is not marked for the sanitizer: %s", path, line)
			}
		}
		if plain := emitText(t, path, text, emit.Options{}); strings.Contains(plain, "sanitize_address") {
			t.Fatalf("%s: a build without the sanitizer is marked for it", path)
		}
	}
}

// TestEveryCutBuilds runs the whole front end on every test program cut at every
// byte. Most cuts are not programs, and the few that are (a program that ends early
// and still makes sense) must go all the way to LLVM IR: the passes after the checker
// have no way to report a program they cannot handle, so they must handle every
// program the checker accepts, and the verifier must find nothing wrong with what
// they make of it.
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
	built := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		last := ""
		for cut := 0; cut <= len(text); cut++ {
			program, diags := build.Middle(source.New(path, text[:cut]))
			if len(diags) != 0 {
				if diags[0].Code == "E0305" && diags[0].Message != last {
					last = diags[0].Message
					t.Errorf("%s cut at byte %d: %s\n  %s", path, cut, diags[0].Message, strings.Join(diags[0].Notes, "\n  "))
				}
				continue
			}
			if ir := emit.Emit(program, emit.Options{}); !strings.Contains(ir, "define i32 @main()") {
				t.Errorf("%s cut at byte %d: the IR has no entry point", path, cut)
			}
			built++
		}
	}
	if built < 100 {
		t.Errorf("only %d cuts of %d programs were built; the test checks too little", built, len(paths))
	}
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
				if want := "panic: cb made a mistake in main.main: "; !strings.HasPrefix(stderr.String(), want) {
					t.Errorf("%s: standard error is %q, want it to start with %q", level, stderr.String(), want)
				}
			}
		})
	}
}

// TestSecondCheckIsAtEveryUse looks at the IR of every run program: each address
// computed from an index that is not a constant is preceded by a comparison that
// leaves to the block of the second check.
func TestSecondCheckIsAtEveryUse(t *testing.T) {
	// The element of a slice or a string at a variable index: the pointer to the
	// elements was loaded, then indexed with a value.
	indexed := regexp.MustCompile(`^  %t\d+ = getelementptr inbounds .*, ptr %t\d+, i64 %t\d+$`)
	checked := 0
	for path, text := range programs(t) {
		lines := strings.Split(own(emitText(t, path, text, emit.Options{})), "\n")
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
			if !guarded {
				t.Errorf("%s: an address is computed from an index without the second check before it:\n%s", path, line)
			}
			checked++
		}
	}
	if checked < 100 {
		t.Errorf("only %d indexed addresses were found in the run suite; the pattern no longer matches what the emitter writes", checked)
	}
}
