package emit_test

import (
	"regexp"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/target"
)

// TestSchedulerKnowsWhatTheProgramNeeds: the scheduler looks for goroutines that are kept on a thread only in a program
// that may have one, and for those that wait in C only in one that declares such a function. Both are numbers in the
// IR, so that the optimizer leaves out what they guard. A 0 too many would let a pinned goroutine go to another thread.
func TestSchedulerKnowsWhatTheProgramNeeds(t *testing.T) {
	for _, p := range []struct {
		name, text               string
		pins, waits, hasC, errno bool
	}{
		{"neither", "package main\n\nfunc main() {\n\tgo func() {}()\n}\n", false, false, false, false},
		{"a plain function of C", "package main\n\nimport \"c\"\n\nextern func abs(n c.int) c.int\n\nfunc main() {\n\tgo func() {}()\n\tunsafe { println(abs(1)) }\n}\n", false, false, true, true},
		{"Pin", "package main\n\nimport \"runtime\"\n\nfunc main() {\n\tgo func() {\n\t\truntime.Pin()\n\t}()\n}\n", true, false, false, false},
		{"Pin as a value", "package main\n\nimport \"runtime\"\n\nfunc main() {\n\tpin := runtime.Pin\n\tgo pin()\n}\n", true, false, false, false},
		{"a function with a name for C", "package main\n\nimport \"c\"\n\nextern func twice(n c.int) c.int {\n\treturn 2 * n\n}\n\nfunc main() {\n\tgo func() {}()\n}\n", false, false, false, false},
		{"a function that a C file may name", "package main\n\nimport \"c\"\n\n//cb:symbol app_twice\nextern func twice(n c.int) c.int {\n\treturn 2 * n\n}\n\nfunc main() {\n\tgo func() {}()\n}\n", true, false, false, false},
		{"a function whose address is taken", "package main\n\nimport \"c\"\n\nextern func twice(n c.int) c.int {\n\treturn 2 * n\n}\n\nfunc main() {\n\tvar f c.Func[func(c.int) c.int] = twice\n\tgo func() {}()\n\tunsafe { println(f(1)) }\n}\n", true, false, true, true},
		{"a function that may wait", "package main\n\nimport \"c\"\n\nextern blocking func usleep(n c.uint) c.int\n\nfunc main() {\n\tgo func() {}()\n\tunsafe { _ = usleep(1) }\n}\n", false, true, true, true},
		{"a library", "package main\n\n//cb:link m\nimport \"c\"\n\nfunc main() {\n\tgo func() {}()\n\tprintln(c.int(1))\n}\n", false, false, true, true},
		{"the number that it asks for", "package main\n\nimport \"c\"\n\nfunc main() {\n\tgo func() {}()\n\tprintln(c.Errno() == 0)\n}\n", false, false, false, true},
		{"the number that it sets", "package main\n\nimport \"c\"\n\nfunc main() {\n\tgo func() { c.SetErrno(1) }()\n}\n", false, false, false, true},
	} {
		t.Run(p.name, func(t *testing.T) {
			for _, on := range []target.Target{nativeOf("linux", "amd64"), nativeOf("darwin", "arm64")} {
				ir := emitText(t, "p.cb", p.text, emit.Options{Target: on})
				for name, want := range map[string]bool{"cb.go.keepsto": p.pins, "cb.go.waitslong": p.waits, "cb.go.hasc": p.hasC, "cb.go.useserrno": p.errno} {
					found := regexp.MustCompile(`define internal i8 @` + regexp.QuoteMeta(name) + `\(\)[^{]*\{\nentry:\n  ret i8 ([01])\n`).FindStringSubmatch(ir)
					if found == nil {
						t.Fatalf("no function `%s` in the program", name)
					}
					if got := found[1] == "1"; got != want {
						t.Errorf("`%s` says %v, want %v", name, got, want)
					}
				}
			}
		})
	}
}
