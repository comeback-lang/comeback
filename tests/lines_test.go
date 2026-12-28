package tests

import (
	"debug/dwarf"
	"debug/elf"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/tests/golden"
)

// TestLines builds every run case without and with -O and reads its debug line
// information back, which clang leaves out without failing when something is wrong with
// it. The table names the files of the program as a panic names them, and no folder of
// this machine, and the debug information knows every line that the trace of a panic
// names: the two come from the compiler on separate ways.
//
// Without -O an address of the program stands at each such line. With -O a call may be
// inlined: no address stands at its line then, which is kept with the inlined function
// as the line of its call, where a debugger reads it for the frame. That counts as well.
func TestLines(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the line tables are read from ELF files")
	}
	run := runner(os.Getenv("CB_BIN"))
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	given := regexp.MustCompile(`(?m)^#line [0-9]+ "([^"]+)"`)
	// givenBy returns the names that the C files of a case give to files by `#line`, as a generator of
	// parsers does. Such a name is written as it stands.
	givenBy := func(c golden.Case) map[string]bool {
		names := map[string]bool{}
		if !c.Dir {
			return names
		}
		err := filepath.WalkDir(c.Source, func(path string, d os.DirEntry, err error) error {
			if err != nil || filepath.Ext(path) != ".c" {
				return err
			}
			text, err := os.ReadFile(path)
			for _, m := range given.FindAllStringSubmatch(string(text), -1) {
				names[m[1]] = true
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	named := regexp.MustCompile(`(?m)^  (?:at|called from) ([^ ]+\.cb):([0-9]+):[0-9]+`)
	// placesOf returns the places that the trace of a case names. A case that writes
	// nothing to its error output has no such file, and no trace.
	placesOf := func(c golden.Case) [][]string {
		trace, _ := os.ReadFile(c.Expect(".stderr"))
		return named.FindAllStringSubmatch(string(trace), -1)
	}
	// The test holds nothing to anything when it finds no place at all, whatever the
	// reason. That is asked of all the cases, since a part may hold none with a trace.
	found := 0
	for _, c := range cases {
		found += len(placesOf(c))
	}
	if found == 0 {
		t.Fatal("no trace of a run case names a line, so no line would be checked")
	}
	cases = inPart(part(t), cases)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			places := placesOf(c)
			for _, optimized := range []bool{false, true} {
				args, built := []string{"build"}, "without -O"
				if optimized {
					args, built = append(args, "-O"), "with -O"
				}
				bin := filepath.Join(t.TempDir(), "out")
				res, err := run(append(append(args, "-o", bin), c.Target()...))
				if err != nil || res.Exit != 0 {
					t.Fatalf("the build %s: %v, exit code %d\n%s", built, err, res.Exit, res.Stderr)
				}
				table, calls, problems := lineTable(bin, givenBy(c))
				for _, problem := range problems {
					t.Errorf("built %s: %s", built, problem)
				}
				for _, m := range places {
					line, _ := strconv.Atoi(m[2])
					switch {
					case table[m[1]][line]:
					case !optimized:
						t.Errorf("the trace names %s:%s, which no address of the program built %s is at", m[1], m[2], built)
					case !calls[m[1]][line]:
						t.Errorf("the trace names %s:%s, which no address of the program built %s is at, and no inlined call is made at", m[1], m[2], built)
					}
				}
			}
		})
	}
}

// lineTable returns the lines that the addresses of a program stand at, by file, the
// lines at which a call was inlined, by file, and what is wrong with its debug
// information. A name in given may be that of a file elsewhere.
func lineTable(path string, given map[string]bool) (map[string]map[int]bool, map[string]map[int]bool, []string) {
	table, calls, problems := map[string]map[int]bool{}, map[string]map[int]bool{}, []string{}
	file, err := elf.Open(path)
	if err != nil {
		return table, calls, []string{err.Error()}
	}
	defer file.Close()
	data, err := file.DWARF()
	if err != nil {
		return table, calls, []string{"the debug information cannot be read: " + err.Error()}
	}
	// shown returns the name of a file as a panic writes it.
	shown := func(name string) string {
		name = strings.TrimPrefix(name, "./")
		if (filepath.IsAbs(name) || strings.HasPrefix(name, "..")) && !given[name] {
			problems = append(problems, "a file is named "+strconv.Quote(name))
		}
		return name
	}
	add := func(to map[string]map[int]bool, name string, line int) {
		if to[name] == nil {
			to[name] = map[int]bool{}
		}
		to[name][line] = true
	}
	// The code of comeback is one unit, and each C file is one of its own.
	units, hasMain := 0, false
	var files []*dwarf.LineFile // of the compile unit being read
	reader := data.Reader()
	for {
		entry, err := reader.Next()
		if err != nil {
			return table, calls, append(problems, err.Error())
		}
		if entry == nil {
			break
		}
		name, _ := entry.Val(dwarf.AttrName).(string)
		switch entry.Tag {
		case dwarf.TagSubprogram:
			hasMain = hasMain || name == "main"
			continue
		case dwarf.TagInlinedSubroutine:
			// A call that was inlined: its line stands here. A row of the table has the
			// line only where other instructions of it are left.
			at, _ := entry.Val(dwarf.AttrCallFile).(int64)
			line, _ := entry.Val(dwarf.AttrCallLine).(int64)
			if at < 0 || int(at) >= len(files) || files[at] == nil {
				problems = append(problems, "an inlined call names the file "+strconv.FormatInt(at, 10)+", which the line table does not list")
			} else if line > 0 {
				add(calls, shown(files[at].Name), int(line))
			}
			continue
		case dwarf.TagCompileUnit:
		default:
			continue
		}
		if !strings.HasSuffix(shown(name), ".c") {
			units++
		}
		files = nil
		if dir, _ := entry.Val(dwarf.AttrCompDir).(string); dir != "." {
			problems = append(problems, "the folder of the build is written as "+strconv.Quote(dir))
		}
		lines, err := data.LineReader(entry)
		if err != nil || lines == nil {
			problems = append(problems, "the program has no line table")
			continue
		}
		var at dwarf.LineEntry
		for {
			if err := lines.Next(&at); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				problems = append(problems, err.Error())
				break
			}
			if at.EndSequence || at.File == nil {
				continue
			}
			add(table, shown(at.File.Name), at.Line)
		}
		files = lines.Files()
	}
	if units != 1 {
		problems = append(problems, "the program has "+strconv.Itoa(units)+" compile units, not one")
	}
	if !hasMain {
		problems = append(problems, "no subprogram is named main")
	}
	return table, calls, problems
}

// TestSymbolizer asks llvm-symbolizer, which comes with the LLVM that cb needs, where a
// function of a built program starts.
func TestSymbolizer(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the address is read from an ELF file")
	}
	tool, err := exec.LookPath("llvm-symbolizer")
	if err != nil {
		t.Skip("llvm-symbolizer is not installed")
	}
	bin := filepath.Join(t.TempDir(), "out")
	res, err := runner(os.Getenv("CB_BIN"))([]string{"build", "-o", bin, filepath.Join("run", "unwind")})
	if err != nil || res.Exit != 0 {
		t.Fatalf("the build: %v, exit code %d\n%s", err, res.Exit, res.Stderr)
	}
	file, err := elf.Open(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	symbols, err := file.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join("run", "unwind", "layers", "layers.cb"))
	if err != nil {
		t.Fatal(err)
	}
	before, _, found := strings.Cut(string(text), "\nfunc fifth(")
	if !found {
		t.Fatal("the program has no function fifth")
	}
	const name = "example.com/app/layers.fifth"
	want := "layers/layers.cb:" + strconv.Itoa(strings.Count(before, "\n")+2) + ":"
	for _, s := range symbols {
		if s.Name != name {
			continue
		}
		out, err := exec.Command(tool, "--obj="+bin, "0x"+strconv.FormatUint(s.Value, 16)).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := string(out); !strings.HasPrefix(got, name+"\n") || !strings.Contains(got, want) {
			t.Errorf("llvm-symbolizer says %q, and %q is meant", got, want)
		}
		return
	}
	t.Error("the program has no symbol " + name)
}
