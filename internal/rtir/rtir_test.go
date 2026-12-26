package rtir

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

var (
	defined  = regexp.MustCompile(`(?m)^define [^@]*@([A-Za-z0-9_.]+)\(`)
	called   = regexp.MustCompile(`call [^@(]*@([A-Za-z0-9_.]+)\(`)
	declared = regexp.MustCompile(`@([A-Za-z0-9_.]+)\(`)
	global   = regexp.MustCompile(`(?m)^@([A-Za-z0-9_.]+) = `)
	used     = regexp.MustCompile(`@([A-Za-z0-9_.]+)`)
)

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
	for _, on := range []target.Target{target.Native, target.Wasm32} {
		groupsAreComplete(t, Groups(on))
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
	for _, g := range append(Groups(target.Native), Groups(target.Wasm32)...) {
		for i, line := range strings.Split(g.Text, "\n") {
			if code, _, _ := strings.Cut(line, ";"); flag.MatchString(code) {
				t.Errorf("group %s, line %d: %s", g.Name, i+1, strings.TrimSpace(line))
			}
		}
	}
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
	ofRuntime := map[string]string{
		"uncomparable": "void @runtime.uncomparable({ ptr, i64, ptr }, i8)",
		"exhausted":    "void @runtime.exhausted()",
		"overflowed":   "void @runtime.overflowed(ptr, i64, i64, i64, i64, i64, i64, i64, ptr)",
	}
	module := func(groups []Group) string {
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
	assemble := func(name string, text string, flags []string) {
		dir := t.TempDir()
		path := filepath.Join(dir, name+".ll")
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		args := append([]string{"-Wno-override-module", "-c", "-o", filepath.Join(dir, name+".o"), path}, flags...)
		out, err := exec.Command(clang, args...).CombinedOutput()
		if err != nil {
			t.Errorf("clang does not accept %s: %v\n%s", name, err, out)
		}
	}
	// Reading IR for wasm32 needs only clang, not the WASI sysroot.
	for _, on := range []target.Target{target.Native, target.Wasm32} {
		flags := []string{}
		if on.Name != "" {
			flags = append(flags, "--target="+on.Name)
		}
		all := Groups(on)
		assemble("all", module(all), flags)
		for _, g := range all {
			within := map[string]bool{}
			reach(all, g.Name, within)
			subset := []Group{}
			for _, other := range all {
				if within[other.Name] {
					subset = append(subset, other)
				}
			}
			assemble(g.Name, module(subset), flags)
		}
	}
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
