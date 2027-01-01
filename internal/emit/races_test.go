package emit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/target"
)

// TestRacesOnMac compiles for macOS what the thread sanitizer is told there. A report is looked at only in a program
// with goroutines: in every other one each thread is the one that the sanitizer knows. And a thread has touched the
// block of what it has for itself before it can be asked for it in the middle of a report.
func TestRacesOnMac(t *testing.T) {
	clang := findClang(t)
	const report, touched = "@_ZN6__tsan8OnReportEPKNS_10ReportDescEb(", "store volatile i8 0, ptr %apart"
	for _, p := range []struct {
		name, text string
		goes       bool
	}{
		{"with goroutines", "package main\n\nimport \"c\"\n\nextern func abs(n c.int) c.int\n\nfunc main() {\n\tgo func() {\n\t\tunsafe { println(abs(1)) }\n\t}()\n\tprintln(c.Errno())\n}\n", true},
		{"without", "package main\n\nimport \"c\"\n\nextern func abs(n c.int) c.int\n\nfunc main() {\n\tunsafe { println(abs(1)) }\n}\n", false},
	} {
		for _, races := range []target.Races{target.ProgramRaces, target.AllRaces} {
			for _, on := range []struct{ processor, triple string }{{"arm64", "arm64-apple-macosx14"}, {"amd64", "x86_64-apple-macosx14"}} {
				ir := emitText(t, "p.cb", p.text, emit.Options{Target: nativeOf("darwin", on.processor), Races: races})
				if got := strings.Contains(ir, report); got != p.goes {
					t.Errorf("%s, %s: looks at reports: %v, want %v", p.name, on.triple, got, p.goes)
				}
				if got := strings.Count(ir, touched); p.goes && got != 2 || !p.goes && got != 0 {
					t.Errorf("%s, %s: the block of a thread is touched in %d places", p.name, on.triple, got)
				}
				if !strings.Contains(ir, `c"halt_on_error=1:abort_on_error=0\00"`) {
					t.Errorf("%s, %s: a race ends the program with a signal", p.name, on.triple)
				}
				assembled(t, clang, on.triple, ir)
			}
		}
	}
	ir := emitText(t, "p.cb", "package main\n\nfunc main() {\n\tgo func() {}()\n}\n", emit.Options{Target: nativeOf("linux", "amd64"), Races: target.ProgramRaces})
	if strings.Contains(ir, touched) || strings.Contains(ir, "abort_on_error") || !strings.Contains(ir, report) {
		t.Error("Linux is told what macOS is")
	}
}

// assembled has clang make an object file of LLVM IR for a target, watched by the thread sanitizer.
func assembled(t *testing.T, clang string, triple string, ir string) {
	t.Helper()
	ll := filepath.Join(t.TempDir(), "p.ll")
	if err := os.WriteFile(ll, []byte(ir), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, "--target="+triple, "-Wno-override-module", "-fsanitize=thread", "-c", "-o", ll+".o", ll).CombinedOutput(); err != nil {
		t.Errorf("clang for %s: %v\n%s", triple, err, out)
	}
}

// nativeOf returns the target that cb has on a machine with that system and processor.
func nativeOf(system string, processor string) target.Target {
	on := target.Native
	on.System, on.Processor = system, processor
	return on
}
