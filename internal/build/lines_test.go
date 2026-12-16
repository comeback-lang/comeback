package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// TestDroppedLinesAreAMistake takes the location from one call. clang then leaves all debug
// information out and succeeds, so the build has to know what it says about that.
func TestDroppedLinesAreAMistake(t *testing.T) {
	clang, missing := toolchain.FindClang()
	if len(missing) > 0 {
		t.Skip("no clang that cb supports")
	}
	program, diags := Middle(source.New("main.cb", `package main

type Res struct{ name string }

func (r inout Res) cleanup() { println("free", r.name) }

func work(n int) int { return n + 1 }

func main() {
	r := Res{name: "r"}
	println(work(1), r.name)
}
`))
	if len(diags) > 0 {
		t.Fatal(diags[0].Message)
	}
	right := emit.Emit(program, emit.Options{Lines: true})
	call := regexp.MustCompile(`((?:call|invoke) void @main\.work\(.*), !dbg ![0-9]+`)
	cases := []struct {
		name string
		ir   string
		lost bool
	}{
		{"as it is", right, false},
		{"a call without a location", call.ReplaceAllString(right, "$1"), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.lost && c.ir == right {
				t.Fatal("nothing was taken from the module")
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "main.ll")
			if err := os.WriteFile(path, []byte(c.ir), 0o644); err != nil {
				t.Fatal(err)
			}
			said, err := exec.Command(clang.Path, "-Wno-override-module", "-O2", "-c", "-o", filepath.Join(dir, "main.o"), path).CombinedOutput()
			if err != nil {
				t.Skipf("clang refuses it, which the build reports: %s", said)
			}
			if lost := dropped(string(said)); (lost != "") != c.lost {
				t.Errorf("the build finds %q in what clang said:\n%s", lost, strings.TrimSpace(string(said)))
			}
		})
	}
}
