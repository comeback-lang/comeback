package tests

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ofPinned are programs with goroutines that are pinned to threads, for which the number of threads
// that a program may have matters.
var ofPinned = []struct {
	name, body string
	exit       int
	stdout     string
	stderr     string // a pattern of the whole
	ways       []threading
}{
	{"each has a thread", ring, 0, "515\n", ``, []threading{
		{"CB_PROCS=1"}, {"CB_PROCS=2"}, {"CB_PROCS=8"}, {"CB_PROCS=2", "CB_SLICE=40"}, {"CB_PROCS=1", "CB_THREADS=110"}, {"CB_SEED=1"}, {"CB_SEED=2"},
	}},
	// One that is pinned and never waits for another goroutine needs no more threads than there are.
	{"no more threads are needed", `package main

import "runtime"

func main() {
	done := make(chan int, 100)
	for i := range 100 {
		go func() {
			runtime.Pin()
			sum := 0
			for k := range 2000 {
				sum += add(k, i)
			}
			runtime.Unpin()
			done <- sum & 0
		}()
	}
	n := 0
	for range 100 {
		n += 1 + (<-done or { 0 })
	}
	println(n)
}

func add(a int, b int) int { return a*3 ^ b }
`, 0, "100\n", ``, []threading{
		{"CB_PROCS=1", "CB_THREADS=0"}, {"CB_PROCS=3", "CB_THREADS=0"}, {"CB_PROCS=1", "CB_THREADS=0", "CB_SLICE=20"}, {"CB_PROCS=4", "CB_THREADS=0", "CB_SLICE=80"},
	}},
	{"as many as they need", three, 0, "7\n", ``, []threading{
		{"CB_PROCS=1", "CB_THREADS=3"}, {"CB_PROCS=2", "CB_THREADS=2"}, {"CB_PROCS=4", "CB_THREADS=0"}, {"CB_PROCS=2"},
	}},
	{"one too few", three, 2, "", `fatal error: there is no thread left to run goroutines on: 3 are kept by goroutines that wait, and are pinned to them
note: this program may have 3 threads for goroutines: .CB_PROCS. says how many run at a time, and .CB_THREADS. how many more there may be
`, []threading{
		{"CB_PROCS=1", "CB_THREADS=2"}, {"CB_PROCS=2", "CB_THREADS=1"}, {"CB_PROCS=3", "CB_THREADS=0"},
	}},
	{"what is no number is not read", three, 0, "7\n", ``, []threading{{"CB_PROCS=1", "CB_THREADS="}, {"CB_PROCS=1", "CB_THREADS=no"}, {"CB_PROCS=1", "CB_THREADS=-1"}}},
	{"the only one", `package main

import "runtime"

func main() {
	runtime.Pin()
	in := make(chan int)
	go func() { in <- 1 }()
	println(<-in or { 0 })
}
`, 2, "", `fatal error: there is no thread left to run goroutines on: one is kept by a goroutine that waits, and is pinned to it
note: this program may have 1 thread for goroutines: .*
`, []threading{{"CB_PROCS=1", "CB_THREADS=0"}}},
}

// ring passes numbers on through goroutines that are pinned.
const ring = `package main

import "runtime"

func main() {
	first := make(chan int)
	var last = first
	for range 100 {
		next := make(chan int)
		go func(in <-chan int, out chan<- int) {
			runtime.Pin()
			for n := range in {
				out <- n + 1
			}
			close(out)
		}(last, next)
		last = next
	}
	sum := 0
	for i := range 5 {
		first <- i + 1
		sum += <-last or { 0 }
	}
	close(first)
	_ = <-last
	println(sum)
}
`

// three has three goroutines that are pinned and wait, the one of `main` among them, for one more.
const three = `package main

import "runtime"

func main() {
	runtime.Pin()
	in, out, ready := make(chan int), make(chan int), make(chan bool)
	for range 2 {
		go func() {
			runtime.Pin()
			ready <- true
			out <- <-in or { 0 }
		}()
		_ = <-ready
	}
	go func() {
		in <- 3
		in <- 4
	}()
	println((<-out or { 0 }) + (<-out or { 0 }))
}
`

// TestPinnedGoroutines: a goroutine that is pinned has a thread of its own for as long, and the program
// has as many beside it as it may have. Where they are not enough, it says so.
func TestPinnedGoroutines(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range ofPinned {
		for _, flags := range [][]string{{}, {"-O"}, {"--sanitize=address"}, {"-O", "--sanitize=thread"}, {"-O", "--sanitize=runtime"}} {
			t.Run(p.name+" "+threading(flags).String(), func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "pinned.cb")
				if err := os.WriteFile(path, []byte(p.body), 0o644); err != nil {
					t.Fatal(err)
				}
				program := builtFor(t, build, flags, []string{path})
				if program == "" {
					return
				}
				report := regexp.MustCompile(`^(?:` + p.stderr + `)$`)
				for _, way := range p.ways {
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

// ending starts goroutines that end while they are pinned, one after another.
const ending = `package main

import "runtime"

func main() {
	done := make(chan int)
	sum := 0
	for i := range 3000 {
		go func() {
			runtime.Pin()
			done <- i & 1
		}()
		sum += <-done or { 0 }
	}
	println(sum)
}
`

// TestThreadsOfPinnedGoroutines: a thread ends with the goroutine that is pinned to it, and a program
// to which the system gives no thread for another goroutine says so.
func TestThreadsOfPinnedGoroutines(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	built := func(name, text string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return builtFor(t, runner(os.Getenv("CB_BIN")), []string{"-O"}, []string{path})
	}
	kept, ends := built("three.cb", three), built("ending.cb", ending)
	if kept == "" || ends == "" {
		return
	}
	// See TestNumberOfThreads for the limit.
	cmd := exec.Command("bash", "-c", "ulimit -u 1 && exec \"$0\"", kept)
	cmd.Env = threading{"CB_PROCS=8"}.environment()
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	report := regexp.MustCompile(`^fatal error: there is no thread left to run goroutines on: .*\nnote: the system gave no more: .*\n$`)
	if errors.As(err, &exit) && (exit.ExitCode() != 2 || !report.Match(out)) || err == nil && string(out) != "7\n" {
		t.Errorf("with no more threads: %v, and the output is\n%s", err, out)
	}
	if runtime.GOOS != "linux" {
		return
	}
	cmd = exec.Command(ends)
	cmd.Env = threading{"CB_PROCS=2"}.environment()
	cmd.Stdout = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	over := make(chan error, 1)
	go func() { over <- cmd.Wait() }()
	most := 0
	for {
		select {
		case err := <-over:
			if err != nil {
				t.Error(err)
			}
			// Some that end are still seen, and others are ready to be used in their place.
			if most > 40 {
				t.Errorf("the program had %d threads at a time, though its goroutines end one after another", most)
			}
			t.Logf("%d threads at most", most)
			return
		case <-time.After(time.Millisecond):
			tasks, _ := os.ReadDir("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/task")
			most = max(most, len(tasks))
		}
	}
}

// withThreadsOfC are programs whose C files keep something for each thread, or hold one up.
var withThreadsOfC = []struct {
	name, body, c string
	flags         [][]string
	ways          []threading
	exit          int
	stdout        string
	stderr        string // a pattern of the whole
}{
	// What C has done to the thread of a pinned goroutine stays there: the threads that are made meanwhile,
	// and later, are as the program began.
	{"a thread is as the program began", `package main

import (
	"c"
	"runtime"
	"sync"
	"sync/atomic"
)

extern func usleep(microseconds c.uint) c.int
extern func holdsBack()
extern func heldBack() c.int

var changed, seen atomic.Int64

func others(wg shared sync.WaitGroup) {
	for range 100 {
		wg.Go(func() {
			runtime.Pin()
			unsafe {
				changed.Add(int64(heldBack()))
				usleep(2000)
			}
			seen.Add(1)
			runtime.Yield()
			runtime.Unpin()
		})
	}
}

func main() {
	wg := shared(sync.WaitGroup{})
	wg.Go(func() {
		runtime.Pin()
		unsafe { holdsBack() }
		others(wg)
		runtime.Yield()
	})
	wg.Wait()
	others(wg)
	wg.Wait()
	println(changed.Load(), seen.Load())
}
`, `#include <pthread.h>
#include <signal.h>

void holdsBack(void) {
	sigset_t set;
	sigemptyset(&set);
	sigaddset(&set, SIGUSR1);
	pthread_sigmask(SIG_BLOCK, &set, 0);
}

int heldBack(void) {
	sigset_t set;
	pthread_sigmask(SIG_BLOCK, 0, &set);
	return sigismember(&set, SIGUSR1);
}
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=runtime"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=4"}, {"CB_PROCS=2", "CB_SLICE=1000000"}}, 0, "0 200\n", ``},
	// The stack on which a thread hears of a fault was that of a goroutine before.
	{"an overflow on a thread that came later", `package main

import (
	"c"
	"runtime"
	"sync"
)

extern func usleep(microseconds c.uint) c.int
extern func deep(n c.int) c.int

func main() {
	wg := shared(sync.WaitGroup{})
	gate := make(chan int)
	for range 1000 {
		wg.Go(func() { _ = <-gate })
	}
	close(gate)
	wg.Wait()
	ready, stop := make(chan int), make(chan int)
	for i := range 20 {
		wg.Go(func() {
			runtime.Pin()
			ready <- 1
			_ = <-stop
			if i == 19 {
				unsafe { println(deep(0)) }
			}
			unsafe { usleep(20000) }
			runtime.Unpin()
		})
	}
	for range 20 {
		_ = <-ready
	}
	close(stop)
	wg.Wait()
}
`, `__attribute__((noinline)) int deep(int n) {
	volatile char room[2000];
	room[n % 2000] = (char)n;
	return deep(n + 1) + room[(n * 7) % 2000];
}
`, [][]string{{}, {"-O"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=2"}, {"CB_PROCS=4"}}, 2, "", `fatal error: stack overflow: a goroutine may use 1 MB of stack\n(?:.*\n)*`},
	// The thread of the goroutine has nothing to do, so no other one is needed for it.
	// The number of the last error belongs to the thread, and a goroutine that calls such a function through its
	// address may be on another one each time.
	{"the number of the last error on another thread", `package main

import (
	"c"
	"runtime"
	"sync"
	"sync/atomic"
)

extern func fails(with c.int) c.int

var wrong atomic.Int64

extern func each(n c.int) c.int {
	unsafe { fails(1000 + n) }
	return n + 1
}

extern func other(n c.int) c.int {
	unsafe { fails(2000 + n) }
	return n + 2
}

func twice() {
	var f c.Func[func(c.int) c.int] = each
	var g c.Func[func(c.int) c.int] = other
	unsafe {
		fails(7)
		f(1)
		if c.Errno() != 7 {
			wrong.Add(1)
		}
	}
	runtime.Yield()
	unsafe {
		fails(8)
		g(2)
		if c.Errno() != 8 {
			wrong.Add(1)
		}
	}
}

func main() {
	wg := shared(sync.WaitGroup{})
	for range 40 {
		wg.Go(func() {
			for range 500 {
				twice()
			}
		})
	}
	wg.Wait()
	println(wrong.Load())
}
`, `#include <errno.h>

int fails(int with) {
	errno = with;
	return -1;
}
`, [][]string{{}, {"-O"}}, []threading{{"CB_PROCS=4"}, {"CB_PROCS=8"}}, 0, "0\n", ``},
	{"one can run while C holds the only place", `package main

import "runtime"

extern func raises()
extern func waits() bool

func main() {
	in, ready := make(chan int), make(chan bool)
	go func() {
		runtime.Pin()
		ready <- true
		_ = <-in
		unsafe { raises() }
		ready <- true
	}()
	_ = <-ready
	runtime.Yield()
	in <- 1
	unsafe { println(waits()) }
	_ = <-ready
}
`, `#include <stdatomic.h>
#include <stdbool.h>
#include <unistd.h>

static atomic_int flag;

void raises(void) { atomic_store(&flag, 1); }

// waits waits in C until another thread has raised the flag, for twenty seconds at most.
bool waits(void) {
	for (int i = 0; i < 20000 && !atomic_load(&flag); i++) usleep(1000);
	return atomic_load(&flag);
}
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=thread"}}, []threading{{"CB_PROCS=1", "CB_THREADS=1"}, {"CB_PROCS=1"}, {"CB_PROCS=2", "CB_THREADS=0"}}, 0, "true\n", ``},
	// Whoever comes to such a variable is on its thread, one after another.
	{"a variable for each thread", `package main

import (
	"c"
	"runtime"
)

extern func twice(n c.int) c.int

func main() {
	done := make(chan int)
	for i := range 50 {
		go func() {
			n := 0
			for range 20 {
				unsafe { n += int(twice(c.int(i))) }
				runtime.Yield()
			}
			done <- n
		}()
	}
	sum := 0
	for range 50 {
		sum += <-done or { 0 }
	}
	println(sum)
}
`, `static _Thread_local int kept;

int twice(int n) {
	kept = n;
	return kept * 2;
}
`, [][]string{{"--sanitize=thread"}, {"-O", "--sanitize=thread"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=2"}, {"CB_PROCS=4"}}, 0, "49000\n", ``},
	// The owner of the variable writes first. A race that its owner finds is left out, and the sanitizer then
	// tells nobody of the same two places in the source again.
	{"the variable of another thread", `package main

import (
	"c"
	"runtime"
	"unsafe"
)

extern func mine() unsafe.Ptr[c.int]
extern func bump(p unsafe.Ptr[c.int])
extern func usleep(microseconds uint32) int32

func main() {
	runtime.Pin()
	at, done := make(chan uintptr, 1), make(chan int)
	unsafe { at <- uintptr(unsafe.Pointer(mine())) }
	go func() {
		runtime.Pin()
		p := <-at or { 0 }
		unsafe {
			usleep(200000)
			bump(unsafe.Ptr[c.int](unsafe.Pointer(p)))
		}
		done <- 1
	}()
	unsafe { bump(mine()) }
	_ = <-done
	println("not reached")
}
`, `static _Thread_local int kept;

int *mine(void) { return &kept; }

void bump(int *p) { ++*p; }
`, [][]string{{"-O", "--sanitize=thread"}}, []threading{{"CB_PROCS=2"}, {"CB_PROCS=4"}}, 66, "", `=+\nWARNING: ThreadSanitizer: data race (?s:.*)`},
	// Many libraries keep the last error so, and free it with the thread.
	{"a block of the heap for each thread", `package main

import (
	"c"
	"runtime"
)

extern func fails(n c.int)
extern func reason() c.int

func main() {
	done := make(chan bool)
	for i := range 40 {
		go func() {
			runtime.Pin()
			unsafe { fails(c.int(i)) }
			runtime.Yield()
			unsafe { done <- int(reason()) == i }
			if i&1 == 0 {
				runtime.Unpin()
			}
		}()
	}
	right := 0
	for range 40 {
		if <-done or { false } {
			right++
		}
	}
	println(right)
}
`, `#include <pthread.h>
#include <stdlib.h>

static pthread_key_t key;
static pthread_once_t once = PTHREAD_ONCE_INIT;

static void make(void) { pthread_key_create(&key, free); }

static int *last(void) {
	pthread_once(&once, make);
	int *p = pthread_getspecific(key);
	if (!p) pthread_setspecific(key, p = calloc(1, 64));
	return p;
}

void fails(int n) { *last() = n; }

int reason(void) { return *last(); }
`, [][]string{{}, {"-O", "--sanitize=thread"}, {"-O", "--sanitize=runtime"}, {"-O", "--sanitize=address"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=2"}, {"CB_PROCS=4"}}, 0, "40\n", ``},
}

// TestThreadsWithC: what C keeps for a thread belongs to whoever is pinned to it, and a thread that C holds up
// keeps no other goroutine from running.
func TestThreadsWithC(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range withThreadsOfC {
		for _, flags := range p.flags {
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
				for _, way := range p.ways {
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

// crowded has goroutines that compute, each in calls that take far less than a turn, beside others that need a thread of
// their own again and again. It prints how many compute at a time.
const crowded = `package main

import (
	"c"
	"runtime"
	"sync"
)

extern func works(microseconds c.int)
extern func most() c.int

// Each call of a function of comeback is a place where a goroutine may be asked for its turn.
func works300() {
	unsafe { works(300) }
}

func main() {
	wg := shared(sync.WaitGroup{})
	for range 12 {
		wg.Go(func() {
			for range 150 {
				works300()
			}
		})
	}
	wg.Go(func() {
		for range 60 {
			inner := shared(sync.WaitGroup{})
			for range 6 {
				inner.Go(func() {
					runtime.Pin()
					ch := make(chan int)
					go func() { ch <- 1 }()
					_ = <-ch
					runtime.Unpin()
				})
			}
			inner.Wait()
		}
	})
	wg.Wait()
	unsafe { println(most()) }
}
`

// TestThreadsAskedForMakeNoTurnShorter: the monitor makes a thread for a goroutine that is pinned, and measures all the
// same how long the others have run. Where it counted too fast, it would take those that have only begun for held up,
// and have others run beside them, more than there are places.
func TestThreadsAskedForMakeNoTurnShorter(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"cb.mod": "module example.com/app\ncb 0.1\n", "main.cb": crowded, "app.c": `#include <stdatomic.h>
#include <time.h>

static atomic_int now, seen;

static long used(void) {
	struct timespec t;
	clock_gettime(CLOCK_THREAD_CPUTIME_ID, &t);
	return t.tv_sec * 1000000 + t.tv_nsec / 1000;
}

// works computes for some time, and counts how many do so at a time.
void works(int microseconds) {
	int n = atomic_fetch_add(&now, 1) + 1, m = atomic_load(&seen);
	while (n > m && !atomic_compare_exchange_weak(&seen, &m, n)) {}
	for (long from = used(); used() - from < microseconds;) {}
	atomic_fetch_sub(&now, 1);
}

int most(void) { return atomic_load(&seen); }
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{"-O"}, []string{dir})
	if program == "" {
		return
	}
	// On a machine with much else to do a goroutine is held up in truth now and then, but hardly each time.
	counts := []string{}
	for range 6 {
		res, err := inThreads(program, threading{"CB_PROCS=1"})
		if err != nil || res.Exit != 0 {
			t.Fatalf("%v: status %d, and the output is\n%s%s", err, res.Exit, res.Stdout, res.Stderr)
		}
		if res.Stdout == "1\n" {
			return
		}
		counts = append(counts, strings.TrimSpace(res.Stdout))
	}
	t.Errorf("with one place, so many goroutines computed at a time, run after run: %s", strings.Join(counts, " "))
}

// burst has many goroutines pinned at a time, and then none for as long as main takes.
const burst = `package main

import "runtime"

extern func usleep(microseconds uint32) int32

func main() {
	hold, ready := make(chan int), make(chan bool, 100)
	for range 300 {
		go func() {
			runtime.Pin()
			ready <- true
			_ = <-hold
			runtime.Unpin()
			ready <- true
		}()
	}
	for range 300 {
		_ = <-ready
	}
	print("all are there\n")
	close(hold)
	for range 300 {
		_ = <-ready
	}
	for {
		unsafe { usleep(20000) }
		runtime.Yield()
	}
}
`

// TestThreadsThatRestEnd: threads that a program had for a moment end once they had nothing to do for a second.
func TestThreadsThatRestEnd(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("this test counts the threads in the way of Linux")
	}
	path := filepath.Join(t.TempDir(), "burst.cb")
	if err := os.WriteFile(path, []byte(burst), 0o644); err != nil {
		t.Fatal(err)
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{"-O"}, []string{path})
	if program == "" {
		return
	}
	cmd := exec.Command(program)
	cmd.Env = threading{"CB_PROCS=2"}.environment()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	threads := func() int {
		tasks, _ := os.ReadDir("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/task")
		return len(tasks)
	}
	if _, err := out.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	most, now := threads(), 0
	if most < 300 {
		t.Errorf("the program has %d threads for 300 goroutines that are pinned", most)
	}
	// Those that end are looked for in turn, so all are gone after a few seconds on a machine that is not busy.
	for from := time.Now(); time.Since(from) < 40*time.Second; time.Sleep(50 * time.Millisecond) {
		if now = threads(); now <= 8 {
			return
		}
	}
	t.Errorf("the program had %d threads and still has %d", most, now)
}
