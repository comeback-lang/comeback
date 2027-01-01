package build

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/cold"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// TestApart holds the pass to which ways into a panic become functions, to what those are
// given, and to which functions are marked as rare or as small.
func TestApart(t *testing.T) {
	for _, c := range []struct {
		name string
		text string // the functions of the program besides main
		want string // those of them that have a mark, and the parts, with their parameters
	}{
		{"a copied value", `
func f(xs []int, i int) int {
	if i > 2 {
		panic("no " + string(i))
	}
	return xs[0]
}`, "f small, f.cold1(_0 i int)"},
		{"a constant text", `
func f(i int) int {
	if i > 2 {
		panic("too large")
	}
	return i
}`, "f small, f.cold1()"},
		{"a string, a window and a field of the receiver", `
type T struct{ name string }

func (t T) f(s string, xs []int) int {
	if len(xs) == 0 {
		panic(t.name + s + string(len(xs)))
	}
	return len(s)
}`, "T.f small, T.f.cold1(_0 t lent T, _1 s lent string, _2 xs lent []int)"},
		{"a value that takes many bytes goes by its place", `
func f(xs [9]int, i int) int {
	if i > 2 {
		panic("no " + string(xs[0]))
	}
	return i
}`, "f small, f.cold1(_0 xs ref [9]int)"},
		{"one that something else may write goes by its place", `
func g(n inout int) { n++ }

func f(xs sink [4]uint8, i int) int {
	a, b, c, d, e := i, i, i, i, i
	g(&a)
	p := &b
	g(&p)
	w := xs[:]
	h := func() { g(&c) }
	h()
	q, r := unsafe.Addr(&d), unsafe.Addr(&a)
	if i > 2 {
		panic("no " + string(a) + string(b) + string(c) + string(d) + string(e) + string(xs[0]))
	}
	if q == r {
		return 1
	}
	return len(w)
}`, "g small, f small, f.cold1(_0 a ref int, _1 b ref int, _2 c ref int, _3 d ref int, _4 xs ref [4]uint8, _5 e int)"},
		{"what a slice leads to is no part of it", `
func g(n inout int) { n++ }

func f(xs sink []int, i int) int {
	g(&xs[0])
	w := xs[1:]
	if i > 2 {
		panic("no " + string(len(xs)))
	}
	return len(w)
}`, "g small, f small, f.cold1(_0 xs lent []int)"},
		{"a part has the mark of its function", `
type T struct{ at int }

func (t inout T) f(i int) int {
	if i > 2 {
		panic("no " + string(i) + string(t.at))
	}
	return i
}`, "T.f small, T.f.cold1(_0 t ref T, _1 i int)"},
		{"one that is moved into the panic stays", `
type E struct{ of []int }

func f(e sink E, i int) int {
	if i > 2 {
		panic(e)
	}
	return i
}`, "f small"},
		{"a local that is written on the way stays", `
func f(i int) int {
	n := i
	if i > 2 {
		n++
		panic("no " + string(n))
	}
	return n
}`, "f small"},
		{"two ways that share their end stay", `
func f(i int) int {
	s := ""
	if i == 1 {
		s = "a"
	} else if i == 2 {
		return 0
	} else {
		s = "b"
	}
	panic(s)
}`, "f small"},
		{"a function that always panics", `
func f(i int) {
	panic("no " + string(i))
}

func g(i int) int {
	if i > 2 {
		f(i)
	}
	return i
}`, "f cold, g small"},
		{"a call of one that runs for ever leads to no panic", `
func serve(s string) {
	for {
		println(s)
	}
}

func f(i int) int {
	if i > 2 {
		serve("no " + string(i))
	}
	return i
}

func g(i int) {
	serve("no " + string(i))
}`, "f small, g small"},
		{"the text for one that always panics", `
func f(s string) {
	panic(s)
}

func g(i int) int {
	if i > 2 {
		f("no " + string(i))
	}
	return i
}`, "f cold, g small, g.cold1(_0 i int)"},
		{"one that runs for ever is not rare", `
func f(i int) {
	for {
		i++
		if i > 1000 {
			panic("no " + string(i))
		}
	}
}`, "f.cold1(_0 i int)"},
		{"one that recovers", `
func f(i int) (out int) {
	defer func() { recover() }()
	if i > 2 {
		panic("no " + string(i))
	}
	return i
}`, ""},
		{"one that recovers is no end", `
func f(s string) {
	defer func() { recover() }()
	panic(s)
}

func g(i int) int {
	if i > 2 {
		f("no " + string(i))
	}
	return i
}`, "g small"},
		{"one that puts off a call", `
func f(i int) {
	for {
		i++
		if i > 1000 {
			defer println("done")
			panic("no " + string(i))
		}
	}
}`, ""},
		{"a loop is not small", `
func f(xs []int) int {
	n := 0
	for x := range xs {
		n += x
	}
	return n
}`, ""},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			head := "package main\n"
			if strings.Contains(c.text, "unsafe.") {
				head += "\nimport \"unsafe\"\n"
			}
			program, diags := Middle(source.File{Path: "p.cb", Text: head + c.text + "\n\nfunc main() {}\n"})
			if len(diags) > 0 {
				t.Fatalf("the program is refused: %v", diags)
			}
			// Only the packages that come with cb mark a function with `//cb:nopreempt`.
			marked := strings.HasPrefix(c.name, "a part has the mark")
			for i := range program.Funcs {
				program.Funcs[i].NoPreempt = marked && program.Funcs[i].Name == "main.T.f"
			}
			apart := cold.Apart(program)
			got := []string{}
			for _, f := range apart.Funcs {
				if of := strings.HasPrefix(f.Name, "main.T.f"); of && f.NoPreempt != marked {
					t.Errorf("%s: the mark is %v", f.Name, f.NoPreempt)
				}
				name, ours := strings.CutPrefix(f.Name, "main.")
				if !ours || name == "main" || f.Made || strings.Contains(name, ".func") {
					continue
				}
				params := []string{}
				for i, at := range f.Params {
					l := f.Locals[at]
					how := ""
					if l.Ref {
						how = "ref "
					} else if l.Dependent {
						how = "lent "
					}
					params = append(params, "_"+strconv.Itoa(i)+" "+l.Name+" "+how+apart.Types.String(l.Type))
				}
				switch {
				case f.Part != "":
					got = append(got, name+"("+strings.Join(params, ", ")+")")
				case f.Cold:
					got = append(got, name+" cold")
				case f.Small:
					got = append(got, name+" small")
				}
			}
			if strings.Join(got, ", ") != c.want {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, ", "), c.want)
			}
			for _, problem := range mir.Verify(apart) {
				t.Error(problem)
			}
		})
	}
}

// TestApartIsVerified takes the ways into a panic out of every program of the golden suite that
// has one, and holds what comes of it to every pass of the verifier: a part is a function like
// any other, and what it frees, and what the function around it frees, is freed once.
func TestApartIsVerified(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "run", "*.cb"))
	if err != nil {
		t.Fatal(err)
	}
	const shards = 4
	var parts, marked [shards]int
	t.Run("suite", func(t *testing.T) {
		for shard := range shards {
			t.Run(strconv.Itoa(shard), func(t *testing.T) {
				t.Parallel()
				for i, path := range paths {
					if text, err := os.ReadFile(path); i%shards != shard || err != nil || !strings.Contains(string(text), "panic(") {
						continue
					}
					program, _, diags := analyze(Options{Source: path}, true)
					if len(diags) > 0 || program.Library {
						continue
					}
					apart := cold.Apart(program)
					scopes := map[string][]source.Span{}
					for _, f := range program.Funcs {
						scopes[f.Name] = f.Scopes
					}
					before := parts[shard] + marked[shard]
					for _, f := range apart.Funcs {
						if f.Part != "" {
							parts[shard]++
							if !slices.Equal(f.Scopes, scopes[f.Part]) {
								t.Errorf("%s: %s does not know the blocks of %s, by which a debugger tells variables of one name apart", filepath.Base(path), f.Name, f.Part)
							}
						} else if f.Cold {
							marked[shard]++
						}
					}
					if before == parts[shard]+marked[shard] {
						continue
					}
					problems := mir.Verify(apart)
					if len(problems) == 0 {
						problems = append(problems, mir.VerifyFrees(apart)...)
						problems = append(problems, mir.VerifyBorrows(apart)...)
					}
					for _, problem := range problems {
						t.Errorf("%s: %s", filepath.Base(path), problem)
					}
				}
			})
		}
	})
	if made, found := parts[0]+parts[1]+parts[2]+parts[3], marked[0]+marked[1]+marked[2]+marked[3]; made < 100 || found < 10 {
		t.Errorf("%d parts and %d functions that only lead to a panic: the suite has more", made, found)
	} else {
		t.Logf("%d parts, %d functions that only lead to a panic", made, found)
	}
}
