package build

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// counting is a stand in for clang that writes a line for each thing it is asked for: a
// `c` for an object file, whose text is what CB_TEST_OBJECT holds, and an `l` for a
// link, whose executable is a copy of the object.
func counting(t *testing.T, version string, says string) (record string) {
	t.Helper()
	record = filepath.Join(t.TempDir(), "record")
	fakeClang(t, `if [ "$1" = "--version" ]; then echo '`+version+`'; exit 0; fi
if [ "$1" = "-###" ]; then echo '"clang" "-cc1"' "$CB_TEST_OPTIONS" "$@" >&2; exit 0; fi
kind=l; previous=; output=; object=
for arg; do
	if [ "$arg" = "-c" ]; then kind=c; fi
	if [ "$previous" = "-o" ]; then output=$arg; fi
	case "$arg" in *.o) object=$arg;; esac
	previous=$arg
done
echo $kind >> '`+record+`'
if [ $kind = c ]; then printf %s "$CB_TEST_OBJECT" > "$output"; [ -n "$CB_TEST_NO_SIZES" ] || : > "${output%.o}.su"; `+says+`; else cp "$object" "$output"; fi
`)
	return record
}

// ran returns what the stand in was asked for since the last call.
func ran(t *testing.T, record string) string {
	t.Helper()
	text, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(text), "\n", "")
}

// TestObjectOfTheSameIRIsReused follows the runs of clang over builds that change one
// thing at a time.
func TestObjectOfTheSameIRIsReused(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	t.Setenv(CacheVariable, cache)
	record := counting(t, "clang version 23.1.7", ":")
	source := filepath.Join(t.TempDir(), "p.cb")
	program := "package main\n\nfunc main() {\n\tprintln(1)\n}\n"

	step := func(name string, text string, opts Options, want string, object string) {
		t.Helper()
		if err := os.WriteFile(source, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		opts.Source, opts.Output = source, filepath.Join(t.TempDir(), "p")
		if said, ok := Build(opts); !ok || said != "" {
			t.Fatalf("%s: got ok=%v and\n%s", name, ok, said)
		}
		if got := ran(t, record); got != want {
			t.Errorf("%s: clang was run for %q, want %q", name, got, want)
		}
		if got, err := os.ReadFile(opts.Output); err != nil || string(got) != object {
			t.Errorf("%s: the executable is made of %q (%v), want %q", name, got, err, object)
		}
	}
	t.Setenv("CB_TEST_OBJECT", "one")
	step("the first build", program, Options{}, "cl", "one")
	t.Setenv("CB_TEST_OBJECT", "two")
	step("nothing changed", program, Options{}, "l", "one")
	step("a comment that moves no line", strings.Replace(program, "(1)", "(1) // one", 1), Options{}, "l", "one")
	step("--emit-ll and --emit-mir", program, Options{EmitLL: true, EmitMIR: true}, "l", "one")
	step("another program", strings.Replace(program, "(1)", "(2)", 1), Options{}, "cl", "two")
	step("-O", program, Options{Optimize: true}, "cl", "two")
	step("the first program again", program, Options{}, "l", "one")
	step("the sanitizer", program, Options{Sanitize: true}, "cl", "two")
	step("the sanitizer again", program, Options{Sanitize: true}, "cl", "two")
	t.Setenv("CB_TEST_OPTIONS", "-march=native")
	step("an option that cb did not give", program, Options{}, "cl", "two")
	t.Setenv("CB_TEST_OPTIONS", "")
	t.Setenv(CacheVariable, "off")
	step("turned off", program, Options{}, "cl", "two")
	t.Setenv(CacheVariable, cache)
	step("turned on again", program, Options{}, "l", "one")
	t.Setenv("CB_TEST_NO_SIZES", "1")
	three := strings.Replace(program, "(1)", "(3)", 1)
	step("clang says nothing of the frames", three, Options{}, "cl", "two")
	step("and is asked again", three, Options{}, "cl", "two")
	t.Setenv("CB_TEST_NO_SIZES", "")

	// A damaged file is no object, and the build that finds it writes it again.
	kept, err := host.ListFiles(filepath.Join(cache, "objects"))
	if err != nil || len(kept) != 4 {
		t.Fatalf("the cache holds %+v (%v), want four objects", kept, err)
	}
	for _, f := range kept {
		path := filepath.Join(cache, "objects", f.Name)
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, text[:len(text)-1], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	step("a damaged file", program, Options{}, "cl", "two")
	step("written again", program, Options{}, "l", "two")

	// An object under the name of another is no object either.
	kept, err = host.ListFiles(filepath.Join(cache, "objects"))
	if err != nil || len(kept) != 4 {
		t.Fatalf("the cache holds %+v (%v), want four objects", kept, err)
	}
	texts := []string{}
	for _, f := range kept {
		text, err := os.ReadFile(filepath.Join(cache, "objects", f.Name))
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(text))
	}
	for i, f := range kept {
		if err := os.WriteFile(filepath.Join(cache, "objects", f.Name), []byte(texts[(i+1)%len(texts)]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	step("objects that changed places", program, Options{}, "cl", "two")

	// Another clang, by what it says of itself, makes objects of its own.
	record = counting(t, "clang version 23.1.8", ":")
	step("another clang", program, Options{}, "cl", "two")
	// What clang had something to say about is not kept.
	record = counting(t, "clang version 23.1.9", "echo 'warning: something harmless' >&2")
	step("a warning", program, Options{}, "cl", "two")
	step("a warning again", program, Options{}, "cl", "two")

	// A directory that others can write in is not used, nor is a link to one.
	shared := t.TempDir()
	if err := os.Mkdir(filepath.Join(shared, "objects"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(shared, "objects"), 0o777); err != nil {
		t.Fatal(err)
	}
	linked := t.TempDir()
	if err := os.Symlink(filepath.Join(cache, "objects"), filepath.Join(linked, "objects")); err != nil {
		t.Fatal(err)
	}
	record = counting(t, "clang version 23.1.7", ":")
	for _, dir := range []string{shared, linked} {
		t.Setenv(CacheVariable, dir)
		step("a directory of others", program, Options{}, "cl", "two")
		step("a directory of others again", program, Options{}, "cl", "two")
	}

	// A place that cannot be written is no reason for a build to fail.
	t.Setenv(CacheVariable, source)
	step("no directory", program, Options{}, "cl", "two")
}

// TestCacheVariableIsAPath checks what cb says when the variable names no place.
func TestCacheVariableIsAPath(t *testing.T) {
	counting(t, "clang version 23.1.7", ":")
	for _, value := range []string{"OFF", "some/dir"} {
		t.Setenv(CacheVariable, value)
		text, ok, _ := buildHello(t, Options{})
		want := "error[E0304]: CB_CACHE does not say where to keep object files\n" +
			"note: CB_CACHE is set to `" + value + "`, which is neither `off` nor the full path of a directory\n" +
			"note: cb keeps the object files that clang makes, to use them again when the code has not changed; a path that starts from the current directory would name another place in every directory\n" +
			"help: set CB_CACHE to a full path, or to `off` to keep nothing, or unset it to use your cache directory\n" +
			"\ncb: found 1 error; run `cb explain E0304` to read more about it\n"
		if ok || text != want {
			t.Errorf("got ok=%v and\n%s\nwant\n%s", ok, text, want)
		}
	}
}

// TestReusedObjectMakesTheSameExecutable holds a build from a kept object, with the
// clang of this machine, to the build that ran clang and to one that keeps nothing.
func TestReusedObjectMakesTheSameExecutable(t *testing.T) {
	if _, diags := toolchain.FindClang(); len(diags) > 0 {
		t.Skip("no clang that cb supports")
	}
	dir := t.TempDir()
	source, output := filepath.Join(dir, "p.cb"), filepath.Join(dir, "p")
	if err := os.WriteFile(source, []byte("package main\n\nfunc main() {\n\tm := map[string]int{\"a\": 1}\n\tprintln(len(m), 1.5)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, optimize := range []bool{false, true} {
		cache := filepath.Join(t.TempDir(), "cache")
		first := ""
		for i, value := range []string{cache, cache, "off"} {
			t.Setenv(CacheVariable, value)
			if said, ok := Build(Options{Source: source, Output: output, Optimize: optimize}); !ok {
				t.Fatalf("the build failed:\n%s", said)
			}
			built, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = string(built)
			} else if string(built) != first {
				t.Errorf("optimize=%v: build %d made another executable", optimize, i+1)
			}
		}
		if kept, err := host.ListFiles(filepath.Join(cache, "objects")); err != nil || len(kept) != 1 {
			t.Errorf("optimize=%v: the cache holds %+v (%v), want one object", optimize, kept, err)
		}
	}
}

// TestKeptObjectsMakeRoom checks that the oldest files go, that a file left unfinished
// counts, and that nothing goes that cb did not write.
func TestKeptObjectsMakeRoom(t *testing.T) {
	t.Setenv(CacheVariable, filepath.Join(t.TempDir(), "cache"))
	o, diags := keptObjects()
	if len(diags) > 0 {
		t.Fatalf("got %+v", diags)
	}
	name := func(digit string) string { return strings.Repeat(digit, 64) }
	o.keep(name("a"), strings.Repeat("x", 1000), 1<<20)
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(o.dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("the directory is open to others: %v (%v)", info, err)
		}
	}
	write := func(file string, size int, age time.Duration) {
		path := filepath.Join(o.dir, file)
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, time.Now().Add(-age), time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write(host.TemporaryPrefix+"1", 1000, 9*time.Hour)
	write(host.TemporaryPrefix+"list", 5000, 99*time.Hour)
	write(name("b")+".o", 1000, 8*time.Hour)
	write("notes.txt", 5000, 99*time.Hour)
	write(name("G")+".o", 5000, 99*time.Hour)

	// 4000 bytes and what starts each file are too many for 4000: the two oldest go.
	o.keep(name("c"), strings.Repeat("y", 1000), 4000)
	left := []string{}
	files, err := host.ListFiles(o.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		left = append(left, f.Name)
	}
	want := []string{name("G") + ".o", name("a") + ".o", host.TemporaryPrefix + "list", name("c") + ".o", "notes.txt"}
	if strings.Join(left, " ") != strings.Join(want, " ") {
		t.Errorf("left are %q, want %q", left, want)
	}
	if object, found := o.find(name("a")); !found || object != strings.Repeat("x", 1000) {
		t.Errorf("the object that stayed is not found")
	}
	if _, found := o.find(name("b")); found {
		t.Errorf("the object that went is found")
	}
}
