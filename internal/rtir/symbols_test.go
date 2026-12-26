package rtir

import (
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

// TestCFunctionsListWhatTheGroupsDeclare holds the table of the functions of C to the
// declarations it is read from: every declaration of a group that names a function of
// C is in the table with its parameters, and no function of LLVM is.
func TestCFunctionsListWhatTheGroupsDeclare(t *testing.T) {
	for _, on := range forms() {
		table := CFunctions(on)
		for _, g := range Groups(on) {
			for _, d := range g.Declares {
				name := d[strings.Index(d, "@")+1 : strings.Index(d, "(")]
				f, ok := table[name]
				if strings.HasPrefix(name, "llvm.") {
					if ok {
						t.Errorf("%s: the table holds %s, which is no function of C", on.Shown(), name)
					}
					continue
				}
				if !ok || f.Text != d {
					t.Errorf("%s: the table does not hold `%s` as the group %s declares it", on.Shown(), d, g.Name)
				}
			}
		}
		names := []string{}
		for name := range table {
			names = append(names, name)
		}
		sort.Strings(names)
		t.Logf("%s: %s", named(on), strings.Join(names, " "))
	}
	write := CFunctions(target.Native)["write"]
	if write.Result != "i64" || strings.Join(write.Params, " ") != "i32 ptr i64" || write.Variadic {
		t.Errorf("write on this machine: %+v", write)
	}
	narrow := CFunctions(target.Wasm32)["write"]
	if narrow.Result != "i32" || strings.Join(narrow.Params, " ") != "i32 ptr i32" {
		t.Errorf("write on wasm32: %+v", narrow)
	}
	printed := CFunctions(target.Native)["snprintf"]
	if !printed.Variadic || len(printed.Params) != 3 {
		t.Errorf("snprintf: %+v", printed)
	}
	alone, shared := target.Native, target.Native
	alone.Threads, shared.Threads = false, true
	if a, b := CFunctions(alone), CFunctions(shared); len(a) != len(b) || a["fflush"].Text == "" || a["pthread_create"].Text == "" {
		t.Errorf("a program that starts no goroutine knows %d functions of C, and one that does %d", len(a), len(b))
	}
	if exit := CFunctions(target.Native)["_exit"]; exit.Result != "void" || len(exit.Params) != 1 || !strings.HasSuffix(exit.Text, "noreturn") {
		t.Errorf("_exit: %+v", exit)
	}
}

// TestEveryBareNameOfTheRoutinesIsReserved reads the text of the support routines for
// each target: a variable or a function that the text defines, or names as a variable
// that lies elsewhere, under a name without a dot is a name a program could write
// after `extern`, and the module would then hold two things under it. Each such name
// must be one that Reserved refuses. The list was written by hand before this test,
// and lacked `__stack_low`: a program that declared it built to a module that no
// runtime of WebAssembly accepts.
func TestEveryBareNameOfTheRoutinesIsReserved(t *testing.T) {
	global := regexp.MustCompile(`(?m)^@([A-Za-z_$][A-Za-z0-9_$.]*) = `)
	defined := regexp.MustCompile(`(?m)^define [^@\n]*@([A-Za-z_$][A-Za-z0-9_$.]*)\(`)
	found := 0
	for _, on := range forms() {
		for _, g := range Groups(on) {
			names := [][]string{}
			names = append(names, global.FindAllStringSubmatch(g.Text, -1)...)
			names = append(names, defined.FindAllStringSubmatch(g.Text, -1)...)
			for _, m := range names {
				if strings.Contains(m[1], ".") {
					continue
				}
				found++
				if !Reserved(m[1]) {
					t.Errorf("%s: the group %s holds `%s`, a name of C that a program may declare with `extern`", on.Shown(), g.Name, m[1])
				}
			}
		}
	}
	if found == 0 {
		t.Error("the test found no bare name in the routines, and `__stack_low` is one")
	}
	for _, name := range []string{"main", "__main_void", "environ", "stdin", "stdout", "stderr", "__stdoutp", "__stack_low", "__executable_start", "_mh_execute_header"} {
		if !Reserved(name) {
			t.Errorf("`%s` is not reserved", name)
		}
	}
	if Reserved("malloc") || Reserved("write") {
		t.Errorf("a function of C that a program may declare is reserved")
	}
}
