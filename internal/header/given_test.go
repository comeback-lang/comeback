package header

import (
	"strings"
	"testing"
)

// TestGiven: a header declares a name that a function of the program has for C. It becomes a declaration, so that the two
// are compared, or a reason why they cannot be, and nothing where the header means no function of the linker by it.
func TestGiven(t *testing.T) {
	const cannot = " is declared in a way in which clang gives out no address of it"
	declared := "extern func work(n c.int) c.int\n"
	for _, c := range []struct {
		says, text, name  string
		declares, refuses string
	}{
		{"a function", "int work(int n);", "work", declared, ""},
		{"a function that is not there", "int other(int n);", "work", "", ""},
		{"a function with a body", "inline int work(int n) { return n; }", "work", declared, ""},
		{"a keyword of comeback", "int range(int n);", "range", "//cb:symbol range\nextern func range_(n c.int) c.int\n", ""},
		{"a macro in front of a function", "int work(int n);\n#define work other", "work", declared, ""},
		{"a macro alone", "int other(int n);\n#define work other", "work", "", ""},
		{"a macro with parameters", "int work(int n);\n#define work(n) other(n)", "work", declared, ""},
		{"a macro whose text changes", "int work(int n);\n#define work __LINE__", "work", declared, ""},
		{"a type", "typedef int (*work)(int n);", "work", "", ""},
		{"a struct", "struct work { int n; };", "struct_work", "", ""},
		{"a constant", "enum { work = 3 };", "work", "", ""},
		{"a function of this file", "static inline int work(int n) { return n; }", "work", "", ""},
		{"a function of this file, declared before", "static int work(int n);\nint work(int n) { return n; }", "work", "", ""},
		{"a function of this file that has no address", "static int work(int n) __attribute__((unavailable));", "work", "", ""},
		{"a variable of this file", "static int work = 3;", "work", "", ""},
		{"a variable of this file behind another", "static int first, work;", "work", "", ""},
		{"a parameter that is an array", "int work(int n, int x[static 4]) { return n + x[0]; }", "work", "extern func work(n c.int, x unsafe.Ptr[c.int]) c.int\n", ""},
		{"no parameters", "int work();", "work", "", "`work` is declared without its parameters"},
		{"a type that comeback has not", "_Complex double work(_Complex double z);", "work", "", "`work` takes or returns a `_Complex` number, for which comeback has no type"},
		{"a variable", "extern int work;", "work", "", "`work` is a variable"},
		{"a variable that is constant", "extern const int work;", "work", "", "`work` is a variable"},
		{"a function that is not to be used", "int work(int n) __attribute__((unavailable));", "work", "", "`work`" + cannot},
		{"a word that is forbidden", "int work(int n);\n#pragma GCC poison work", "work", "", "`work`" + cannot},
		{"the name of another function", "int other(int n) __asm__(PREFIX \"work\");", "work", "", "`other` has the name `work` for the linker"},
		{"the name of another function in two texts", "int other(int n) __asm(PREFIX \"wo\" \"rk\");", "work", "", "`other` has the name `work` for the linker"},
		{"its own name once more", "int work(int n) __asm__(PREFIX \"work\");", "work", declared, ""},
		{"a function under another name", "int work(int n) __asm__(PREFIX \"other\");", "work", "", ""},
	} {
		for _, triple := range triples {
			prefix := "#define PREFIX \"\"\n"
			if strings.Contains(triple, "-apple-") {
				prefix = "#define PREFIX \"_\"\n"
			}
			m := madeWith(t, triple, prefix+c.text+"\n", []string{}, []string{c.name})
			refuses := ""
			for _, r := range m.Refused {
				refuses += r.Message
				if r.ForC != c.name {
					t.Errorf("%s on %s: the reason stands for `%s`", c.says, triple, r.ForC)
				}
			}
			if got := declarations(m); got != c.declares || refuses != c.refuses {
				t.Errorf("%s on %s: got %q and %q, want %q and %q", c.says, triple, got, refuses, c.declares, c.refuses)
			}
		}
	}
}
