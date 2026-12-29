package header

import (
	"reflect"
	"slices"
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
		{"the name of another function, of which one says it behind it", "int work(int n);\nint other(int n) __asm__(PREFIX \"work\");", "work", "", "`other` has the name `work` for the linker"},
		{"the name of the second function behind a comma", "int first(int n), other(double x) __asm__(PREFIX \"work\");", "work", "", "`other` has the name `work` for the linker"},
		{"the name of another function with a sign as its number", "int other(int n) __asm__(PREFIX \"\\x77ork\");", "work", "", "`other` has the name `work` for the linker"},
		{"the name of another function in a pragma", "#pragma redefine_extname other @work\nint other(int n);", "work", "", "`other` has the name `work` for the linker"},
		{"a function that is declared in a body", "static inline int run(void) { extern int work(double x); return work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"a function that is declared in a body without the word", "static inline int run(void) { int work(double x); return work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"a second function that is declared in a body", "static inline int run(void) { extern int first(int n), work(double x); return work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"a function that is declared in a body behind a label", "static inline int run(void) { again: int work(double x); return work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"one behind a `case` and a second label", "static inline int run(int n) { switch (n) { case 1: again: int work(double x); return work(1); } return 0; }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"one whose type the body names", "static inline int run(void) { typedef double real; real work(real x); return (int)work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"one of 128 bits", "static inline int run(void) { __int128_t work(double x); return (int)work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"one that begins with a word of clang's own", "static inline int run(void) { __signed work(double x); return (int)work(1); }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"a variable whose `extern` stands behind a `const`", "static inline int run(void) { const extern int work; return work; }", "work", "", "`work` is declared in the body of a function only, where nothing can ask for it"},
		{"the name of another function in a body", "static inline int run(void) { extern int inner(double x) __asm__(PREFIX \"work\"); return inner(1); }", "work", "", "`inner` has the name `work` for the linker"},
		{"a parameter that is called in a product", "static inline int run(int (*work)(int n), int n) { n * work(n); return n; }", "work", "", ""},
		{"a variable of a body that is given a call", "int other(int n);\nstatic inline int run(int n) { int first = other(n), work = other(n); return first + work; }", "work", "", ""},
		{"a parameter whose type stands behind the brackets", "inline int run(count, work) int count, work; { return count + work; }", "work", "", ""},
		{"a function that keeps every register", "int work(int n) __attribute__((no_caller_saved_registers));", "work", "", "`work` is called in another way than the functions of C are"},
		{"a function that keeps no register", "int work(int n) __attribute__((no_callee_saved_registers));", "work", declared, ""},
		{"a field that is called in a body", "struct one { int (*work)(int n); };\nstatic inline int run(struct one *p) { p->work(1); return 0; }", "work", "", ""},
		{"a type of a function, with the word behind another", "int typedef work(int n);", "work", "", ""},
		{"a variable that is not to be used", "extern int work __attribute__((unavailable));", "work", "", "`work`" + cannot},
		{"a function by a type that is not to be used", "typedef int does(int n);\ndoes work __attribute__((unavailable));", "work", "", "`work`" + cannot},
		{"a second function that is not to be used", "int first(int n), work(int n) __attribute__((unavailable));", "work", "", "`work`" + cannot},
		{"a function under another name", "int work(int n) __asm__(PREFIX \"other\");", "work", "", ""},
	} {
		for _, triple := range triples {
			// The linker of macOS knows each function of C with a `_` before its name, and a label has to say so.
			prefix := ""
			if strings.Contains(triple, "-apple-") {
				prefix = "_"
			}
			m := madeWith(t, triple, "#define PREFIX \""+prefix+"\"\n"+strings.ReplaceAll(c.text, "@", prefix)+"\n", []string{}, []string{c.name})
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

// TestGivenWithAType: what a program cannot do with the fields of a type says nothing against a function that takes the
// address of one.
func TestGivenWithAType(t *testing.T) {
	const text = "typedef struct { int kind; union { int key; float x; } u; unsigned more : 3; } event;\nint work(const event *e);\n"
	for _, triple := range triples {
		m := madeWith(t, triple, text, []string{}, []string{"work"})
		if got := declarations(m); !strings.Contains(got, "extern func work(e unsafe.Ptr[event]) c.int\n") || len(m.Refused) == 0 {
			t.Errorf("on %s: got %q and %d fields that cannot be used", triple, got, len(m.Refused))
		}
		for _, r := range m.Refused {
			if r.ForC != "" {
				t.Errorf("on %s: `%s` is refused, since %s", triple, r.ForC, r.Message)
			}
		}
	}
}

// TestNeverReturns: a header says of a function that it never returns in several ways, and it counts where the function
// has the name for the linker, whether or not the program takes the function as well.
func TestNeverReturns(t *testing.T) {
	const header = `
_Noreturn void word(int n);
void attribute(int n) __attribute__((noreturn));
__attribute__((__noreturn__)) extern void in_front(int n);
[[noreturn]] void in_brackets(int n);
_Noreturn int with_result(int n);
void again(int n);
_Noreturn void again(int n);
_Noreturn void labelled(int n) __asm__(PREFIX "labelled");
void plain(int n);
_Noreturn void renamed(int n) __asm__(PREFIX "other");
_Noreturn static inline void inner(int n) { for (;;) {} }
void takes_one(__attribute__((noreturn)) void (*f)(void));
#include <stdnoreturn.h>
noreturn void macro(int n);
`
	never := []string{"word", "attribute", "in_front", "in_brackets", "with_result", "again", "labelled", "macro"}
	given := append(append([]string{}, never...), "plain", "renamed", "inner", "takes_one")
	for _, triple := range triples {
		prefix := ""
		if strings.Contains(triple, "apple") {
			prefix = "_"
		}
		for _, takes := range [][]string{{}, {"word", "labelled", "plain"}} {
			t.Run(triple+"/"+strings.Join(takes, ","), func(t *testing.T) {
				t.Parallel()
				if m := madeWith(t, triple, "#define PREFIX \""+prefix+"\"\n"+header, takes, given); !reflect.DeepEqual(m.Never, never) {
					t.Errorf("got %q, want %q", m.Never, never)
				} else if slices.Sort(m.Ends); !reflect.DeepEqual(m.Ends, slices.Sorted(slices.Values(never))) {
					t.Errorf("among those that the file declares, got %q, want %q", m.Ends, never)
				}
			})
		}
	}
}

// TestGivenBesideAnother: a name that the program takes from the header may mean something else there than the function
// that has it for the linker, and the function is compared all the same.
func TestGivenBesideAnother(t *testing.T) {
	for _, takes := range []string{"work", "other"} {
		// Whichever of the two the program takes, the other one is not compared.
		m := madeWith(t, triples[0], "int other(double x) __asm__(\"work\");\nint work(int n);\n", []string{takes}, []string{"work"})
		if len(m.Refused) != 1 || m.Refused[0].ForC != "work" {
			t.Errorf("two functions with one name for the linker, of which `%s` is taken: got %v", takes, m.Refused)
		}
	}
	if m := madeWith(t, triples[0], "int other(int n) __asm__(\"work\");\n", []string{"other"}, []string{"work"}); len(m.Refused) != 0 || declarations(m) != "//cb:symbol work\nextern func other(n c.int) c.int\n" {
		t.Errorf("one function with another name for the linker, which is taken: got %q and %v", declarations(m), m.Refused)
	}
	for _, c := range []struct{ says, text, takes, name, declares string }{
		{"a struct", "struct page { int n; };\nint struct_page(double x);", "struct_page", "struct_page", "//cb:symbol struct_page\nextern func struct_page_(x c.double) c.int\n"},
		{"a macro", "int level(double x);\n#define level 3", "level", "level", "//cb:symbol level\nextern func level_(x c.double) c.int\n"},
		{"a macro for another function", "int other(int n);\nint level(double x);\n#define level other", "level", "level", "//cb:symbol level\nextern func level_(x c.double) c.int\n"},
		{"a function with a `_` behind a keyword", "int range(int n);\nint range_(double x);", "range_", "range", "extern func range__(n c.int) c.int\n"},
		{"a name that comeback cannot write", "int two$words(int n);", "", "two$words", "//cb:symbol two$words\nextern func given(n c.int) c.int\n"},
	} {
		for _, triple := range triples {
			takes := []string{c.takes}
			if c.takes == "" {
				takes = []string{}
			}
			m := madeWith(t, triple, c.text+"\n", takes, []string{c.name})
			if got := declarations(m); !strings.Contains(got, c.declares) {
				t.Errorf("%s on %s: got %q, want %q in it", c.says, triple, got, c.declares)
			}
		}
	}
}
