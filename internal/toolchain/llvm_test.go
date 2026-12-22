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

// TestCIMatrixMatchesRange fails when a CI workflow tests a different set of LLVM
// versions than the range this package declares.
func TestCIMatrixMatchesRange(t *testing.T) {
	var want []int
	for v := MinLLVM; v <= MaxLLVM; v++ {
		want = append(want, v)
	}
	for _, path := range []string{"../../.github/workflows/ci.yml", "../../.github/workflows/macos.yml"} {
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
}
