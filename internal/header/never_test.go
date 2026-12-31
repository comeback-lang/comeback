package header

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// neverOf returns the pointers of which a header says that the function behind them never returns, among what a program
// takes from it or declares by hand, and whether clang was asked for them.
func neverOf(t *testing.T, triple string, text string, byHand []string, written ...string) ([]string, bool) {
	t.Helper()
	a := askedOf(t, triple, text, written, []string{})
	if !a.scan.AsksNever() {
		return []string{}, false
	}
	list := Nevers(a.names, byHand, a.ir, a.refused, a.scan, "cb_h1")
	asking, first := AskNever(`"h.h"`, list)
	a.write("a.c", asking)
	_, said := a.clang("-fsyntax-only", "a.c")
	answers := map[int]string{}
	for _, line := range strings.Split(said, "\n") {
		if parts := strings.SplitN(line, ":", 5); len(parts) == 5 && parts[0] == "a.c" && parts[3] == " error" {
			at, _ := strconv.Atoi(parts[1])
			answers[at-first] = strings.TrimSpace(parts[4])
		}
	}
	questions := 0
	for _, n := range list {
		if n.of != "" {
			questions++
		}
	}
	if len(answers) != questions {
		t.Errorf("on %s: %d answers to %d questions:\n%s", triple, len(answers), questions, said)
	}
	scan := a.scan.WithNever(list, answers)
	if kept := a.scan.WithChanges("1 2 " + scan.Changes()); kept.Changes() != scan.Changes() {
		t.Errorf("kept as `%s`, and read as `%s`", scan.Changes(), kept.Changes())
	}
	return scan.NeverGiven(), true
}

// TestNever: a header says of the function behind a pointer that it never returns, wherever C lets it say so.
func TestNever(t *testing.T) {
	for _, c := range []struct {
		says, text, takes string // a name behind a `+` is declared by hand
		never             []string
	}{
		{"a parameter", "void each(int n, __attribute__((noreturn)) void (*fail)(int));", "each", []string{"each(1)"}},
		{"a parameter, behind it", "void each(void (*fail)(int) __attribute__((noreturn)), int n);", "each", []string{"each(0)"}},
		{"a parameter, inside of its brackets", "void each(int n, void (__attribute__((__noreturn__)) *fail)(int));", "each", []string{"each(1)"}},
		{"a parameter, in the brackets of C23", "void each(int n, [[gnu::noreturn]] void (*fail)(int));", "each", []string{"each(1)"}},
		{"a parameter, in these brackets, behind an attribute of the function", "__attribute__((cold)) void each(int n, [[gnu::noreturn]] void (*fail)(int));", "each", []string{"each(1)"}},
		{"a parameter that is written as a function", "void each(int n, __attribute__((noreturn)) void fail(int));", "each", []string{"each(1)"}},
		{"one of three parameters", "typedef void (*end)(int, const char *) __attribute__((noreturn));\nvoid each(void (*step)(int, void (*)(int)), end fail, void (*done)(void));", "each", []string{"each(1)"}},
		{"a typedef for a function", "typedef void end(int) __attribute__((noreturn));\nvoid each(end *fail, end stop);", "each", []string{"each(0)", "each(1)"}},
		{"a typedef that nothing takes", "typedef void end(int) __attribute__((noreturn));\nvoid each(void (*step)(int));", "each", []string{}},
		{"a pointer that never changes", "typedef void (*end)(int) __attribute__((noreturn));\nvoid each(const end fail, end const *list);", "each", []string{"each(0)", "each(1)*"}},
		{"what a function returns", "typedef void (*end)(int) __attribute__((noreturn));\nend handler(int n);\nvoid (*plain(int n))(int);", "handler plain", []string{"handler()"}},
		{"what a function returns that takes such a pointer", "typedef void (*end)(int) __attribute__((noreturn));\nend swap(end now);\nvoid (*other(end now))(int);", "swap other", []string{"other(0)", "swap()", "swap(0)"}},
		{"the function itself, which takes a plain pointer", "typedef int number;\n__attribute__((noreturn)) void stop(void (*last)(void));\nvoid run(void (*step)(void), __attribute__((noreturn)) void (*fail)(void));", "stop run", []string{"run(1)"}},
		{"a parameter of such a pointer", "void each(void (*step)(__attribute__((noreturn)) void (*)(int)));", "each", []string{"each(0)(0)"}},
		{"what such a pointer returns", "typedef void (*end)(int) __attribute__((noreturn));\nvoid each(end (*pick)(int));", "each", []string{"each(0)()"}},
		{"a parameter that leads to such a pointer", "typedef void (*end)(int) __attribute__((noreturn));\nend *place(end list[2], end **far);", "place", []string{"place()*", "place(0)*", "place(1)**"}},
		{"a typedef with the attribute in front", "__attribute__((noreturn)) typedef void (*end)(int);\nvoid each(end fail);", "each", []string{"each(0)"}},
		{"a typedef with the attribute between its words", "typedef __attribute__((noreturn)) void (*end)(int);\nvoid each(end fail);", "each", []string{"each(0)"}},
		{"the type of a function that never returns", "void stop(int n) __attribute__((noreturn));\nvoid each(__typeof__(stop) *fail, __typeof__(&stop) last);", "each", []string{"each(0)", "each(1)"}},
		{"beside another attribute with brackets", "void each(__attribute__((nonnull(1), noreturn)) void (*fail)(const char *));", "each", []string{"each(0)"}},
		{"a function that is declared by hand", "typedef void (*end)(int) __attribute__((noreturn));\nvoid each(end fail);\nvoid other(end fail);", "+each", []string{"=each(0)"}},
		{"one that has the name of a macro too", "typedef void (*end)(int) __attribute__((noreturn));\nvoid each(end fail);\nvoid other(void (*f)(int));\n#define each other", "+each", []string{"=each(0)"}},
		{"a macro alone that leads to one", "typedef void (*end)(int) __attribute__((noreturn));\nvoid other(end fail);\n#define each other", "+each", []string{}},
		{"one that each file has for itself", "typedef void (*end)(int) __attribute__((noreturn));\nstatic inline void each(end fail) {}", "+each", []string{}},
		{"one that the linker knows by another name", "typedef void (*end)(int) __attribute__((noreturn));\n#define text(x) #x\n#define named(x) __asm__(text(x) \"other\")\nvoid each(end fail) named(__USER_LABEL_PREFIX__);\nvoid other(void (*f)(int));", "+other", []string{"=other(0)"}},
		{"one whose name another one has for the linker", "typedef void (*end)(int) __attribute__((noreturn));\nvoid each(end fail) __asm__(\"other\");", "+each", []string{}},
		{"fields", "struct ops { int n; void (*step)(int); __attribute__((noreturn)) void (*fail)(int); void (*type)(int) __attribute__((noreturn)); };\nvoid run(const struct ops *o);", "run", []string{"struct_ops.fail", "struct_ops.type_"}},
		{"a field that has the name of a macro", "struct ops { void (*fail)(int) __attribute__((noreturn)); };\nvoid run(struct ops *o);\n#define fail(n) (n)\n#define ops nothing", "run", []string{"struct_ops.fail"}},
		{"a field that is an array", "typedef void (*end)(int) __attribute__((noreturn));\nstruct ops { end list[2][3]; end *more; };\nvoid run(struct ops *o);", "run", []string{"struct_ops.list[][]", "struct_ops.more*"}},
		{"a field without a name around it", "struct ops { int n; struct { void (*fail)(int) __attribute__((noreturn)); }; };\nvoid run(struct ops *o);", "run", []string{"struct_ops.fail"}},
		{"a field at any address", "struct __attribute__((packed)) ops { char n; void (*fail)(int) __attribute__((noreturn)); };\nvoid run(struct ops *o);", "run", []string{"struct_ops.fail"}},
		{"fields of a type without a tag", "typedef struct { void (*fail)(int) __attribute__((noreturn)); } ops;\nvoid run(ops *o);", "run", []string{"ops.fail"}},
		{"fields of a struct inside of a struct", "struct ops { int n; struct { void (*fail)(int) __attribute__((noreturn)); } in; };\nvoid run(struct ops *o);", "run", []string{"struct_ops_in.fail"}},
		{"a struct that nothing takes", "struct ops { void (*fail)(int) __attribute__((noreturn)); };\nvoid run(int n);", "run", []string{}},
	} {
		for _, triple := range triples {
			takes, byHand := []string{}, []string{}
			for _, name := range strings.Fields(c.takes) {
				if hand, is := strings.CutPrefix(name, "+"); is {
					byHand = append(byHand, hand)
				} else {
					takes = append(takes, name)
				}
			}
			if got, asked := neverOf(t, triple, c.text+"\n", byHand, takes...); !asked || !reflect.DeepEqual(got, c.never) {
				t.Errorf("%s on %s: got %q, want %q (asked: %v)", c.says, triple, got, c.never, asked)
			}
		}
	}
}

// TestNeverBehindAPath: clang writes the path of a file into the type of a struct without a name, whatever stands in it.
func TestNeverBehindAPath(t *testing.T) {
	list := []NeverGiven{{of: "each", c: "&(each)"}}
	for _, path := range []string{"/a/h.h", "/a (old/h.h", "/a) old/h.h", "/a [1/h.h", "/a:7:x) (/h.h", "/it's at 3:4/h.h", "C:\\a\\h.h"} {
		for _, kind := range []string{"struct (unnamed struct at ", "struct (unnamed at ", "union (anonymous union at ", "enum (unnamed enum at "} {
			said := "initializing 'struct none' with an expression of incompatible type 'void (*)(" + kind + path + ":3:14) *, void (*)(int) __attribute__((noreturn)))'"
			if got := (Scan{}).WithNever(list, map[int]string{0: said}).NeverGiven(); !reflect.DeepEqual(got, []string{"each(1)"}) {
				t.Errorf("got %q of\n%s", got, said)
			}
		}
	}
}

// TestNeverIsAskedSeldom: clang runs once more only for a header that says so of something else than a function.
func TestNeverIsAskedSeldom(t *testing.T) {
	for _, text := range []string{
		"void stop(int n) __attribute__((noreturn));\nvoid run(void (*step)(int));",
		"__attribute__((noreturn)) void stop(int n);\nvoid run(void (*step)(int));",
		"void stop(int n) __attribute((noreturn));\nvoid run(void (*step)(int));",
		"_Noreturn void stop(void (*last)(void));\nvoid run(int noreturns);",
		"#include <stdnoreturn.h>\nnoreturn void stop(int n);\nvoid run(int n) __attribute__((nonnull(1)));",
		"extern void stop(void (*last)(void)) __attribute__((noreturn, cold));\nvoid run(int n);",
		"static inline int more(int n) { __typeof__(n) m = n + 1; return m; }\nvoid stop(int n) __attribute__((noreturn));",
	} {
		if s := ReadText(text); s.AsksNever() {
			t.Errorf("clang is asked for\n%s", text)
		}
	}
}
