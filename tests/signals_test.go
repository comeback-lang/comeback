package tests

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// These tests put a handler of a signal at each instruction that a program runs on its way into C and back, one
// after the other: the processor stops behind every instruction, and the handler calls a function of the program at
// the one that is asked for. What a handler may interrupt so is written in runtime/sched.cb, at comesFromC and waitsInC.

// stepping is the C side of both programs. It holds for Linux on x86-64.
const stepping = `#define _GNU_SOURCE
#include <signal.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>
#include <sys/syscall.h>
#include <time.h>
#include <ucontext.h>
#include <unistd.h>

extern char __executable_start, etext;
static void (*given)(void);
static volatile long wanted, passed;
static volatile int steps, done;

// trap runs behind each instruction. Those of the libraries are not counted.
static void trap(int number, siginfo_t *info, void *context) {
	greg_t *r = ((ucontext_t *)context)->uc_mcontext.gregs;
	char *here = (char *)r[REG_RIP];
	if (steps) r[REG_EFL] |= 0x100; else r[REG_EFL] &= ~0x100L;
	if (!steps || here < &__executable_start || here >= &etext || ++passed != wanted) return;
	steps = 0;
	done = 1;
	r[REG_EFL] &= ~0x100L;
	given();
}

void arm(void (*f)(void)) {
	struct sigaction a;
	memset(&a, 0, sizeof a);
	given = f;
	a.sa_flags = SA_SIGINFO | SA_RESTART;
	a.sa_sigaction = trap;
	sigaction(SIGTRAP, &a, 0);
}

static void starts(void) { steps = 1; __builtin_ia32_writeeflags_u64(__builtin_ia32_readeflags_u64() | 0x100); }
static void stops(void) { steps = 0; __builtin_ia32_writeeflags_u64(__builtin_ia32_readeflags_u64() & ~0x100ul); }

// from has the handler run at an instruction from here on. reached ends that, and reports whether there was such a one.
void from(long at) { wanted = at; passed = 0; done = 0; starts(); }
int reached(void) { stops(); return done; }

// Between rests and goesOn no instruction counts.
void rests(void) { stops(); }
void goesOn(void) { if (!done) starts(); }

long thread(void) { return syscall(SYS_gettid); }
void calls(void (*f)(void)) { f(); }
void callsAndWaits(void (*f)(void)) { f(); }
void nothing(void) {}
void shortly(void) { usleep(50); }

static long set(const char *name) { char *s = getenv(name); return s ? atol(s) : 0; }
long way(void) { return set("WAY"); }
long at(void) { return set("AT"); }
long apart(void) { return set("APART"); }

static atomic_int now, seen;

void works(int microseconds) {
	struct timespec a, b;
	int n = atomic_fetch_add(&now, 1) + 1, m = atomic_load(&seen);
	while (n > m && !atomic_compare_exchange_weak(&seen, &m, n)) {}
	clock_gettime(CLOCK_MONOTONIC, &a);
	do clock_gettime(CLOCK_MONOTONIC, &b);
	while ((b.tv_sec - a.tv_sec) * 1000000 + (b.tv_nsec - a.tv_nsec) / 1000 < microseconds);
	atomic_fetch_sub(&now, 1);
}

// tooMany reports whether more goroutines have computed at a time than there are places, and counts anew.
int tooMany(void) { return atomic_exchange(&seen, 0) > set("CB_PROCS"); }
`

const steppedDeclarations = `package main

import (
	"c"
	"runtime"
	"sync"
	"sync/atomic"
)

extern func arm(f c.Func[func()])
extern func from(at c.long)
extern func reached() c.int
extern func rests()
extern func goesOn()
extern func thread() c.long
extern func calls(f c.Func[func()])
extern blocking func callsAndWaits(f c.Func[func()])
extern blocking func nothing()
extern blocking func shortly()
extern func way() c.long
extern func at() c.long
extern func apart() c.long
extern func works(microseconds c.int)
extern func tooMany() c.int

var over atomic.Bool
var moved atomic.Int64

// within is a function that C has called. So its goroutine stays on its thread, whatever a handler has done.
extern func within() {
	unsafe {
		rests()
		was := thread()
		for range 3 {
			runtime.Yield()
		}
		if thread() != was {
			moved.Add(1)
		}
		goesOn()
	}
}

extern func yields() { runtime.Yield() }

func busy() {
	for !over.Load() {
		unsafe { works(5) }
		runtime.Yield()
	}
}
`

// stepped goes through five ways into C and back, and has a handler at each instruction of them, or at some that
// lie apart.
const stepped = steppedDeclarations + `
extern func handler() {
	unsafe {
		switch way() {
		case 1:
			shortly()
		case 2:
			runtime.Pin()
			runtime.Yield()
			runtime.Unpin()
		case 3:
			runtime.Yield()
			shortly()
		case 4:
			calls(yields)
			callsAndWaits(yields)
		}
	}
}

func main() {
	unsafe { arm(handler) }
	wg := shared(sync.WaitGroup{})
	for range 4 {
		wg.Go(func() { busy() })
	}
	least, next := 1000000, 1
	unsafe { next = int(apart()) }
	for into := range 5 {
		k := 1 + into
		for {
			unsafe {
				if into == 3 {
					runtime.Pin()
				}
				from(c.long(k))
				switch into {
				case 0:
					calls(within)
				case 1:
					nothing()
				case 2:
					runtime.Pin()
				case 3:
					runtime.Unpin()
				case 4:
					callsAndWaits(within)
				}
				last := reached() == 0
				if into == 2 {
					runtime.Unpin()
				}
				if last {
					break
				}
			}
			k += next
			runtime.Yield() // so that nobody takes this goroutine for one that is held up
		}
		least = min(least, k)
	}
	over.Store(true)
	wg.Wait()
	// The first round ends what is right: a worker that took the place of this one during the last call has gone
	// after some turns.
	for range 2 {
		unsafe { _ = tooMany() }
		for range 20 {
			wg.Go(func() {
				for range 20 {
					unsafe { works(50) }
					runtime.Yield()
				}
			})
		}
		wg.Wait()
	}
	unsafe { println("steps:", least > 5, "moved:", moved.Load(), "too many:", tooMany()) }
}
`

// steppedFirst has the first `go` of the program in the handler, so the goroutine gets its worker there.
var steppedFirst = strings.NewReplacer("\t\"sync\"\n", "", "extern func apart() c.long\n", "").Replace(steppedDeclarations) + `
extern func handler() {
	for range 6 {
		go busy()
	}
}

func main() {
	unsafe {
		arm(handler)
		from(at())
		calls(within)
		last := reached() == 0
		over.Store(true)
		println("last:", last, "moved:", moved.Load())
	}
}
`

func TestHandlersAtEachInstruction(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the program stops the processor behind each instruction, which is written for Linux on x86-64")
	}
	built := func(t *testing.T, text string, flags []string) string {
		dir := t.TempDir()
		for name, text := range map[string]string{"cb.mod": "module example.com/app\ncb 0.1\n", "main.cb": text, "app.c": stepping} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return builtFor(t, runner(os.Getenv("CB_BIN")), flags, []string{dir})
	}
	runs := func(t *testing.T, program, want string, env ...string) bool {
		// The monitor makes threads, and asks nobody for a turn in this time: the way through the scheduler, on which a
		// goroutine changes its stack, is no part of this, and no function of the program may be called there.
		res, err := inThreads(program, append(threading{"CB_SLICE=100000000"}, env...))
		if err != nil || res.Exit != 0 || res.Stdout != want {
			t.Errorf("%v: %v, status %d, want 0 and %q, and the output is\n%s%s", env, err, res.Exit, want, res.Stdout, res.Stderr)
			return false
		}
		return true
	}
	for _, flags := range [][]string{{}, {"-O"}} {
		name, apart := "plain", "APART=23" // it runs through many times more instructions
		if len(flags) != 0 {
			name, apart = flags[0], "APART=1"
		}
		t.Run("on the way "+name, func(t *testing.T) {
			t.Parallel()
			program := built(t, stepped, flags)
			for way := 0; way < 5 && program != ""; way++ {
				for _, procs := range []string{"CB_PROCS=1", "CB_PROCS=3"} {
					runs(t, program, "steps: true moved: 0 too many: 0\n", procs, apart, "WAY="+strconv.Itoa(way))
				}
			}
		})
		t.Run("with the first goroutine "+name, func(t *testing.T) {
			t.Parallel()
			program := built(t, steppedFirst, flags)
			for at, most := 1, 400; at < most && program != ""; at++ {
				res, err := inThreads(program, threading{"CB_PROCS=2", "CB_SLICE=100000000", "AT=" + strconv.Itoa(at)})
				if err == nil && res.Exit == 0 && res.Stdout == "last: true moved: 0\n" {
					if at < 10 {
						t.Errorf("no handler ran at instruction %d, though there are more", at)
					}
					return
				}
				if err != nil || res.Exit != 0 || res.Stdout != "last: false moved: 0\n" {
					t.Fatalf("at instruction %d: %v, status %d, and the output is\n%s%s", at, err, res.Exit, res.Stdout, res.Stderr)
				}
			}
			t.Error("the way into C has no end")
		})
	}
}
