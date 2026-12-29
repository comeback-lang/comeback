package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

// noGoroutine is a pattern of what a program says whose function f C has called where no goroutine runs.
func noGoroutine(f string) string {
	return "fatal error: a function of C called `main." + f + "` (?:in a handler of a signal, )?where no goroutine of the program runs\nnote: that is so .*\n"
}

// signals has functions of C that call one of the program in a handler. Each has a handler of its own with FLAGS.
const signals = `#include <signal.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

static void (*given)(void);

static void ran(int number) { given(); }

void arm(void (*f)(void)) {
	struct sigaction a;
	memset(&a, 0, sizeof a);
	given = f;
	a.sa_handler = ran;
	a.sa_flags = FLAGS;
	sigaction(SIGUSR1, &a, 0);
}

void fire(void) { raise(SIGUSR1); }

// others sends the signal to the program, and takes none on this thread.
void others(void) {
	struct timespec long_enough = {5, 0};
	sigset_t set;
	sigemptyset(&set);
	sigaddset(&set, SIGUSR1);
	pthread_sigmask(SIG_BLOCK, &set, 0);
	kill(getpid(), SIGUSR1);
	nanosleep(&long_enough, 0);
}
`

// ofCalled are programs with functions that C calls where only this system, or only some systems, let C
// do so. What is the same everywhere is a run case, called called_ and so on.
var ofCalled = []struct {
	name, body, c string
	glibc         bool // it needs the C library that Linux has mostly
	threads       bool // it belongs to the suite of threads
	exit          int
	stdout        string
	stderr        string // a pattern of the whole
}{
	{"a handler where the goroutine is", `package main

import "c"

extern func arm(f c.Func[func()])
extern func fire()

extern func handler() {
	println("seen")
}

func main() {
	unsafe { arm(handler) }
	unsafe { fire() }
	unsafe { fire() }
	println("end")
}
`, "#define FLAGS 0\n" + signals, false, false, 0, "seen\nseen\nend\n", ``},
	{"a handler with a stack of its own", `package main

import "c"

extern func arm(f c.Func[func()])
extern func fire()

extern func handler() {
	println("not reached")
}

func main() {
	unsafe { arm(handler) }
	unsafe { fire() }
	println("not reached")
}
`, "#define FLAGS SA_ONSTACK\n" + signals, false, false, 2, "", noGoroutine("handler")},
	// The stack for it lies among those of the goroutines on every thread but the first.
	{"a handler with a stack of its own on other threads", `package main

import (
	"c"
	"runtime"
)

extern func arm(f c.Func[func()])
extern func fire()

var numbers = make(chan int)

extern func handler() {
	println("not reached", <-numbers or { 0 })
}

func main() {
	runtime.Pin() // so the first thread runs no other goroutine
	unsafe { arm(handler) }
	done := make(chan bool)
	for range 4 {
		go func() {
			unsafe { fire() }
			done <- true
		}()
	}
	_ = <-done
	println("not reached")
}
`, "#define FLAGS SA_ONSTACK\n" + signals, false, true, 2, "", noGoroutine("handler")},
	{"a signal for a thread that waits", `package main

import (
	"c"
	"runtime"
)

extern func arm(f c.Func[func()])
extern func others()

extern func handler() {
	println("not reached")
}

func main() {
	runtime.Pin()
	unsafe { arm(handler) }
	done := make(chan int)
	for i := range 4 {
		go func() { done <- i }()
	}
	for range 4 {
		_ = <-done
	}
	unsafe { others() }
	println("not reached")
}
`, "#define FLAGS 0\n" + signals, false, true, 2, "", noGoroutine("handler")},
	{"a thread that C has started", `package main

import "c"

extern func onThread(f c.Func[func(c.int)])

extern func each(n c.int) {
	println("not reached", n)
}

func main() {
	println("before")
	unsafe { onThread(each) }
	println("not reached")
}
`, `#include <pthread.h>

static void *start(void *f) {
	((void (*)(int))f)(3);
	return 0;
}

void onThread(void (*f)(int)) {
	pthread_t t;
	pthread_create(&t, 0, start, (void *)f);
	pthread_join(t, 0);
}
`, false, false, 2, "before\n", noGoroutine("each")},
	{"after the end of main", atTheEnd + `func main() {
	unsafe { atEnd(later) }
	println("end")
}
`, atExit, false, false, 2, "end\n", noGoroutine("later")},
	{"after an error of main", atTheEnd + `type bad struct {
	text string
}

func (b bad) Error() string {
	return b.text
}

func main() ! error {
	unsafe { atEnd(later) }
	println("end")
	return bad{text: "no such thing"}
}
`, atExit, false, false, 2, "end\n", `error: no such thing\n` + noGoroutine("later")},
	{"a thread that ends in it", `package main

import (
	"c"
	"unsafe"
)

extern func pthread_exit(p unsafe.Pointer)

extern func run(f c.Func[func()])

extern func ends() {
	defer println("not reached")
	unsafe { pthread_exit(unsafe.Null) }
}

func main() {
	println("before")
	unsafe { run(ends) }
	println("not reached")
}
`, "void run(void (*f)(void)) { f(); }\n", true, false, 2, "before\n", `fatal error: [^\n]*thread[^\n]*\n(?:[^\n]*\n)*`},
	// The frame below the function says nothing of itself, so nothing can be said of those further down.
	{"a trace that ends in C", `package main

import "c"

extern func onStack(f c.Func[func(c.int) c.int], n c.int) c.int

extern func half(n c.int) c.int {
	if n&1 != 0 {
		panic("odd")
	}
	return n / 2
}

func main() {
	unsafe { println(int(onStack(half, 8))) }
	unsafe { println(int(onStack(half, 9))) }
}
`, `#include <ucontext.h>

static ucontext_t from, to;
static int (*what)(int);
static int with, got;

static void enter(void) { got = what(with); }

// onStack calls f on a stack within this one, which begins with a frame of its own.
int onStack(int (*f)(int), int n) {
	char room[128 << 10];
	what = f;
	with = n;
	getcontext(&to);
	to.uc_stack.ss_sp = room;
	to.uc_stack.ss_size = sizeof room;
	to.uc_link = &from;
	makecontext(&to, enter, 0);
	swapcontext(&from, &to);
	return got;
}
`, true, false, 2, "4\n", `fatal error: a panic left .main.half., which a function of C had called
panic: odd
  at main.cb:9:3, in main.half
  called through a function of C that says nothing of its frame, where the trace ends
note: no panic goes through a function of C; .main.half. can recover it in a deferred call, and return what C takes for a failure
`},
}

const atTheEnd = `package main

import "c"

extern func atEnd(f c.Func[func()])

var names = []string{"zero", "one"}

extern func later() {
	println("not reached", names[1])
}

`

const atExit = `#include <stdlib.h>

static void (*given)(void);

static void last(void) { given(); }

void atEnd(void (*f)(void)) {
	given = f;
	atexit(last);
}
`

// TestCalledFunctions: where C calls a function of the program that no goroutine of it could run, the
// program ends with a report, before anything of the function has run.
func TestCalledFunctions(t *testing.T) {
	whole(t)
	golden, threads := os.Getenv("CB_GOLDEN") != "", os.Getenv("CB_RACE") != ""
	if !golden && !threads {
		t.Skip("both suites are off; run `just golden` or `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range ofCalled {
		if p.threads && !threads || !p.threads && !golden || p.glibc && runtime.GOOS != "linux" {
			continue
		}
		ways := []threading{oneThread}
		if p.threads {
			ways = []threading{{"CB_PROCS=4"}, {"CB_PROCS=8"}}
		}
		for _, flags := range [][]string{{}, {"-O"}} {
			t.Run(p.name+" "+threading(flags).String(), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				for name, text := range map[string]string{"cb.mod": "module example.com/app\ncb 0.1\n", "main.cb": p.body, "app.c": p.c} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				program := builtFor(t, build, flags, []string{dir})
				if program == "" {
					return
				}
				report := regexp.MustCompile(`^(?:` + p.stderr + `)$`)
				for _, way := range ways {
					res, err := inThreads(program, way)
					if err != nil {
						t.Errorf("%v: %v", way, err)
						continue
					}
					if res.Exit != p.exit || res.Stdout != p.stdout || !report.MatchString(res.Stderr) {
						t.Errorf("%v: status %d, want %d, and the output is\n%s%s", way, res.Exit, p.exit, res.Stdout, res.Stderr)
					}
				}
			})
		}
	}
}
