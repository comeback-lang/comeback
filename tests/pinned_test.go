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

// beginnings starts goroutines that are pinned at once, each to a thread that no other had, and asks how these began.
const beginnings = `package main

import (
	"c"
	"runtime"
	"sync/atomic"
)

extern func fire(f c.Func[func()])
extern func changes()
extern func changed() c.int

var other, seen atomic.Int64

extern func hit() { starts() }

extern func quiet() {}

func starts() {
	for range 100 {
		go ends()
	}
}

func ends() {
	runtime.Pin()
	unsafe { other.Add(int64(changed())) }
	seen.Add(1)
}

func main() {
	STARTS
	for seen.Load() < 100 {
		runtime.Yield()
	}
	println("changed:", other.Load(), "seen:", seen.Load())
}
`

const inBeginnings = `#define _GNU_SOURCE
#include <pthread.h>
#include <sched.h>
#include <signal.h>
#include <string.h>

static void (*given)(void);
static int several;

static void ran(int number) { given(); }

void fire(void (*f)(void)) {
	struct sigaction a;
	memset(&a, 0, sizeof a);
	given = f;
	a.sa_handler = ran;
	sigaction(SIGUSR1, &a, 0);
	raise(SIGUSR1);
}

void changes(void) {
	sigset_t set;
	sigemptyset(&set);
	sigaddset(&set, SIGUSR1);
	pthread_sigmask(SIG_BLOCK, &set, 0);
#ifdef __linux__
	cpu_set_t all, one;
	sched_getaffinity(0, sizeof all, &all);
	several = CPU_COUNT(&all) > 1;
	CPU_ZERO(&one);
	for (int i = 0; i < CPU_SETSIZE; i++) {
		if (CPU_ISSET(i, &all)) {
			CPU_SET(i, &one);
			break;
		}
	}
	sched_setaffinity(0, sizeof one, &one);
#endif
}

int changed(void) {
	sigset_t set;
	pthread_sigmask(SIG_BLOCK, 0, &set);
	int held = sigismember(&set, SIGUSR1);
#ifdef __linux__
	cpu_set_t now;
	sched_getaffinity(0, sizeof now, &now);
	if (several && held != (CPU_COUNT(&now) == 1)) return 1000;
#endif
	return held;
}
`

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
	// The same where the threads are made by the first `go` of the program, on a thread that C has changed: in a handler
	// that holds its signal back, or after a goroutine was pinned there. The thread sanitizer refuses memory that is
	// asked for in a handler, also in one of a signal that comes when it is called for.
	{"the first goroutine is started in a handler", strings.Replace(beginnings, "STARTS", `unsafe { fire(hit) }`, 1), inBeginnings,
		[][]string{{}, {"-O"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=4"}, {"CB_PROCS=4", "CB_SLICE=0"}, {"CB_SEED=1"}}, 0, "changed: 0 seen: 100\n", ``},
	{"the first goroutine is started on a thread that was lent", strings.Replace(beginnings, "STARTS", `runtime.Pin()
	unsafe { changes() }
	runtime.Unpin()
	starts()
	runtime.Pin() // no other goroutine is to have this thread, and nobody asks for a turn in between`, 1), inBeginnings,
		[][]string{{}, {"-O"}, {"-O", "--sanitize=runtime"}}, []threading{{"CB_PROCS=1", "CB_SLICE=100000000"}, {"CB_PROCS=4", "CB_SLICE=100000000"}, {"CB_PROCS=4", "CB_SLICE=0"}}, 0, "changed: 0 seen: 100\n", ``},
	// Who does not pin the goroutine says that the thread is as good as any other, and all are as it is then.
	{"main changes its thread without keeping it", strings.Replace(beginnings, "STARTS", `unsafe { changes() }
	starts()`, 1), inBeginnings,
		[][]string{{}, {"-O"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=4"}, {"CB_PROCS=4", "CB_SLICE=0"}, {"CB_SEED=1"}}, 0, "changed: 100 seen: 100\n", ``},
	// A function that C has called and that has returned holds the goroutine nowhere, so this is as without it.
	{"main changes its thread after C has called a function", strings.Replace(beginnings, "STARTS", `unsafe { fire(quiet) }
	unsafe { changes() }
	starts()`, 1), inBeginnings,
		[][]string{{}, {"-O"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=4"}, {"CB_PROCS=4", "CB_SLICE=0"}, {"CB_SEED=1"}}, 0, "changed: 100 seen: 100\n", ``},
	// A handler holds its signal back until it ends, and the function that waits goes on only then. A thread that is
	// made meanwhile does not begin as the one in the handler is.
	{"a handler in a function that may wait", `package main

import (
	"c"
	"runtime"
	"sync"
	"sync/atomic"
)

extern func arm(f c.Func[func()])
extern blocking func fire()
extern func heldBack() c.int

var hits, threads, changed atomic.Int64

extern func hit() { hits.Add(1) }

// ends has a thread of its own, which ends with it. So others are made all the time.
func ends() {
	runtime.Pin()
	threads.Add(1)
	unsafe {
		if heldBack() != 0 {
			changed.Add(1)
		}
	}
}

func main() {
	unsafe { arm(hit) }
	wg := shared(sync.WaitGroup{})
	for range 8 {
		wg.Go(func() {
			for range 100 {
				inner := shared(sync.WaitGroup{})
				for range 2 {
					inner.Go(func() { ends() })
				}
				unsafe { fire() }
				inner.Wait()
			}
		})
	}
	wg.Wait()
	println(hits.Load(), threads.Load(), changed.Load())
}
`, `#include <pthread.h>
#include <signal.h>
#include <string.h>

static void (*given)(void);

static void ran(int number) { given(); }

void arm(void (*f)(void)) {
	struct sigaction a;
	memset(&a, 0, sizeof a);
	given = f;
	a.sa_handler = ran;
	sigaction(SIGUSR1, &a, 0);
}

void fire(void) { raise(SIGUSR1); }

int heldBack(void) {
	sigset_t set;
	pthread_sigmask(SIG_BLOCK, 0, &set);
	return sigismember(&set, SIGUSR1);
}
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=runtime"}, {"-O", "--sanitize=thread"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=2"}, {"CB_PROCS=4"}}, 0, "800 1600 0\n", ``},
	// Most of these signals come while the runtime is on its way into C or back from there. Each worker is counted
	// once all the same, and none is left out while a handler gives the turn away. The thread sanitizer is not for
	// this one: it hands signals on later, where the thread may already wait for work.
	{"signals on the way into a function that may wait", `package main

import (
	"c"
	"runtime"
	"sync"
	"sync/atomic"
)

extern func arm(f c.Func[func()])
extern func disarm()
extern blocking func nothing()
extern func works(microseconds c.int)
extern func most() c.int

var hits atomic.Int64
var over atomic.Bool

extern func hit() {
	if hits.Add(1)%16 == 0 {
		runtime.Yield()
	}
}

// atATime returns how many goroutines have computed at a time.
func atATime() c.int {
	wg := shared(sync.WaitGroup{})
	for range 20 {
		wg.Go(func() {
			for range 20 {
				unsafe { works(50) }
				runtime.Yield()
			}
		})
	}
	wg.Wait()
	unsafe { return most() }
}

func main() {
	runtime.Pin() // the signals are for this thread
	wg := shared(sync.WaitGroup{})
	for range 4 {
		wg.Go(func() {
			for !over.Load() {
				unsafe { works(5) }
				runtime.Yield()
			}
		})
	}
	unsafe { arm(hit) }
	for hits.Load() < 3000 {
		unsafe { nothing() }
	}
	unsafe { disarm() }
	over.Store(true)
	wg.Wait()
	unsafe { _ = most() }
	println(atATime(), "at a time")
}
`, `#include <pthread.h>
#include <signal.h>
#include <stdatomic.h>
#include <string.h>
#include <time.h>

static void (*given)(void);
static pthread_t main_thread, sender;
static atomic_int over, now, seen;

static void spins(int microseconds) {
	struct timespec a, b;
	clock_gettime(CLOCK_MONOTONIC, &a);
	do clock_gettime(CLOCK_MONOTONIC, &b);
	while ((b.tv_sec - a.tv_sec) * 1000000 + (b.tv_nsec - a.tv_nsec) / 1000 < microseconds);
}

static void ran(int number) { given(); }

static void *sends(void *none) {
	while (!atomic_load(&over)) {
		pthread_kill(main_thread, SIGUSR1);
		spins(5);
	}
	return none;
}

void arm(void (*f)(void)) {
	struct sigaction a;
	memset(&a, 0, sizeof a);
	given = f;
	a.sa_handler = ran;
	a.sa_flags = SA_RESTART;
	sigaction(SIGUSR1, &a, 0);
	main_thread = pthread_self();
	pthread_create(&sender, 0, sends, 0);
}

// disarm lets the last signal come before it returns: it is not to meet a thread that waits for work.
void disarm(void) {
	atomic_store(&over, 1);
	pthread_join(sender, 0);
	signal(SIGUSR1, SIG_IGN);
}

void nothing(void) {}

void works(int microseconds) {
	int n = atomic_fetch_add(&now, 1) + 1, m = atomic_load(&seen);
	while (n > m && !atomic_compare_exchange_weak(&seen, &m, n)) {}
	spins(microseconds);
	atomic_fetch_sub(&now, 1);
}

int most(void) { return atomic_exchange(&seen, 0); }
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=address"}}, []threading{{"CB_PROCS=1", "CB_SLICE=1000000"}}, 0, "1 at a time\n", ``},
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
	// No place is there for all, so each has to leave its own to another one, and no monitor helps.
	{"functions that wait for each other", `package main

import (
	"c"
	"sync"
)

extern blocking func meet(n c.int) c.int

func main() {
	wg := shared(sync.WaitGroup{})
	for range 20 {
		wg.Go(func() {
			for range 50 {
				unsafe { meet(20) }
			}
		})
	}
	wg.Wait()
	println("all have met")
}
`, `#include <pthread.h>

static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t all = PTHREAD_COND_INITIALIZER;
static int here, rounds;

int meet(int n) {
	pthread_mutex_lock(&lock);
	int round = rounds;
	if (++here == n) {
		here = 0;
		rounds++;
		pthread_cond_broadcast(&all);
	}
	while (round == rounds) pthread_cond_wait(&all, &lock);
	pthread_mutex_unlock(&lock);
	return round;
}
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=thread"}, {"--sanitize=address"}}, []threading{{"CB_PROCS=1", "CB_SLICE=0"}, {"CB_PROCS=2", "CB_SLICE=0"}, {"CB_PROCS=8", "CB_SLICE=0"}, {"CB_PROCS=3", "CB_SLICE=40"}}, 0, "all have met\n", ``},
	// Who is made ready after the function began to wait finds that place too. main waits in C, for what the
	// goroutine does that it has woken before, and which waits for one more.
	// The first goroutine has no worker until it starts another one, and does so out of the function that waits.
	{"the first one is started out of a function that waits", `package main

import "c"

extern blocking func loops(round c.Func[func(c.int) c.int], rounds c.int) c.int
extern func rings()

var asked = make(chan int, 100)

extern func round(n c.int) c.int {
	if n == 0 {
		go func() {
			for range asked {
				unsafe { rings() }
			}
		}()
	}
	asked <- 1
	return 1
}

func main() {
	unsafe { println(loops(round, 50)) }
}
`, `#include <pthread.h>

static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t rung = PTHREAD_COND_INITIALIZER;
static int count;

void rings(void) {
	pthread_mutex_lock(&lock);
	count++;
	pthread_cond_signal(&rung);
	pthread_mutex_unlock(&lock);
}

// Calls the program, and waits until a goroutine has rung as often.
int loops(int (*round)(int), int rounds) {
	int sum = 0;
	for (int i = 0; i < rounds; i++) {
		sum += round(i);
		pthread_mutex_lock(&lock);
		while (count <= i) pthread_cond_wait(&rung, &lock);
		pthread_mutex_unlock(&lock);
	}
	return sum;
}
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=thread"}}, []threading{{"CB_PROCS=1", "CB_SLICE=0"}, {"CB_PROCS=2", "CB_SLICE=0"}, {"CB_PROCS=1"}}, 0, "50\n", ``},
	// Each has waited in C, and then computes for long: no more of them do so at a time than there are places, once
	// the monitor has asked for their turns.
	{"no more compute at a time than there are places", `package main

import (
	"c"
	"sync"
)

extern blocking func usleep(microseconds c.uint) c.int

//cb:symbol usleep
extern func holds(microseconds c.uint) c.int

extern func works(late c.int)
extern func most() c.int
extern func held() c.int

func step(late c.int) {
	unsafe { works(late) }
}

// run returns how many computed at a time, and how many of them the system held up for almost a turn, on a machine
// that has much else to do: another one runs in the place of such a one with good reason.
func run(blocks bool) (int, int) {
	wg := shared(sync.WaitGroup{})
	for range 12 {
		wg.Go(func() {
			unsafe {
				if blocks {
					usleep(50000)
				} else {
					holds(50000)
				}
			}
			for i := range 200 {
				step(c.int(i / 150))
			}
		})
	}
	wg.Wait()
	unsafe { return int(most()), int(held()) }
}

func main() {
	for _, blocks := range []bool{true, false} {
		n, late := run(blocks)
		for range 2 {
			if n <= 3 || late == 0 {
				break
			}
			n, late = run(blocks)
		}
		if n > 3 && late == 0 {
			println(n, "at a time")
		}
	}
	println("done")
}
`, `#include <stdatomic.h>
#include <time.h>

static atomic_int now, seen, waited;

static long timeOf(clockid_t clock) {
	struct timespec t;
	clock_gettime(clock, &t);
	return t.tv_sec * 1000000 + t.tv_nsec / 1000;
}

// Computes for a millisecond, and counts how many do so at a time.
void works(int late) {
	int n = atomic_fetch_add(&now, 1) + 1, m = atomic_load(&seen);
	while (late && n > m && !atomic_compare_exchange_weak(&seen, &m, n)) {}
	long began = timeOf(CLOCK_MONOTONIC);
	for (long from = timeOf(CLOCK_THREAD_CPUTIME_ID); timeOf(CLOCK_THREAD_CPUTIME_ID) - from < 1000;) {}
	if (timeOf(CLOCK_MONOTONIC) - began > 9000) atomic_fetch_add(&waited, 1);
	atomic_fetch_sub(&now, 1);
}

int most(void) { return atomic_exchange(&seen, 0); }
int held(void) { return atomic_exchange(&waited, 0); }
`, [][]string{{"-O"}}, []threading{{"CB_PROCS=1"}, {"CB_PROCS=2"}}, 0, "done\n", ``},
	{"one is made ready while another one waits in C", `package main

extern func let()
extern blocking func until(n int32)

func main() {
	a, b := make(chan int), make(chan int)
	go func() {
		for v := range a {
			b <- v
		}
		close(b)
	}()
	go func() {
		for range b {
			unsafe { let() }
		}
	}()
	for i := range 200 {
		a <- i
		unsafe { until(int32(i + 1)) }
	}
	close(a)
	println("done")
}
`, `#include <pthread.h>

static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t more = PTHREAD_COND_INITIALIZER;
static int now;

void let(void) {
	pthread_mutex_lock(&lock);
	now++;
	pthread_cond_signal(&more);
	pthread_mutex_unlock(&lock);
}

void until(int n) {
	pthread_mutex_lock(&lock);
	while (now < n) pthread_cond_wait(&more, &lock);
	pthread_mutex_unlock(&lock);
}
`, [][]string{{}, {"-O"}, {"-O", "--sanitize=thread"}, {"--sanitize=address"}}, []threading{{"CB_PROCS=1", "CB_SLICE=0"}, {"CB_PROCS=2", "CB_SLICE=0"}, {"CB_PROCS=4", "CB_SLICE=0"}, {"CB_PROCS=2", "CB_SLICE=40"}}, 0, "done\n", ``},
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
	// The same calls of C come to both places. The first race is none, and the second is found with this option alone.
	{"a race behind one that is none", `package main

import (
	"c"
	"runtime"
	"sync"
)

extern func count(n c.int)

func main() {
	all := shared(sync.WaitGroup{})
	for range 12 {
		all.Go(func() {
			for range 50 {
				unsafe { count(1) }
				runtime.Yield()
			}
		})
	}
	all.Wait()
	println("not reached")
}
`, `static _Thread_local int mine;
static int everybodys;

static __attribute__((noinline)) void add(int *at, int n) { *at += n; }

void count(int n) {
	int *both[] = {&mine, &everybodys};
	for (int i = 0; i < 2; i++) add(both[i], n);
}
`, [][]string{{"--sanitize=thread"}, {"-O", "--sanitize=thread"}}, []threading{{"CB_PROCS=1", eachRace}, {"CB_PROCS=4", eachRace}}, 66, "", `=+\nWARNING: ThreadSanitizer: data race (?s:.*everybodys.*)`},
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

// eachRace has the thread sanitizer look at a race also where it found one between the same calls before.
const eachRace = "TSAN_OPTIONS=atexit_sleep_ms=100:suppress_equal_stacks=0"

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
// their own again and again. It prints how many compute at a time, and for how many calls the system held one up.
const crowded = `package main

import (
	"c"
	"runtime"
	"sync"
)

extern func works(microseconds c.int)
extern func most() c.int
extern func late() c.int

// Each call of a function of comeback is a place where a goroutine may be asked for its turn.
func step() {
	unsafe { works(700) }
}

func main() {
	wg := shared(sync.WaitGroup{})
	for range 4 {
		wg.Go(func() {
			for range 200 {
				step()
			}
		})
	}
	wg.Go(func() {
		for range 200 {
			inner := shared(sync.WaitGroup{})
			for range 12 {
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
	unsafe { println(most(), late()) }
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

static atomic_int now, seen, held;

static long timeOf(clockid_t clock) {
	struct timespec t;
	clock_gettime(clock, &t);
	return t.tv_sec * 1000000 + t.tv_nsec / 1000;
}

// works computes for some time, and counts how many do so at a time.
void works(int microseconds) {
	int n = atomic_fetch_add(&now, 1) + 1, m = atomic_load(&seen);
	while (n > m && !atomic_compare_exchange_weak(&seen, &m, n)) {}
	long began = timeOf(CLOCK_MONOTONIC);
	for (long from = timeOf(CLOCK_THREAD_CPUTIME_ID); timeOf(CLOCK_THREAD_CPUTIME_ID) - from < microseconds;) {}
	if (timeOf(CLOCK_MONOTONIC) - began > microseconds + 3000) atomic_fetch_add(&held, 1);
	atomic_fetch_sub(&now, 1);
}

int most(void) { return atomic_load(&seen); }
int late(void) { return atomic_load(&held); }
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{"-O"}, []string{dir})
	if program == "" {
		return
	}
	// Where the machine has much else to do, the system holds a thread up now and then, and another one runs in its
	// place with good reason. Such a run says nothing. One mistake in the measure shows in every second run.
	runs, more := 0, []string{}
	for tries := 0; tries < 60 && runs < 12 && (runs < 6 || len(more) > 0); tries++ {
		res, err := inThreads(program, threading{"CB_PROCS=1"})
		if err != nil || res.Exit != 0 {
			t.Fatalf("%v: status %d, and the output is\n%s%s", err, res.Exit, res.Stdout, res.Stderr)
		}
		most, late, _ := strings.Cut(strings.TrimSpace(res.Stdout), " ")
		if late != "0" {
			continue
		}
		runs++
		if most != "1" {
			more = append(more, most)
		}
	}
	if len(more) > 2 {
		t.Errorf("with one place, so many goroutines computed at a time in %d of %d runs: %s", len(more), runs, strings.Join(more, " "))
	}
	if runs < 6 {
		t.Logf("the machine has too much else to do: only %d runs in which it held no thread up", runs)
	}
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
