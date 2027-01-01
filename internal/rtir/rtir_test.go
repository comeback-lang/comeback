package rtir

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/lldb"
)

var (
	defined  = regexp.MustCompile(`(?m)^define [^@]*@([A-Za-z0-9_.]+)\(`)
	called   = regexp.MustCompile(`call [^@(]*@([A-Za-z0-9_.]+)\(`)
	declared = regexp.MustCompile(`@([A-Za-z0-9_.]+)\(`)
	global   = regexp.MustCompile(`(?m)^@([A-Za-z0-9_.]+) = `)
	used     = regexp.MustCompile(`@([A-Za-z0-9_.]+)`)
)

// forms returns every form that the support routines have: for this machine and for WebAssembly,
// and here with threads and without, plain and with each of the sanitizers.
func forms() []target.Target {
	all := []target.Target{target.Native, target.Wasm32}
	for _, on := range []target.Target{target.Native, target.Native.Watch(target.NoRaces), target.Native.Watch(target.ProgramRaces), target.Native.Watch(target.AllRaces)} {
		if on.Watched {
			all = append(all, on)
		}
		on.Threads = true
		all = append(all, on)
	}
	return all
}

// named says which form of the routines is looked at.
func named(on target.Target) string {
	text := on.Shown()
	if on.Threads {
		text += " with threads"
	}
	if on.Watched {
		text += []string{", address sanitizer", ", races of the program", ", all races"}[on.Races]
	}
	return text
}

func names(re *regexp.Regexp, text string) map[string]bool {
	set := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		set[m[1]] = true
	}
	return set
}

// reach returns the names of a group and of every group it needs, directly or not.
func reach(all []Group, name string, seen map[string]bool) {
	if seen[name] {
		return
	}
	seen[name] = true
	for _, g := range all {
		if g.Name == name {
			for _, need := range g.Needs {
				reach(all, need, seen)
			}
		}
	}
}

// TestGroupsAreComplete checks the bookkeeping the emitter relies on: a group
// defines the routines it lists, and everything its text names is defined by the
// group, by a group it needs, or declared.
func TestGroupsAreComplete(t *testing.T) {
	for _, on := range forms() {
		t.Run(named(on), func(t *testing.T) { groupsAreComplete(t, Groups(on)) })
	}
}

func groupsAreComplete(t *testing.T, all []Group) {
	byName := map[string]Group{}
	for _, g := range all {
		if _, twice := byName[g.Name]; twice {
			t.Errorf("two groups are named %s", g.Name)
		}
		byName[g.Name] = g
	}
	owner := map[string]string{}
	for _, g := range all {
		for name := range names(defined, g.Text) {
			if other, twice := owner[name]; twice {
				t.Errorf("@%s is defined in the groups %s and %s", name, other, g.Name)
			}
			owner[name] = g.Name
		}
		for name := range names(global, g.Text) {
			owner[name] = g.Name
		}
	}
	for _, g := range all {
		own := names(defined, g.Text)
		for _, r := range g.Routines {
			if !own[r] {
				t.Errorf("group %s lists the routine %s and does not define it", g.Name, r)
			}
		}
		for _, need := range g.Needs {
			if _, ok := byName[need]; !ok {
				t.Errorf("group %s needs the group %s, which does not exist", g.Name, need)
			}
		}
		within := map[string]bool{}
		reach(all, g.Name, within)
		external := map[string]bool{}
		for _, d := range g.Declares {
			for name := range names(declared, d) {
				external[name] = true
			}
		}
		// A function of the package `runtime` comes with the group that says it calls it,
		// which can be one that this group needs.
		calls := map[string]bool{}
		for _, other := range all {
			for _, name := range other.Calls {
				calls["runtime."+name] = calls["runtime."+name] || within[other.Name]
			}
		}
		for _, name := range g.Calls {
			if !names(used, g.Text)["runtime."+name] {
				t.Errorf("group %s lists a call of `runtime.%s` and has none", g.Name, name)
			}
		}
		for name := range names(used, g.Text) {
			switch {
			case external[name], calls[name]:
			case name == "cb.functions": // the module has it: the records of the functions of the program
			case name == "cb.go.enter": // the module has it: the function that a goroutine begins with
			case owner[name] == "":
				t.Errorf("group %s uses @%s, which nothing defines or declares", g.Name, name)
			case !within[owner[name]]:
				t.Errorf("group %s uses @%s of the group %s without listing it as needed", g.Name, name, owner[name])
			}
		}
		for name := range external {
			if !names(used, g.Text)[name] {
				t.Errorf("group %s declares @%s and never uses it", g.Name, name)
			}
		}
	}
}

func TestSelectFollowsNeeds(t *testing.T) {
	list := func(groups []Group) string {
		got := []string{}
		for _, g := range groups {
			got = append(got, g.Name)
		}
		sort.Strings(got)
		return strings.Join(got, " ")
	}
	if got := list(Select(map[string]bool{}, target.Target{})); got != "" {
		t.Errorf("a program that calls nothing gets the groups %q", got)
	}
	if got, want := list(Select(map[string]bool{"cb.print.string": true}, target.Native)), "c.write out print"; got != want {
		t.Errorf("printing a string selects %q, want %q", got, want)
	}
	if got, want := list(Select(map[string]bool{"cb.map.entry": true}, target.Native)), "alloc c.calloc c.getentropy c.write hash map out"; got != want {
		t.Errorf("a map selects %q, want %q", got, want)
	}
}

// TestRoutinesNeverUseUndefinedArithmetic keeps the routines to the arithmetic the
// language defines: none of them may tell LLVM that an operation cannot overflow.
func TestRoutinesNeverUseUndefinedArithmetic(t *testing.T) {
	flag := regexp.MustCompile(`\b(nsw|nuw|exact)\b`)
	for _, on := range forms() {
		for _, g := range Groups(on) {
			for i, line := range strings.Split(g.Text, "\n") {
				if code, _, _ := strings.Cut(line, ";"); flag.MatchString(code) {
					t.Errorf("%s: group %s, line %d: %s", named(on), g.Name, i+1, strings.TrimSpace(line))
				}
			}
		}
	}
}

// ofRuntime declares the functions of the package `runtime` that a group may call. A program brings
// them.
var ofRuntime = map[string]string{
	"uncomparable": "void @runtime.uncomparable({ ptr, i64, ptr }, i8)",
	"exhausted":    "void @runtime.exhausted()",
	"leave":        "void @runtime.leave(i32)",
	"ready":        "void @runtime.ready(ptr)",
	"alone":        "void @runtime.alone()",
	"answer":       "void @runtime.answer(i64)",
	"overflowed":   "void @runtime.overflowed(ptr, i64, i64, i64, i64, i64, i64, i64, ptr)",
	"shutsGuard":   "i8 @runtime.shutsGuard()",
	"opensGuard":   "void @runtime.opensGuard()",
}

// module returns the text of a module with some groups of the routines and nothing else.
func module(t *testing.T, groups []Group) string {
	var b strings.Builder
	seen := map[string]bool{}
	for _, g := range groups {
		for _, d := range g.Declares {
			if !seen[d] {
				seen[d] = true
				b.WriteString("declare " + d + "\n")
			}
		}
	}
	for _, g := range groups {
		for _, name := range g.Calls {
			// A function of the package `runtime`, which the program brings.
			d, known := ofRuntime[name]
			if !known {
				t.Fatalf("the group %s calls `runtime.%s`, whose declaration this test does not know", g.Name, name)
			}
			if !seen[d] {
				seen[d] = true
				b.WriteString("declare " + d + "\n")
			}
		}
		b.WriteString(g.Text + "\n")
		if g.Name == "fatal" {
			b.WriteString("@cb.functions = external global i32\n")
		}
		if g.Name == "go" {
			b.WriteString("declare void @cb.go.enter()\n")
		}
	}
	return b.String()
}

// TestGroupsAssemble has clang read every group, alone with what it needs and all
// together. It is skipped where no clang is installed; the golden suite, which
// needs clang anyway, runs the routines for real.
func TestGroupsAssemble(t *testing.T) {
	clang := os.Getenv("CB_CLANG")
	if clang == "" {
		clang = "clang"
	}
	if _, err := exec.LookPath(clang); err != nil {
		t.Skip("no clang on this machine")
	}
	assemble := func(name string, text string, flags []string) {
		if out, err := reads(t, clang, text, flags); err != nil {
			t.Errorf("clang does not accept %s: %v\n%s", name, err, out)
		}
	}
	// Reading IR for wasm32 needs only clang, not the WASI sysroot.
	for _, on := range forms() {
		flags := []string{}
		if on.Name != "" {
			flags = append(flags, "--target="+on.Name)
		}
		all := Groups(on)
		assemble(named(on), module(t, all), flags)
		if on.Threads || on.Watched {
			continue // the groups that differ are few, and need most of the others
		}
		for _, g := range all {
			within := map[string]bool{}
			reach(all, g.Name, within)
			subset := []Group{}
			for _, other := range all {
				if within[other.Name] {
					subset = append(subset, other)
				}
			}
			assemble(g.Name, module(t, subset), flags)
		}
	}
}

// TestGroupsAssembleForOtherSystems has clang read the routines for the other systems that cb runs
// on. That needs nothing of those systems, only a clang that knows their processors.
func TestGroupsAssembleForOtherSystems(t *testing.T) {
	clang := os.Getenv("CB_CLANG")
	if clang == "" {
		clang = "clang"
	}
	if _, err := exec.LookPath(clang); err != nil {
		t.Skip("no clang on this machine")
	}
	for _, other := range []struct{ system, processor, triple string }{
		{"linux", "amd64", "x86_64-linux-gnu"},
		{"linux", "arm64", "aarch64-linux-gnu"},
		{"darwin", "amd64", "x86_64-apple-macosx14"},
		{"darwin", "arm64", "arm64-apple-macosx14"},
	} {
		t.Run(other.system+"/"+other.processor, func(t *testing.T) {
			t.Parallel()
			flags := []string{"--target=" + other.triple}
			if out, err := reads(t, clang, "define void @f() {\n  ret void\n}\n", flags); err != nil {
				t.Skipf("this clang does not know the processor: %s", out)
			}
			for _, on := range forms() {
				if on.WASI {
					continue
				}
				on.System, on.Processor = other.system, other.processor
				if out, err := reads(t, clang, module(t, Groups(on)), flags); err != nil {
					t.Errorf("clang does not accept the routines for %s: %v\n%s", named(on), err, out)
				}
			}
		})
	}
}

// TestNumbersOfFunctionsThatAsk: the number of a function reaches the routine that answers whole,
// also in a program with more functions than one instruction can name.
func TestNumbersOfFunctionsThatAsk(t *testing.T) {
	x86, arm := target.Target{Processor: "amd64"}, target.Target{Processor: "arm64"}
	watched := target.Target{Processor: "arm64", Watched: true}
	for _, c := range []struct {
		on     target.Target
		number string
		want   string
	}{
		{x86, "70001", `movl $1, %eax\0Acall ${0:P}", "s,i,`},
		{arm, "5", `"movz w9, #5\0Abl ${0:c}"`},
		{arm, "65535", `"movz w9, #65535\0Abl ${0:c}"`},
		{arm, "65536", `"movz w9, #0\0Amovk w9, #1, lsl #16\0Abl ${0:c}"`},
		{arm, "70001", `"movz w9, #4465\0Amovk w9, #1, lsl #16\0Abl ${0:c}"`},
		{watched, "70001", "notail call void @cb.stack.asked(i64 70001)"},
	} {
		if got := StackAsk(c.on, c.number); !strings.Contains(got, c.want) {
			t.Errorf("%s asks for %s with\n%s\nand not with\n%s", c.on.Processor, c.number, got, c.want)
		}
	}
}

// reads has clang make an object file of LLVM IR.
func reads(t *testing.T, clang string, text string, flags []string) (string, error) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.ll")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-Wno-override-module", "-c", "-o", filepath.Join(dir, "p.o"), path}, flags...)
	out, err := exec.Command(clang, args...).CombinedOutput()
	return string(out), err
}

// TestAllocating: the routines that may ask for memory are found from what the
// routines call, so that a new one is never forgotten.
func TestAllocating(t *testing.T) {
	asks := Allocating()
	for _, name := range []string{"cb.alloc", "cb.slice.make", "cb.slice.grow", "cb.slice.append", "cb.map.make", "cb.map.own", "cb.map.entry", "cb.map.grow"} {
		if !asks[name] {
			t.Errorf("%s is not listed as a routine that may ask for memory", name)
		}
	}
	for _, name := range []string{"cb.map.next", "cb.map.delete", "cb.map.clear", "cb.map.view", "cb.mistake", "cb.hash.word", "cb.out.flush"} {
		if asks[name] {
			t.Errorf("%s is listed as a routine that may ask for memory", name)
		}
	}
	// Every routine that calls cb.alloc directly is one of them.
	direct := regexp.MustCompile(`call ptr @cb\.alloc\(`)
	for _, g := range Groups(target.Native) {
		for _, part := range strings.Split(g.Text, "\ndefine ")[1:] {
			name := part[strings.Index(part, "@")+1 : strings.Index(part, "(")]
			if direct.MatchString(part) && !asks[name] {
				t.Errorf("%s calls cb.alloc and is not listed", name)
			}
		}
	}
}

// TestDebuggerFindsTheRegisters holds what the plug in for LLDB says of the stack of a goroutine that waits, which
// registers lie there and how large they are together, to what a switch does.
func TestDebuggerFindsTheRegisters(t *testing.T) {
	// The plug in writes the list as Python: `"x86_64": (["r15", ...], "rsp", 56)`.
	row := func(processor string) string {
		_, rest, is := strings.Cut(lldb.Text(), "SAVED = {\n")
		part, _, ends := strings.Cut(rest, "\n}\n")
		_, rest, has := strings.Cut(part, `"`+processor+`": (`)
		line, _, _ := strings.Cut(rest, "),\n")
		if !is || !ends || !has {
			t.Fatalf("the plug in has no registers for %s", processor)
		}
		return strings.TrimSuffix(line, "),")
	}
	names, pops := []string{}, regexp.MustCompile(`^pop %(\w+)$`)
	for _, line := range onX86.change {
		if m := pops.FindStringSubmatch(line); m != nil {
			names = append(names, `"`+m[1]+`"`)
		}
	}
	names = append(names, `"rip"`) // the address that `ret` goes back to
	if want, got := "["+strings.Join(names, ", ")+`], "rsp", `+strconv.Itoa(8*len(names)), row("x86_64"); got != want {
		t.Errorf("on x86-64 the plug in has\n%s\nand a switch leaves\n%s", got, want)
	}
	at, loads, size := map[string]string{}, regexp.MustCompile(`^ldp (x\d+), (x\d+), \[sp(?:, #(\d+))?\]$`), ""
	for _, line := range onArm64.change {
		if m := loads.FindStringSubmatch(line); m != nil {
			first, _ := strconv.Atoi("0" + m[3])
			at[m[1]], at[m[2]] = strconv.Itoa(first/8), strconv.Itoa(first/8+1)
		}
		if up, is := strings.CutPrefix(line, "add sp, sp, #"); is {
			size = up
		}
	}
	for i := range 12 { // x29 is the frame pointer, and x30 holds the address that `ret` goes back to
		if name := "x" + strconv.Itoa(19+i); at[name] != strconv.Itoa(i) {
			t.Errorf("on arm64 a switch leaves %s as number %s, and the plug in looks for it as number %d", name, at[name], i)
		}
	}
	if want, got := `["x%d" % i for i in range(19, 29)] + ["fp", "pc"], "sp", `+size, row("arm64"); got != want {
		t.Errorf("on arm64 the plug in has\n%s\nand expected is\n%s", got, want)
	}
}
