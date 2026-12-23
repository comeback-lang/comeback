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

// TestLines builds every run case with -O and reads its debug line information back, which
// clang leaves out without failing when something is wrong with it. The table names the
// files of the program as a panic names them, and no folder of this machine, and it knows
// every line that the trace of a panic names: the two come from the compiler on separate
// ways.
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
	cases = inPart(part(t), cases)
	named := regexp.MustCompile(`(?m)^  (?:at|called from) ([^ ]+\.cb):([0-9]+):[0-9]+`)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			bin := filepath.Join(t.TempDir(), "out")
			res, err := run(append([]string{"build", "-O", "-o", bin}, c.Target()...))
			if err != nil || res.Exit != 0 {
				t.Fatalf("the build: %v, exit code %d\n%s", err, res.Exit, res.Stderr)
			}
			table, problems := lineTable(bin)
			for _, problem := range problems {
				t.Error(problem)
			}
			for _, m := range named.FindAllStringSubmatch(c.Expect(".stderr"), -1) {
				if line, _ := strconv.Atoi(m[2]); !table[m[1]][line] {
					t.Errorf("the trace names %s:%s, which no address of the program is at", m[1], m[2])
				}
			}
		})
	}
}

// lineTable returns the lines that the addresses of a program stand at, by file, and what
// is wrong with its debug information.
func lineTable(path string) (map[string]map[int]bool, []string) {
	table, problems := map[string]map[int]bool{}, []string{}
	file, err := elf.Open(path)
	if err != nil {
		return table, []string{err.Error()}
	}
	defer file.Close()
	data, err := file.DWARF()
	if err != nil {
		return table, []string{"the debug information cannot be read: " + err.Error()}
	}
	units, hasMain := 0, false
	reader := data.Reader()
	for {
		entry, err := reader.Next()
		if err != nil {
			return table, append(problems, err.Error())
		}
		if entry == nil {
			break
		}
		name, _ := entry.Val(dwarf.AttrName).(string)
		switch entry.Tag {
		case dwarf.TagSubprogram:
			hasMain = hasMain || name == "main"
			continue
		case dwarf.TagCompileUnit:
		default:
			continue
		}
		units++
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
			shown := strings.TrimPrefix(at.File.Name, "./")
			if filepath.IsAbs(shown) || strings.HasPrefix(shown, "..") {
				problems = append(problems, "a file is named "+strconv.Quote(shown))
			}
			if table[shown] == nil {
				table[shown] = map[int]bool{}
			}
			table[shown][at.Line] = true
		}
	}
	if units != 1 {
		problems = append(problems, "the program has "+strconv.Itoa(units)+" compile units, not one")
	}
	if !hasMain {
		problems = append(problems, "no subprogram is named main")
	}
	return table, problems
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
