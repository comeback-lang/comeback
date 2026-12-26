package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// padsIR is a function that runs a list of deferred calls while a panic goes through it.
// The calls stand in a loop, and the pad of the loop returns the panic of the call that
// ends it. In LLVM 22 and 23 the pass that irFlags leaves out moves a copy of the next
// call to the start of that pad, over the panic.
const padsIR = `declare i32 @personality()

define fastcc { ptr, i32 } @run(ptr %list, i1 %fits, i1 %more, ptr %newer, ptr %next, ptr %slot) personality ptr @personality {
entry:
  %record = alloca i8, i64 1, align 32
  %written = invoke i64 null(i32 0, ptr null, i64 0)
          to label %done unwind label %unwound

done:
  ret { ptr, i32 } zeroinitializer

unwound:
  %first = landingpad { ptr, i32 }
          cleanup
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
  invoke void null(ptr null, i64 0)
          to label %print unwind label %again

print:
  br i1 %fits, label %printed, label %spill

spill:
  ret { ptr, i32 } zeroinitializer

printed:
  br i1 %more, label %defers, label %deferred

defers:
  store i64 0, ptr %list, align 8
  store i64 0, ptr %slot, align 8
  br label %deferred

deferred:
  %call = phi ptr [ %next, %deferred ], [ null, %printed ], [ %newer, %defers ]
  invoke void null(ptr %call)
          to label %deferred unwind label %pad

pad:
  %panic = landingpad { ptr, i32 }
          cleanup
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
  ret { ptr, i32 } %panic

again:
  %second = landingpad { ptr, i32 }
          cleanup
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
          catch ptr null
  ret { ptr, i32 } %second
}
`

// TestPanicOfALandingPadIsKept checks that no landing pad begins by overwriting the
// register in which the panic is left for it, with the arguments that cb gives to clang.
func TestPanicOfALandingPadIsKept(t *testing.T) {
	clang, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang that cb supports")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "pads.ll")
	if err := os.WriteFile(path, []byte(padsIR), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Optimize: true}
	both, _, diags := clangFlags(opts)
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	// The code as it is: clang would find out that the function calls nothing, and leave
	// it out.
	args := joined(irFlags(opts), both, []string{"--target=x86_64-pc-linux-gnu", "-Xclang", "-disable-llvm-passes", "-S", "-o", filepath.Join(dir, "pads.s"), path})
	if said, err := exec.Command(clang.Path, args...).CombinedOutput(); err != nil {
		t.Skipf("clang cannot make code for x86-64: %s", said)
	}
	text, err := os.ReadFile(filepath.Join(dir, "pads.s"))
	if err != nil {
		t.Fatal(err)
	}
	begins := padBegins(string(text))
	if len(begins) != 3 {
		t.Fatalf("got %d landing pads, want 3, in:\n%s", len(begins), text)
	}
	for _, first := range begins {
		if strings.HasSuffix(first, ", %rax") {
			t.Errorf("a landing pad begins with `%s`, which overwrites the panic", first)
		}
	}
}

// padBegins returns the first instruction of every landing pad in the assembly of a
// program for x86-64, or "" for a pad with none before the next label.
func padBegins(assembly string) []string {
	pads := map[string]bool{}
	for _, m := range regexp.MustCompile(`\.uleb128 (\.Ltmp\d+)-\.Lfunc_begin\d+\s+#\s+jumps to`).FindAllStringSubmatch(assembly, -1) {
		pads[m[1]] = true
	}
	begins := []string{}
	lines := strings.Split(assembly, "\n")
	for i, line := range lines {
		label, _, found := strings.Cut(line, ":")
		if !found || !pads[label] {
			continue
		}
		first := ""
		if i+1 < len(lines) {
			first = strings.Join(strings.Fields(strings.TrimSpace(lines[i+1])), " ")
		}
		if strings.HasPrefix(first, ".") || strings.HasPrefix(first, "#") {
			first = ""
		}
		begins = append(begins, first)
	}
	return begins
}
