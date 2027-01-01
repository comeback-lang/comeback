package build

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// heldName returns the name of a function of a package that comes with cb as the tests here write it, as in
// `sync.Mutex.Lock`, or "" for any other function.
func heldName(info check.Info, f check.Func) string {
	if f.Lit || f.Abstract || f.Of != 0 || !info.Packages[f.Pkg].OnDemand {
		return ""
	}
	name := info.Packages[f.Pkg].Path + "."
	if f.RecvType != types.Invalid {
		of, _, _ := strings.Cut(info.Types.Name(f.RecvType), "[")
		name += of[strings.LastIndex(of, ".")+1:] + "."
	}
	return name + f.Name
}

// TestEveryHeldFunctionAlone builds a program for each function and method that a package of cb offers, in which
// nothing else of the package is called. The checker reads the body of such a function only where the program
// reaches it, and of what that body reaches in turn; a program whose MIR names a function without a body is
// not built.
func TestEveryHeldFunctionAlone(t *testing.T) {
	data, err := os.ReadFile("testdata/held_calls.txt")
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]bool{}
	for _, part := range strings.Split(string(data), "-- ")[1:] {
		name, text, _ := strings.Cut(part, " --\n")
		calls[name] = true
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, on := range []target.Target{every[0], every[3], target.Wasm32} {
				if on.System == target.Wasm32.System && name == "sync.WaitGroup.Go" {
					continue // it starts a goroutine, and a module of WebAssembly has none
				}
				prog, found := load.Single(source.New("p.cb", text), on, load.NoReader{})
				named, file, diags := upToTypes(prog, found, on, true, false)
				if len(diags) > 0 {
					t.Fatalf("%s/%s:\n%s", on.System, on.Processor, rendered(file, diags))
				}
				read := false
				for fi, f := range named.info.Funcs {
					read = read || heldName(named.info, f) == name && !named.info.LeftOut(int32(fi))
				}
				if !read {
					t.Errorf("%s/%s: the program does not reach `%s`", on.System, on.Processor, name)
				}
				if diags := behindTypes(t, prog, named, on); len(diags) > 0 {
					t.Errorf("%s/%s:\n%s", on.System, on.Processor, rendered(file, diags))
				}
			}
		})
	}
	prog, found := load.Single(source.New("p.cb", importsAll), target.Native, load.NoReader{})
	named, file, diags := upToTypes(prog, found, target.Native, true, false)
	if len(diags) > 0 {
		t.Fatal(rendered(file, diags))
	}
	for _, f := range named.info.Funcs {
		name := heldName(named.info, f)
		if offered := regexp.MustCompile(`^[a-z/]+(\.[A-Z]\w*)+$`).MatchString(name); offered && !calls[name] {
			t.Errorf("testdata/held_calls.txt has no program that calls `%s`", name)
		}
	}
}

// behindTypes runs the passes behind the checker on a program whose types are right, as a build does, and
// returns what they find. The program is built whatever the checker has missed, so that is an error here.
func behindTypes(t *testing.T, prog load.Program, named understood, on target.Target) []diag.Diagnostic {
	t.Helper()
	named, lowered, diags := belowTypes(prog, nil, named, on, true, asked{}, true)
	if len(named.missed) > 0 {
		t.Errorf("the checker has missed what the program reaches:\n%s", strings.Join(named.missed, "\n"))
	}
	if len(diags) > 0 {
		return diags
	}
	_, diags = checked(lowered)
	return diags
}

// withStore loads a program that may import a package `store`, and a package `user` that imports it.
func withStore(t *testing.T, text string) (load.Program, []diag.Diagnostic) {
	t.Helper()
	const store = `package store

type File struct {
	lock lock
	size int
}

type lock struct {
	names []string
}

func (f inout File) cleanup() { f.size = 0 }

func (l inout lock) cleanup() { forget(&l.names) }

func forget(names inout var []string) { names = []string{} }

func Open() File { return File{lock: lock{names: []string{"a"}}, size: 3} }

func (f File) Size() int { return f.size }

type Maker func() File

type Opener interface{ Open() File }

type Slot struct{ V File? }

type Mark[T any] struct{ N int }

type Kept[T any] struct{ n int }

func (k Kept[T]) At() Mark[T] { return Mark[T]{N: k.n} }

type Kind int

func (k Kind) Error() string { return k.text() }

func (k Kind) text() string { return "kind" }

func (k Kind) Twice() int { return int(k) * 2 }

func Small(n int) int ! error {
	if n > 10 {
		return Kind(n)
	}
	return n
}
`
	const user = `package user

import "example.com/app/store"

func Size(f store.File) int { return f.Size() }

func Plain() int { return 1 }
`
	dir := t.TempDir()
	for name, text := range map[string]string{"cb.mod": "module example.com/app\n\ncb 0.1\n", "main.cb": text, "store/store.cb": store, "user/user.cb": user} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return load.Load([]string{dir}, target.Native)
}

// TestPackagesOfAProgramOnDemand reads the packages that the programs of tests/run bring with them as those that come with
// cb. None of their functions that a program reaches may be missed.
func TestPackagesOfAProgramOnDemand(t *testing.T) {
	mods, err := filepath.Glob("../../tests/run/*/cb.mod")
	if err != nil || len(mods) == 0 {
		t.Fatalf("no programs: %v", err)
	}
	eachOnDemand = true
	defer func() { eachOnDemand = false }()
	followed := 0
	for _, mod := range mods {
		prog, found := load.Load([]string{filepath.Dir(mod)}, target.Native)
		own := false
		for _, p := range prog.Packages {
			own = own || !p.Held && p.Name != "main"
		}
		if len(found) > 0 || !own {
			continue // it has a header of C, or one package
		}
		followed++
		named, file, diags := upToTypes(prog, found, target.Native, true, false)
		if len(diags) == 0 {
			diags = behindTypes(t, prog, named, target.Native)
		}
		if len(diags) > 0 {
			t.Errorf("%s:\n%s", filepath.Dir(mod), rendered(file, diags))
		}
	}
	if followed < 40 {
		t.Errorf("only %d programs have a package of their own", followed)
	}
}

// TestNoBodyIsMissed: the programs of tests/run in one file are read once. A body that the checker missed would make a build
// read the program a second time, which is right and takes longer.
func TestNoBodyIsMissed(t *testing.T) {
	paths, err := filepath.Glob("../../tests/run/*.cb")
	if err != nil || len(paths) < 1000 {
		t.Fatalf("%d programs: %v", len(paths), err)
	}
	sideBySide(t, paths, func(t *testing.T, path string) {
		prog, found := load.LoadWith([]string{path}, target.Native, headerReader{opts: Options{Target: target.Native}})
		named, file, diags := upToTypes(prog, found, target.Native, true, false)
		if named.right {
			named, _, diags = belowTypes(prog, found, named, target.Native, true, asked{}, true)
		}
		if diag.Failed(diags) {
			t.Fatal(rendered(file, diags))
		}
		if len(named.missed) > 0 {
			t.Errorf("the checker has missed what the program reaches:\n%s", strings.Join(named.missed, "\n"))
		}
	})
}

// TestTypesOfAPackageOnDemand has programs in which a cleanup method, or all methods of a type, belong to the program
// though no declaration of it names the type: another package does in a function that is not read, a function value or
// a method of an interface returns it, a raw pointer leads to it, or a type assertion looks for it.
func TestTypesOfAPackageOnDemand(t *testing.T) {
	eachOnDemand = true
	defer func() { eachOnDemand = false }()
	for _, c := range []struct{ what, text string }{
		{"a signature in a package between the two", "import \"example.com/app/user\"\n\nfunc main() { println(user.Plain()) }\n"},
		{"what a function value returns", "import \"example.com/app/store\"\n\nfunc run(hook sink store.Maker?) {\n\tif h := hook {\n\t\t_ = h()\n\t}\n}\n\nfunc main() { run(none) }\n"},
		{"what a method of an interface returns", "import \"example.com/app/store\"\n\nfunc run(from sink store.Opener?) {\n\tif o := from {\n\t\t_ = o.Open()\n\t}\n}\n\nfunc main() { run(none) }\n"},
		{"what a raw pointer leads to", "import (\n\t\"example.com/app/store\"\n\t\"unsafe\"\n)\n\nfunc reset(p unsafe.Ptr[store.Slot]) {\n\tunsafe {\n\t\tp.V = none\n\t}\n}\n\nfunc main() {}\n"},
		{"a package variable without a value", "import (\n\t\"example.com/app/store\"\n\t\"sync\"\n)\n\nvar pool sync.Mutex[[]store.File]\n\nfunc main() {}\n"},
		{"a parameter that takes a value over, and nothing else", "import \"example.com/app/store\"\n\nfunc gone(f sink store.File) {}\n\nfunc main() {}\n"},
		{"a member of a union that an interface fits for some type arguments", "import \"example.com/app/store\"\n\ntype Ints interface{ At() store.Mark[int] }\n\ntype None struct{ n int }\n\nfunc (n None) At() store.Mark[int] { return store.Mark[int]{N: n.n} }\n\ntype Held[T any] interface{ None | store.Kept[T] }\n\nfunc at[T any](h Held[T]) int {\n\tif i := &h.(Ints) {\n\t\treturn i.At().N\n\t}\n\treturn 0\n}\n\nfunc main() { println(at[int](None{n: 3})) }\n"},
		{"a type argument that only a cleanup method looks for", "import \"example.com/app/store\"\n\ntype Last[T any] struct{ v any }\n\nfunc (l inout Last[T]) cleanup() {\n\tswitch l.v.(type) {\n\tcase T:\n\t\tprintln(\"one\")\n\tdefault:\n\t}\n}\n\nfunc main() {\n\tl := Last[store.Kind]{v: 1}\n\tprintln(l.v == 1)\n}\n"},
		{"a method that the interface does not list", "import \"example.com/app/store\"\n\nfunc look(e error) bool {\n\tif k := e.(store.Kind) {\n\t\treturn int(k) > 0\n\t}\n\treturn false\n}\n\nfunc main() {\n\tif n := store.Small(1) {\n\t\tprintln(n)\n\t} else {\n\t\tprintln(look(err))\n\t}\n}\n"},
	} {
		prog, found := withStore(t, "package main\n\n"+c.text)
		named, file, diags := upToTypes(prog, found, target.Native, true, false)
		if len(diags) == 0 {
			diags = behindTypes(t, prog, named, target.Native)
		}
		if len(diags) > 0 {
			t.Errorf("%s:\n%s", c.what, rendered(file, diags))
		}
	}
}

// typeArgs is what stands between the name of a type and that of its method, as in `arena.Arena[string].Insert`.
var typeArgs = regexp.MustCompile(`\[[^\]]*\]`)

// TestBodyThatWasMissed leaves the body of one function out that the program does reach, as a mistake
// of the checker would: each time another part of cb asks for the function. It is seen, and the program is read again
// with every body.
func TestBodyThatWasMissed(t *testing.T) {
	const showsAnError = `package main

import "c"

func show(e error) { println(e.Error()) }

func main() {
	if text := c.NewText("a") {
		_ = text
	} else {
		show(err)
	}
}
`
	const passesOn = `package main

func main() {
	ch := make(chan int, 1)
	go func() { ch <- 1 }()
	println(<-ch or { 0 })
}
`
	const inArena = `package main

import "arena"

type Box[T unshared] struct {
	in arena.Arena[T]
}

func put[T unshared](b inout Box[T], v sink T) { b.in.Insert(v) }

func main() {
	var b Box[string]
	put(&b, "a")
}
`
	const closes = `package main

import "example.com/app/store"

func main() {
	open := store.Open()
	println(open.Size())
}
`
	eachOnDemand = true
	defer func() { eachOnDemand = false }()
	for _, c := range []struct{ what, missed, text string }{
		{"a function that the program names", "sync/atomic.Int64.Add", "package main\n\nimport \"sync/atomic\"\n\nfunc main() {\n\tvar n atomic.Int64\n\tn.Add(1)\n}\n"},
		{"a function that another one names", "sync.Once.do", "package main\n\nimport \"sync\"\n\nfunc main() {\n\tvar o sync.Once\n\to.Do(func() {})\n}\n"},
		{"a method with type parameters, in a function with its own", "arena.Arena.Insert", inArena},
		{"a method that an interface value calls", "c.ZeroByte.Error", showsAnError},
		{"a method of a value that nothing else of its package is called for", "c.ZeroByte.Error", "package main\n\nimport \"c\"\n\nfunc main() {\n\tvar e error = c.ZeroByte{}\n\tprintln(e.Error())\n}\n"},
		{"a cleanup method", "example.com/app/store.File.cleanup", closes},
		{"a cleanup method in a value that another one holds", "example.com/app/store.lock.cleanup", closes},
		{"a function that only a cleanup method names", "example.com/app/store.forget", closes},
		{"a function that lowering calls for a `go`", "runtime.start", passesOn},
		{"a function that lowering calls for `recover`", "runtime.recovered", "package main\n\nfunc main() {\n\tdefer func() { _ = recover() }()\n}\n"},
		{"a function that the emitter calls in every program", "runtime.failed", "package main\n\nfunc main() {}\n"},
		{"a function that the emitter calls where there are goroutines", "runtime.begin", passesOn},
		{"a function that the emitter calls where there are channels", "runtime.send", passesOn},
	} {
		prog, found := withStore(t, c.text)
		named, file, diags := upToTypes(prog, found, target.Native, true, false)
		if len(diags) > 0 {
			t.Fatalf("%s:\n%s", c.what, rendered(file, diags))
		}
		if diags := behindTypes(t, prog, named, target.Native); len(diags) > 0 {
			t.Fatalf("%s:\n%s", c.what, rendered(file, diags))
		}
		named, _, _ = upToTypes(prog, found, target.Native, true, false) // lowering has added to the tables of the other one
		missed := 0
		for i, f := range named.info.Funcs {
			if heldName(named.info, f) == c.missed && !f.Unread {
				named.info.Funcs[i].Unread = true
				missed++
			}
		}
		if missed != 1 {
			t.Fatalf("%s: %d functions of the program are `%s`", c.what, missed, c.missed)
		}
		named, lowered, diags := belowTypes(prog, found, named, target.Native, true, asked{}, true)
		said := typeArgs.ReplaceAllString(strings.Join(named.missed, "\n"), "")
		if !strings.Contains(said, "`"+c.missed+"`") {
			t.Errorf("%s: that the body of `%s` is missing was not seen: %v", c.what, c.missed, named.missed)
		}
		if len(diags) == 0 {
			_, diags = checked(lowered)
		}
		if len(diags) > 0 {
			t.Errorf("%s: read with every body, the program is refused:\n%s", c.what, rendered(file, diags))
		}
		for _, f := range lowered.Funcs {
			if f.Unread {
				t.Errorf("%s: `%s` has no body in what is built", c.what, f.Name)
			}
		}
	}
}
