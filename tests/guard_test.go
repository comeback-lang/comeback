package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// older stands before the C library of Linux and makes the system one of before 6.13, which has no guard
// that is no mapping of its own. OLD_MAPS names a file that is read for how many mappings a
// program may have, and OLD_GUARDS says after how many guards the system refuses. With OLD_COUNTS the system
// seems to be a new one, whose guards are counted and not made. At its end the
// program tells how many guards were made, and how many of them were taken away.
const older = `#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <unistd.h>

static long made, gone;

int madvise(void *p, size_t n, int advice) {
	if (advice == 102) {
		if (getenv("OLD_COUNTS")) {
			__atomic_add_fetch(&made, 1, __ATOMIC_RELAXED);
			return 0;
		}
		errno = EINVAL;
		return -1;
	}
	return syscall(SYS_madvise, p, n, advice);
}

int mprotect(void *p, size_t n, int rights) {
	const char *most = getenv("OLD_GUARDS");
	if (rights == 0 && __atomic_add_fetch(&made, 1, __ATOMIC_RELAXED) > (most ? atol(most) : 1L << 40)) {
		errno = ENOMEM;
		return -1;
	}
	if (rights == 3 && n == 64 << 10) __atomic_add_fetch(&gone, 1, __ATOMIC_RELAXED);
	return syscall(SYS_mprotect, p, n, rights);
}

int open(const char *path, int flags, ...) {
	va_list list;
	va_start(list, flags);
	int mode = va_arg(list, int);
	va_end(list);
	const char *maps = getenv("OLD_MAPS");
	if (maps && strcmp(path, "/proc/sys/vm/max_map_count") == 0) path = maps;
	return syscall(SYS_openat, AT_FDCWD, path, flags, mode);
}

void _exit(int status) {
	char text[80];
	int n = snprintf(text, sizeof text, "guards: %ld, %ld\n", made, gone);
	if (write(2, text, n) < 0) status = 9;
	syscall(SYS_exit_group, status);
	__builtin_unreachable();
}
`

// deeperInC is what the programs call.
const deeperInC = `#include <errno.h>
#include <unistd.h>

int deeper(int n) {
	volatile char room[200];
	room[n % 200] = 1;
	if (n == 0) return 0;
	return deeper(n - 1) + room[n % 200];
}

int calls(int (*f)(int), int n) { return f(n) + 1; }

int fails(int n) {
	errno = n;
	return deeper(n);
}

void rests(int milliseconds) { usleep(milliseconds * 1000); }
`

// ofGuards are programs whose goroutines call functions of C.
var ofGuards = []struct {
	name, body string
	exit       int
	stdout     string
	stderr     string // a pattern of the whole, but for what older adds
	lasting    int64  // about how many stacks there are, each of which keeps its guard where there may be as many
	calls      int64  // how many calls have a guard of their own where there may not
}{
	// A call that another one comes back from has the guard of that one, also while it waits.
	{"many that call C", `package main

import (
	"c"
	"sync"
)

extern func deeper(n c.int) c.int
extern func fails(n c.int) c.int
extern func calls(f c.Func[func(c.int) c.int], n c.int) c.int

var gate = make(chan int)

extern func back(n c.int) c.int {
	if n%50 == 0 {
		_ = <-gate
	}
	unsafe { return deeper(n % 300) }
}

func main() {
	wg := shared(sync.WaitGroup{})
	started, stop, sums := make(chan int), make(chan int), make(chan int, 400)
	for i := range 400 {
		wg.Go(func() {
			started <- 1
			for range stop {
			}
			n := 0
			unsafe {
				n = int(calls(back, c.int(i))) + int(fails(c.int(i%30+1)))
				if int(c.Errno()) != i%30+1 {
					n = -1000000
				}
			}
			sums <- n
		})
	}
	for range 400 {
		_ = <-started
	}
	close(stop)
	for range 8 {
		gate <- 1
	}
	wg.Wait()
	sum := 0
	for range 400 {
		sum += <-sums or { 0 }
	}
	println(sum)
}
`, 0, "56300\n", ``, 400, 800},
	// The memory of stacks that nobody needs is given back, and with it the records at their ends. Their
	// guards stay.
	{"stacks that come again", `package main

import (
	"c"
	"sync"
)

extern func deeper(n c.int) c.int
extern blocking func rests(milliseconds c.int)

func burst(count int, depth int) int {
	wg := shared(sync.WaitGroup{})
	stop, sums := make(chan int), make(chan int, count)
	for range count {
		wg.Go(func() {
			unsafe { sums <- int(deeper(c.int(depth))) }
			for range stop {
			}
		})
	}
	sum := 0
	for range count {
		sum += <-sums or { 0 }
	}
	close(stop)
	wg.Wait()
	return sum
}

func main() {
	for range 2 {
		println(burst(1000, 100))
		unsafe { rests(2500) }
	}
	println(burst(1000, 200))
}
`, 0, "100000\n100000\n200000\n", ``, 1000, 2000},
	{"too deep", `package main

import "c"

extern func deeper(n c.int) c.int

func main() {
	done := make(chan int)
	go func() {
		unsafe { done <- int(deeper(100)) }
		_ = <-done
		unsafe { done <- int(deeper(100000000)) }
	}()
	println(<-done or { -1 })
	done <- 1
	println(<-done or { -1 })
}
`, 2, "100\n", `fatal error: stack overflow: a goroutine may use 1 MB of stack
(?:  .*\n)*note: a function of C that is called here took more than was left; .*
`, 0, 1},
}

// told is what older says of the guards of a program.
var told = regexp.MustCompile(`(?m)^guards: (\d+), (\d+)\n`)

// anOlder compiles older, and returns where the library is.
func anOlder(t *testing.T) string {
	clang, diags := toolchain.FindClang()
	if len(diags) != 0 {
		t.Fatalf("the golden suite needs clang: %s", diags[0].Message)
	}
	folder := t.TempDir()
	library, source := filepath.Join(folder, "older.so"), filepath.Join(folder, "older.c")
	if err := os.WriteFile(source, []byte(older), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang.Path, "-shared", "-fPIC", "-o", library, source).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return library
}

// TestGuardsWhereThereIsC: where the system has guards that cost little, every stack of a program with code of C has
// one from the start, since a handler of a signal may run on it. A program without such code has them only
// where a thread looks for work.
func TestGuardsWhereThereIsC(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has such guards")
	}
	const text = `package main

import "sync"

func main() {
	wg := shared(sync.WaitGroup{})
	stop := make(chan int)
	for range 400 {
		wg.Go(func() {
			for range stop {
			}
		})
	}
	close(stop)
	wg.Wait()
}
`
	build, way := runner(os.Getenv("CB_BIN")), threading{"CB_PROCS=4", "LD_PRELOAD=" + anOlder(t), "OLD_COUNTS=1"}
	for name, files := range map[string]map[string]string{
		"without C":     {},
		"with a C file": {"app.c": "int app(void) { return 1; }\n", "app.cb": "package main\n\nimport \"c\"\n\nextern func app() c.int\n"},
	} {
		dir := t.TempDir()
		files["cb.mod"], files["main.cb"] = "module example.com/app\ncb 0.1\n", text
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		program := builtFor(t, build, nil, []string{dir})
		if program == "" {
			continue
		}
		res, err := inThreads(program, way)
		if err != nil {
			t.Fatal(err)
		}
		m := told.FindStringSubmatch(res.Stderr)
		if m == nil || res.Exit != 0 {
			t.Errorf("%s: status %d, and the output is\n%s%s", name, res.Exit, res.Stdout, res.Stderr)
			continue
		}
		if made, _ := strconv.Atoi(m[1]); (len(files) == 2) != (made < 100) || len(files) > 2 && made < 400 {
			t.Errorf("%s: %d guards were made for 400 goroutines", name, made)
		}
	}
}

// TestGuardsOfC: a function of C that needs more stack than is left meets a guard, on every stack, whether
// the system has guards that cost nothing, allows many mappings or few. A stack keeps its guard where there may be
// so many, and else has one for the length of the call.
func TestGuardsOfC(t *testing.T) {
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	build := runner(os.Getenv("CB_BIN"))
	ways := []threading{{"CB_PROCS=4"}}
	if runtime.GOOS == "linux" {
		library, maps := anOlder(t), filepath.Join(t.TempDir(), "maps")
		if err := os.WriteFile(maps, []byte("4\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ways = append(ways, threading{"CB_PROCS=4", "LD_PRELOAD=" + library}, threading{"CB_PROCS=4", "LD_PRELOAD=" + library, "OLD_MAPS=" + maps})
	}
	for _, p := range ofGuards {
		for _, flags := range [][]string{{}, {"-O"}} {
			t.Run(p.name+" "+threading(flags).String(), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				for name, text := range map[string]string{"cb.mod": "module example.com/app\ncb 0.1\n", "main.cb": p.body, "app.c": deeperInC} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				program := builtFor(t, build, flags, []string{dir})
				if program == "" {
					return
				}
				report := regexp.MustCompile(`^(?:` + p.stderr + `)$`)
				for i, way := range ways {
					res, err := inThreads(program, way)
					if err != nil {
						t.Errorf("%v: %v", way, err)
						continue
					}
					made, gone := int64(0), int64(0)
					if m := told.FindStringSubmatch(res.Stderr); m != nil {
						made, _ = strconv.ParseInt(m[1], 10, 64)
						gone, _ = strconv.ParseInt(m[2], 10, 64)
					} else if i > 0 {
						t.Errorf("%v: the program does not tell of its guards", way)
					}
					if text := told.ReplaceAllString(res.Stderr, ""); res.Exit != p.exit || res.Stdout != p.stdout || !report.MatchString(text) {
						t.Errorf("%v: status %d, want %d, and the output is\n%s%s", way, res.Exit, p.exit, res.Stdout, res.Stderr)
					}
					if i == 1 && (gone != 0 || made < p.lasting || made > p.lasting*3/2+100) {
						t.Errorf("%v: %d guards were made and %d taken away, for about %d stacks", way, made, gone, p.lasting)
					}
					if i == 2 && gone < p.calls {
						t.Errorf("%v: %d guards were taken away after %d calls", way, gone, p.calls)
					}
				}
				if len(ways) > 1 && p.exit == 0 {
					way := append(threading{"OLD_GUARDS=100"}, ways[1]...)
					refused := regexp.MustCompile("^fatal error: a function of C is called, and the system gives no guard for the stack it runs on\nnote: .*vm.max_map_count.*\nguards: .*\n$")
					if res, err := inThreads(program, way); err != nil || res.Exit != 2 || !refused.MatchString(res.Stderr) {
						t.Errorf("%v: %v, status %d, want 2, and the output is\n%s%s", way, err, res.Exit, res.Stdout, res.Stderr)
					}
				}
			})
		}
	}
}
