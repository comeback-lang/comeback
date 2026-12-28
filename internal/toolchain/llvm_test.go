package toolchain

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestSupported(t *testing.T) {
	if Supported(MinLLVM-1) || !Supported(MinLLVM) || !Supported(MaxLLVM) || Supported(MaxLLVM+1) {
		t.Errorf("Supported disagrees with the range %d to %d", MinLLVM, MaxLLVM)
	}
}

// TestCIMatrixMatchesRange fails when the CI workflow tests a different set of LLVM
// versions than the range this package declares.
func TestCIMatrixMatchesRange(t *testing.T) {
	var want []int
	for v := MinLLVM; v <= MaxLLVM; v++ {
		want = append(want, v)
	}
	path := "../../.github/workflows/ci.yml"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the CI workflow: %v", err)
	}
	m := regexp.MustCompile(`(?m)^\s*llvm:\s*\[([^\]]*)\]`).FindSubmatch(data)
	if m == nil {
		t.Fatalf("%s has no `llvm: [...]` matrix line", path)
	}
	var got []int
	for _, field := range strings.Split(string(m[1]), ",") {
		n, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil {
			t.Fatalf("bad LLVM version %q in %s", field, path)
		}
		got = append(got, n)
	}
	if len(got) != len(want) {
		t.Fatalf("%s tests LLVM %v, the supported range is %v", path, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s tests LLVM %v, the supported range is %v", path, got, want)
		}
	}
}

// TestCIJobsHaveTheNewestLLVM fails when a job of the CI workflow that is not in the matrix, and that needs clang for
// the headers that programs import, does not install the newest LLVM of the range.
func TestCIJobsHaveTheNewestLLVM(t *testing.T) {
	path := "../../.github/workflows/ci.yml"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the CI workflow: %v", err)
	}
	for _, job := range []string{"editors", "proof"} {
		_, rest, found := strings.Cut(string(data), "\n  "+job+":\n")
		if !found {
			t.Errorf("%s has no job %s", path, job)
			continue
		}
		if at := regexp.MustCompile(`(?m)^  [a-z]`).FindStringIndex(rest); at != nil {
			rest = rest[:at[0]]
		}
		if !strings.Contains(rest, "\n      LLVM: "+strconv.Itoa(MaxLLVM)+"\n") || !strings.Contains(rest, "llvm.sh \"$LLVM\"") {
			t.Errorf("the job %s of %s does not install LLVM %d", job, path, MaxLLVM)
		}
	}
}
