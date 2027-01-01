package tests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/comeback-lang/comeback/tests/golden"
)

// goroutines are how the names of the run cases begin that start goroutines, or wait for others.
var goroutines = regexp.MustCompile(`^(go|chan|select|sync)_`)

// onOneThread names the cases of these whose output is that of goroutines that take turns on one
// thread, and says what depends on it. They are left to the suites that run on one.
var onOneThread = map[string]string{
	"go_and_an_error_of_main":           "how many turns another goroutine has had when the program ends",
	"go_ends_with_main":                 "that a goroutine has not begun when the program ends",
	"go_error_waits_for_another":        "which of two panics comes first",
	"go_in_init_waits_for_main":         "that goroutines have run when the program ends",
	"go_literal_captures_last":          "that goroutines have run when the program ends",
	"go_literal_owns_what_it_captures":  "that goroutines have run when the program ends",
	"go_literal_takes_the_whole":        "that goroutines have run when the program ends",
	"go_method_through_a_pointer":       "that one goroutine is done when another one uses what it has changed",
	"go_panic_ends_the_program":         "how many turns the others have had when the program ends",
	"go_panic_outlives_main":            "that a goroutine has panicked when `main` returns",
	"go_takes_over_what_the_call_needs": "that goroutines have run when the program ends",

	"sync_lock_tried_while_another_wakes": "that a goroutine which was woken has not run yet",
}

// A way to run a program with goroutines, as the variables of the environment that say it: on so
// many threads, with turns of so many microseconds, or in an order that a seed decides.
type threading []string

func (w threading) String() string { return strings.Join(w, " ") }

// oneThread is the way in which every other suite runs its programs.
var oneThread = threading{"CB_PROCS=1", "CB_SLICE=0"}

// environment is that of the tests with a way in place of oneThread.
func (w threading) environment() []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return slices.Contains(oneThread, v) })
	return append(env, w...)
}

// TestThreads runs the programs with goroutines on several threads, and on one in orders that a
// seed decides. Each does what its case expects, with its lines in any order. They are built
// plainly, with the address sanitizer, and with the one for threads, which watches the program in
// one build and the runtime as well in another.
//
// Use `just race`. `just stress 60` runs the same programs again and again for so many seconds,
// without the sanitizers, which are slow. Without CB_RACE the test is skipped.
func TestThreads(t *testing.T) {
	names := map[string]bool{}
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	cases = slices.DeleteFunc(cases, func(c golden.Case) bool { return !goroutines.MatchString(c.Name) })
	for _, c := range cases {
		names[c.Name] = true
	}
	for name := range onOneThread {
		if !names[name] {
			t.Errorf("there is no case %s that starts goroutines", name)
		}
	}
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	cases = slices.DeleteFunc(cases, func(c golden.Case) bool { return onOneThread[c.Name] != "" })
	shard := part(t)
	cases = inPart(shard, cases)
	seconds, _ := strconv.Atoi(os.Getenv("CB_STRESS"))
	builds := [][]string{{}, {"-O"}, {"--sanitize=address"}, {"-O", "--sanitize=thread"}, {"--sanitize=runtime"}, {"-O", "--sanitize=runtime"}}
	if seconds > 0 {
		builds = [][]string{{"-O"}}
	}
	build := runner(os.Getenv("CB_BIN"))
	until := time.Now().Add(time.Duration(seconds) * time.Second)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, flags := range builds {
				program := builtFor(t, build, flags, c.Target())
				if program == "" {
					continue
				}
				for round := 1; round == 1 || seconds > 0 && time.Now().Before(until) && !t.Failed(); round++ {
					for _, way := range threadings(round, len(flags) > 0 && strings.HasPrefix(flags[len(flags)-1], "--sanitize")) {
						res, err := inThreads(program, way)
						if err != nil {
							t.Errorf("%v, %v: %v", flags, way, err)
							continue
						}
						for _, problem := range golden.CheckInAnyOrder(c, res) {
							t.Errorf("%v, %v: %s", flags, way, problem)
						}
					}
				}
			}
		})
	}
	fmt.Printf("threads%s: %d run cases\n", ofPart(shard), len(cases))
}

// threadings returns the ways to run a program in a round. A slow one has fewer of them.
func threadings(round int, slow bool) []threading {
	ways := []threading{}
	counts, seeds := []int{1, 2, 4, 16}, 4
	if slow {
		counts, seeds = []int{1, 2, 8}, 2
	}
	for _, n := range counts {
		ways = append(ways, threading{"CB_PROCS=" + strconv.Itoa(n)})
	}
	// Nearly every goroutine is asked to give its turn away here, wherever it calls a function.
	for _, n := range counts[1:] {
		ways = append(ways, threading{"CB_PROCS=" + strconv.Itoa(n), "CB_SLICE=" + strconv.Itoa(20*n)})
	}
	for i := range seeds {
		ways = append(ways, threading{"CB_SEED=" + strconv.Itoa((round-1)*seeds+i+1)})
	}
	return ways
}

// builtFor builds a program with some flags, and returns its path, or "" where that failed.
func builtFor(t *testing.T, build golden.Runner, flags []string, source []string) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), "program")
	built, err := build(append(append([]string{"build", "-o", program}, flags...), source...))
	if err != nil || built.Exit != 0 {
		t.Errorf("%v: cb build: %v, exit code %d\n%s", flags, err, built.Exit, built.Stderr)
		return ""
	}
	return program
}

// inThreads runs a program in a way. One that does not end, since it waits for what never comes, is
// stopped after a minute.
func inThreads(program string, way threading) (golden.Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program)
	// The thread sanitizer waits for a second before a program ends, for what the others may still do.
	cmd.Env = append([]string{"TSAN_OPTIONS=atexit_sleep_ms=100"}, way.environment()...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return golden.Result{}, fmt.Errorf("the program did not end within a minute; it wrote\n%s%s", stdout.String(), stderr.String())
	}
	res := golden.Result{Stdout: stdout.String(), Stderr: stderr.String()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		res.Exit = exit.ExitCode()
		return res, nil
	}
	return res, err
}

// together starts goroutines that wait for each other, so that all of them do what follows at the
// same time, and has `main` do something else meanwhile.
const together = `package main

import (
	"c"
	"runtime"
	"unsafe"
)

extern func atoi(text unsafe.Pointer) c.int
extern func calloc(n c.size_t, size c.size_t) unsafe.Pointer
extern func puts(text unsafe.Pointer) c.int
extern func time(at unsafe.Pointer) c.long
extern func usleep(microseconds uint32) c.int

var many = 8

func seconds() int { unsafe { return int(time(unsafe.Null)) } }

// waitFor looks at a number until it is n, and gives its turn to nobody meanwhile. Its thread sleeps
// now and then: where the threads are more than the processors, another one has to run.
func waitFor(at unsafe.Ptr[int], n int, what string) {
	until := seconds() + 25
	unsafe {
		for tries := 1; unsafe.AtomicLoad(at) != n; tries++ {
			if tries%1000 == 0 {
				usleep(10)
			}
			if tries%100000 == 0 && seconds() > until {
				panic(what)
			}
		}
	}
}

// counter returns a number that outlives the function which asks for it, since the goroutines go
// on while the program ends.
func counter() unsafe.Ptr[int] { unsafe { return unsafe.Ptr[int](calloc(1, 8)) } }

// Two of them that are still in use, for the address sanitizer, when main has returned.
var numbers = [2]unsafe.Ptr[int]{counter(), counter()}

func meet(at unsafe.Ptr[int], n int) {
	unsafe {
		unsafe.AtomicAdd(at, 1)
		for unsafe.AtomicLoad(at) < n {
			runtime.Yield()
		}
	}
}

func down(n int) int { return down(n+1)*2 + n }

func index(xs []int, i int) int { return xs[i] }

// beyond has a function of C touch the guard of its stack, as one does that takes more than is left. Only a
// stack that C runs on is sure to have a guard.
func beyond() {
	x := 1
	at := uintptr(unsafe.Pointer(unsafe.Addr(&x)))
	unsafe { println(atoi(unsafe.Pointer(at - at%(1<<20) + 65535))) }
}

func recovers(at unsafe.Ptr[int], n int) {
	defer func() {
		unsafe { unsafe.AtomicStore(at, 1) }
		if n < 0 {
			recover()
		}
	}()
	if n == 0 {
		panic("the end")
	}
	recovers(at, n-1)
}

// waits gives turns away until a number is reached.
func waits(at unsafe.Ptr[int], n int) {
	unsafe {
		for unsafe.AtomicLoad(at) < n {
			runtime.Yield()
		}
	}
}

func forever() {
	for {
		runtime.Yield()
	}
}

type Failed struct{ why string }

func (f Failed) Error() string {
	runtime.Yield()
	return "failed: " + f.why
}

type Twice struct{}

func (t Twice) Error() string { panic(Slow{turns: 100}) }

type Slow struct{ turns int }

func (s Slow) Error() string {
	for range s.turns {
		runtime.Yield()
	}
	return "slow"
}

BODY
`

// ends are programs of which several goroutines come to the end at once, or while others go on.
var ends = []struct {
	name, body string
	exit       int
	stdout     string // a pattern of every line
	stderr     string // a pattern of the whole
	threads    int    // how many it needs, since some goroutines never give their turn away and none is asked
	faults     bool   // it touches the guard of a stack, which a sanitizer reports by itself
}{
	{"panics at once", `func main() {
	at := counter()
	for i := range many {
		go func() {
			meet(at, many)
			panic("the number " + string('0'+rune(i)))
		}()
	}
	forever()
}`, 2, ``, `panic: the number \d
(  .*\n)+  started at ends.cb:\d+:3, in main.main
`, 0, false},
	{"errors at once", `func main() {
	at := counter()
	for i := range many {
		go func() {
			meet(at, many)
			panic(Failed{why: string('0'+rune(i))})
		}()
	}
	forever()
}`, 2, ``, `panic: failed: \d
(.|\n)*`, 0, false},
	{"overflows at once", `func main() {
	at := counter()
	for range many {
		go func() {
			meet(at, many)
			println(down(1))
		}()
	}
	forever()
}`, 2, ``, `fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)+  started at ends.cb:\d+:3, in main.main
note: .*
`, 0, false},
	{"overflows in C at once", `func main() {
	at := counter()
	for range many {
		go func() {
			meet(at, many)
			beyond()
		}()
	}
	forever()
}`, 2, ``, `fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*  started at ends.cb:\d+:3, in main.main
note: a function of C .*
`, 0, true},
	{"overflows of both kinds at once", `func main() {
	at := counter()
	for i := range many {
		go func() {
			meet(at, many)
			if i == 0 {
				beyond()
			}
			println(down(1))
		}()
	}
	forever()
}`, 2, ``, `fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*note: .*
`, 0, true},
	// The thread that comes to the guard is lost for the others, and the text needs a turn.
	{"an overflow in C while a text is asked for", `func main() {
	at := counter()
	go func() {
		meet(at, 2)
		panic(Slow{turns: 100})
	}()
	go func() {
		meet(at, 2)
		for range 20 {
			runtime.Yield()
		}
		beyond()
	}()
	forever()
}`, 2, ``, `(panic: slow\n(  .*\n)+|fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*note: a function of C .*
(the program was about to end by this panic, and the method .Error. of its value did not return in time:
(  .*\n)+)?)`, 0, true},
	// Here one thread runs them all, so the method never gets another turn.
	{"an overflow in C while the text of an error of main is asked for", `func main() (! error) {
	at := counter()
	go func() {
		meet(at, 2)
		for range 20 {
			runtime.Yield()
		}
		beyond()
	}()
	meet(at, 2)
	return Slow{turns: 100}
}`, 2, ``, `fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*note: a function of C .*
the program was about to end with the error that .main. returned, and its method .Error. did not return in time
`, 1, true},
	{"an overflow in C while the text of a second panic is asked for", `func main() {
	at := counter()
	go func() {
		meet(at, 2)
		for range 20 {
			runtime.Yield()
		}
		beyond()
	}()
	meet(at, 2)
	panic(Twice{})
}`, 2, ``, `fatal error: a panic left the method .main.Twice.Error., which was called for the text of a panic
fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*note: a function of C .*
the program was about to end by this panic, and the method .Error. of its value did not return in time:
  at .*, in main.Twice.Error
the text was for this panic:
  at .*, in main.main
`, 1, true},
	{"an overflow in C while the value of a panic is cleaned up", `type Held struct{ turns int }

func (h inout Held) cleanup() {
	for range h.turns {
		runtime.Yield()
	}
}

func main() {
	at := counter()
	go func() {
		meet(at, 2)
		for range 20 {
			runtime.Yield()
		}
		beyond()
	}()
	meet(at, 2)
	panic(Held{turns: 100})
}`, 2, ``, `panic: \(Held\)
note: a value of this type has no text: .*
(  .*\n)+fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*note: a function of C .*
the program was about to end by the panic above, and a cleanup method of what it held did not return in time
`, 1, true},
	{"an overflow in C while the error of main is cleaned up", `type Held struct{ turns int }

func (h Held) Error() string { return "held" }

func (h inout Held) cleanup() {
	for range h.turns {
		runtime.Yield()
	}
}

func main() (! error) {
	at := counter()
	go func() {
		meet(at, 2)
		for range 20 {
			runtime.Yield()
		}
		beyond()
	}()
	meet(at, 2)
	return Held{turns: 100}
}`, 2, ``, `error: held
fatal error: stack overflow: a goroutine may use 1 MB of stack
(  .*\n)*note: a function of C .*
the program was about to end with the error above, which .main. returned, and a cleanup method of what it held did not return in time
`, 1, true},
	{"main returns while a panic is searched for again", `func main() {
	at := counter()
	go recovers(at, 20)
	unsafe {
		for unsafe.AtomicLoad(at) == 0 {
			runtime.Yield()
		}
	}
}`, 2, ``, `panic: the end
(  .*\n)+`, 0, false},
	{"what C has gathered", `func main() {
	at := counter()
	for range many {
		go func() {
			unsafe { puts(unsafe.StringData("a line of C\x00")) }
			meet(at, many+1)
			meet(at, 2*many+2)
		}()
	}
	meet(at, many+1)
}`, 0, `a line of C`, ``, 0, false},
	{"what C has gathered when main fails", `func main() (! error) {
	at := counter()
	go func() {
		unsafe { puts(unsafe.StringData("a line of C\x00")) }
		meet(at, 2)
		meet(at, 4)
	}()
	meet(at, 2)
	return Failed{why: "the end"}
}`, 1, `a line of C`, `error: failed: the end
`, 0, false},
	{"every kind of end at once", `func main() {
	at := counter()
	for i := range many {
		go func() {
			meet(at, many)
			switch i % 3 {
			case 0:
				println(down(1))
			case 1:
				println(index([]int{1}, i))
			default:
				panic("a panic")
			}
		}()
	}
	forever()
}`, 2, ``, `(fatal error: stack overflow|panic: ).*\n(.|\n)*`, 0, false},
	{"main returns while others print", `func main() {
	at := counter()
	for i := range many {
		go func() {
			meet(at, many+1)
			for k := 0; ; k++ {
				println("line", k, "of", i, "in full")
				runtime.Yield()
			}
		}()
	}
	meet(at, many+1)
	for range 50 {
		runtime.Yield()
	}
}`, 0, `line \d+ of \d in full`, ``, 0, false},
	{"main fails while others compute", `func main() (! error) {
	at := counter()
	for i := range many {
		go func() {
			held := []int{i, 2, 3}
			meet(at, many+1)
			for {
				held[1] += held[0]
			}
		}()
	}
	meet(at, many+1)
	return Failed{why: "the end"}
}`, 1, ``, `error: failed: the end
`, 16, false},
	{"a panic while others print and compute", `func main() {
	at := counter()
	for i := range many {
		go func() {
			held := []int{i, 2, 3}
			meet(at, many+1)
			for i%2 == 0 {
				held[1] += held[0]
			}
			for {
				println("line of", i)
				runtime.Yield()
			}
		}()
	}
	meet(at, many+1)
	println("main ends")
	panic("the end")
}`, 2, `line of \d|main ends`, `panic: the end
(  .*\n)+`, 16, false},
	// Each goroutine is started at about the time at which the other thread finds nothing to do and
	// goes to sleep. This one never gives its turn away, so nobody else will run what it starts.
	{"a thread that is about to sleep", `func main() {
	at, sum, until := numbers[0], 0, seconds()+25
	for i := range 10000 {
		go func() { unsafe { unsafe.AtomicStore(at, i+1) } }()
		waitFor(at, i+1, "a goroutine waits while a thread sleeps")
		for k := range i % 300 {
			sum ^= k * i
		}
		if seconds() > until {
			break
		}
	}
	println("all have run", sum >= 0)
}`, 0, `all have run true`, ``, 2, false},
	// What a goroutine starts waits at its thread. When it computes from then on, another thread has
	// to look there, also one that never runs out of goroutines.
	{"what waits at a goroutine that computes", `func main() {
	ran, done := numbers[0], numbers[1]
	for range 40 {
		go func() {
			unsafe {
				for unsafe.AtomicLoad(done) == 0 {
					runtime.Yield()
				}
			}
		}()
	}
	go func() {
		for range 100 {
			go func() { unsafe { unsafe.AtomicAdd(ran, 1) } }()
		}
		waitFor(ran, 100, "nobody has run what this one has started")
		unsafe { unsafe.AtomicStore(done, 1) }
	}()
	unsafe {
		for unsafe.AtomicLoad(done) == 0 {
			runtime.Yield()
		}
	}
	println("all have run")
}`, 0, `all have run`, ``, 2, false},
	{"a turn given away while others wait elsewhere", `func main() {
	ran := numbers[0]
	go func() {
		for i := range 1000 {
			go func() { unsafe { unsafe.AtomicAdd(ran, 1) } }()
			waitFor(ran, i+1, "nobody has run what this one has started")
		}
	}()
	unsafe {
		for unsafe.AtomicLoad(ran) < 1000 {
			runtime.Yield()
		}
	}
	println("all have run")
}`, 0, `all have run`, ``, 2, false},
	// Whoever calls Each knows itself by the lock that it has, which the other one waits for.
	{"a call of Each that never returns", `import (
	"sync"
	"sync/atomic"
)

func main() {
	held, came := shared(sync.NewMutex(0)), shared(atomic.Int64{})
	row := make([]int, 2)
	held.Lock(func(h inout int) {
		sync.Each(&row, func(i int, x inout int) {
			came.Add(1)
			for came.Load() < 2 {
			}
			defer func() {
				if recover() != none {
					println("held here")
				}
			}()
			held.Lock(func(h inout int) { h++ })
		})
	})
}`, 2, `held here`, `fatal error: every goroutine is asleep

goroutine 1 waits for the other goroutines of a ` + "`sync.Each`" + `, at ends.cb:12:3, in main.main.func1
goroutine 2 waits to lock a ` + "`sync.Mutex`" + `, at ends.cb:21:4, in .*
  started at ends.cb:12:3, in .*
`, 2, false},
}

// textOf returns the program for a body, which has the functions of together at hand, or says itself what
// it imports.
func textOf(body string) string {
	if strings.HasPrefix(body, "import ") {
		return "package main\n\n" + body + "\n"
	}
	return strings.Replace(together, "BODY", body, 1)
}

// TestEndsOfThreads: a program ends once, with one whole report, whoever else is about to end it or
// goes on. No line of the output is mixed with another one.
func TestEndsOfThreads(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	rounds := 4
	if os.Getenv("CB_STRESS") != "" {
		rounds = 40
	}
	for _, p := range ends {
		builds := [][]string{{}, {"-O"}, {"--sanitize=address"}, {"-O", "--sanitize=thread"}, {"--sanitize=runtime"}}
		if p.faults {
			builds = builds[:2]
		}
		for _, flags := range builds {
			t.Run(p.name+strings.Join(append([]string{""}, flags...), " "), func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "ends.cb")
				if err := os.WriteFile(path, []byte(textOf(p.body)), 0o644); err != nil {
					t.Fatal(err)
				}
				program := builtFor(t, build, flags, []string{path})
				if program == "" {
					return
				}
				lines, report := regexp.MustCompile(`^(?:`+p.stdout+`)$`), regexp.MustCompile(`^(?:`+p.stderr+`)$`)
				for round := 1; round <= rounds && !t.Failed(); round++ {
					ways := threadings(round, true)
					if p.threads > 0 {
						ways = []threading{{"CB_PROCS=" + strconv.Itoa(p.threads), "CB_SLICE=0"}}
					}
					for _, way := range ways {
						res, err := inThreads(program, way)
						if err != nil {
							t.Errorf("%v: %v", way, err)
							continue
						}
						for line := range strings.SplitSeq(strings.TrimSuffix(res.Stdout, "\n"), "\n") {
							if line != "" && !lines.MatchString(line) {
								t.Errorf("%v: the output has the line %q", way, line)
								break
							}
						}
						if res.Exit != p.exit || !report.MatchString(res.Stderr) {
							t.Errorf("%v: status %d, want %d, and the report is\n%s", way, res.Exit, p.exit, res.Stderr)
						}
					}
				}
			})
		}
	}
}

// TestStacksOfThreads: a goroutine that is started finds a stack where there is one, also where the
// other threads keep some for later, or where the last new one has just been handed out.
func TestStacksOfThreads(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range []struct {
		name, body string
		flags      []string
		threads    string
		rounds     int
	}{
		// There is room for 4096 stacks of this size, and each of eight threads keeps up to 64.
		{"stacks that other threads keep", `func holder(met unsafe.Ptr[int], ends unsafe.Ptr[int]) {
	mine := counter()
	unsafe {
		meet(met, 8)
		for range 60 {
			go func() { unsafe.AtomicAdd(mine, 1) }()
		}
		for unsafe.AtomicLoad(mine) < 60 {
			runtime.Yield()
		}
		unsafe.AtomicAdd(met, 1)
		if unsafe.AtomicAdd(ends, 1) <= 6 {
			for unsafe.AtomicLoad(ends) >= 0 {
			}
		}
	}
}

func main() {
	met, ends := numbers[0], numbers[1]
	for range 8 {
		go holder(met, ends)
	}
	unsafe {
		for unsafe.AtomicLoad(ends) < 8 {
			runtime.Yield()
		}
	}
	for i := range 4080 {
		go forever()
		if i%16 == 0 {
			runtime.Yield()
		}
	}
	unsafe { unsafe.AtomicStore(ends, -100) }
	println("all have run")
}`, []string{"--stack-size=1GB"}, "8", 3},
		// The thread sanitizer has 248 of them, and uses none again while there are new ones. Eight
		// goroutines are started at the same time again and again, also when only a few are left. The
		// three before them see to it that the new ones do not last for all eight of a turn.
		{"stacks that are used again at last", `func starter(met unsafe.Ptr[int], ran unsafe.Ptr[int]) {
	unsafe {
		for i := range 50 {
			unsafe.AtomicAdd(met, 1)
			waitFor(met, 8*(i+1), "a thread is missing")
			go func() { unsafe.AtomicAdd(ran, 1) }()
			for unsafe.AtomicLoad(ran) < 8*(i+1) {
				runtime.Yield()
			}
		}
	}
}

func main() {
	met, ran := numbers[0], numbers[1]
	for range 3 {
		go runtime.Yield()
	}
	for range 8 {
		go starter(met, ran)
	}
	unsafe {
		for unsafe.AtomicLoad(ran) < 400 {
			runtime.Yield()
		}
	}
	println("all have run")
}`, []string{"--sanitize=thread", "--stack-size=1GB"}, "8", 10},
	} {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "stacks.cb")
			if err := os.WriteFile(path, []byte(textOf(p.body)), 0o644); err != nil {
				t.Fatal(err)
			}
			program := builtFor(t, build, p.flags, []string{path})
			if program == "" {
				return
			}
			for round := 1; round <= p.rounds && !t.Failed(); round++ {
				res, err := inThreads(program, threading{"CB_PROCS=" + p.threads, "CB_SLICE=0"})
				if err != nil || res.Exit != 0 || res.Stdout != "all have run\n" || res.Stderr != "" {
					t.Errorf("%v, status %d, and the output is\n%s%s", err, res.Exit, res.Stdout, res.Stderr)
				}
			}
		})
	}
}

// turns are programs in which goroutines never give their turn away, though others wait for one. A body
// that imports packages is a program without what the others share.
var turns = []struct{ name, body, stdout string }{
	{"calls of package sync", `import "sync"

func main() {
	wg, once := shared(sync.WaitGroup{}), shared(sync.Once{})
	once.Do(func() { println("once") }) // here, since the program may end before a goroutine has written
	for range 300 {
		go func() {
			for {
				once.Do(func() { println("twice") })
				wg.Add(1)
				wg.Done()
			}
		}()
	}
	done := make(chan int, 1)
	go func() { done <- 3 }()
	println("came", <-done or { 0 })
}`, "once\ncame 3\n"},
	{"flags of package atomic", `import "sync/atomic"

func main() {
	ready, taken := shared(atomic.Bool{}), shared(atomic.Uint32{})
	for range 100 {
		go func() {
			for !ready.Load() {
			}
		}()
		go func() {
			for taken.Or(1)&2 == 0 && !taken.CompareAndSwap(5, 6) {
			}
		}()
	}
	go func() {
		ready.Store(true)
		taken.Store(2)
	}()
	for !ready.Load() || taken.Load()&2 == 0 {
	}
	println("go on")
}`, "go on\n"},
	{"calls", `func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func main() {
	stop, ended := numbers[0], numbers[1]
	for range 5 {
		go func() {
			unsafe {
				for unsafe.AtomicLoad(stop) == 0 {
					_ = fib(15)
				}
				unsafe.AtomicAdd(ended, 1)
			}
		}()
	}
	go func() {
		println("it has its turn")
		unsafe { unsafe.AtomicStore(stop, 1) }
	}()
	_ = fib(35)
	waits(ended, 5)
	println("all have ended")
}`, "it has its turn\nall have ended\n"},
	// There are fewer threads than goroutines, however many stand in: only who is asked lets the last
	// one run.
	{"calls, on more goroutines than there can be threads", `func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func main() {
	stop, ended := numbers[0], numbers[1]
	for range 150 {
		go func() {
			unsafe {
				for unsafe.AtomicLoad(stop) == 0 {
					_ = fib(15)
				}
				unsafe.AtomicAdd(ended, 1)
			}
		}()
	}
	go func() {
		println("it has its turn")
		unsafe { unsafe.AtomicStore(stop, 1) }
	}()
	waits(ended, 150)
	println("all have ended")
}`, "it has its turn\nall have ended\n"},
	// Beyond 128 that wait at a worker the newest runs first, and the oldest have their turn as well.
	{"calls, on so many goroutines that the newest runs first", `func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func main() {
	begun, ended := numbers[0], numbers[1]
	for range 230 {
		go func() {
			unsafe {
				unsafe.AtomicAdd(begun, 1)
				for unsafe.AtomicLoad(begun) < 230 {
					_ = fib(15)
				}
				unsafe.AtomicAdd(ended, 1)
			}
		}()
	}
	waits(ended, 230)
	println("all have ended")
}`, "all have ended\n"},
	// Nobody can be asked here, so other threads run the ones that wait.
	{"loops without a call", `func main() {
	stop, ended := numbers[0], numbers[1]
	for range 5 {
		go func() {
			unsafe {
				for unsafe.AtomicLoad(stop) == 0 {
				}
				unsafe.AtomicAdd(ended, 1)
			}
		}()
	}
	go func() {
		println("it has its turn")
		unsafe { unsafe.AtomicStore(stop, 1) }
	}()
	waits(ended, 5)
	println("all have ended")
}`, "it has its turn\nall have ended\n"},
	{"functions of C that sleep", `func main() {
	ended := numbers[0]
	for range 8 {
		go func() {
			unsafe {
				usleep(900000)
				println("C is done")
				unsafe.AtomicAdd(ended, 1)
			}
		}()
	}
	go func() { println("it has its turn") }()
	waits(ended, 8)
}`, "it has its turn\n" + strings.Repeat("C is done\n", 8)},
	// Nobody has a turn before main runs, however long that takes.
	{"an init that waits for C", `var names []int

func init() {
	go func() {
		println("it sees", len(names))
		unsafe { unsafe.AtomicStore(numbers[0], 1) }
	}()
	for i := range 40 {
		names = append(names, i)
		if i == 20 {
			unsafe { usleep(150000) }
		}
	}
	println("init is over")
}

func main() { waits(numbers[0], 1) }`, "init is over\nit sees 40\n"},
	// The system gives no thread for a while, and then it does. It does not count those of the
	// administrator, for whom this is the case above.
	{"loops without a call, and no thread to stand in at first", `extern func getrlimit(what c.int, to unsafe.Pointer) c.int
extern func setrlimit(what c.int, from unsafe.Pointer) c.int

func spin(at unsafe.Ptr[int]) {
	unsafe {
		for unsafe.AtomicLoad(at) == 0 {
		}
	}
}

func main() {
	stop, ended := numbers[0], numbers[1]
	unsafe {
		var before, none [2]uint64
		getrlimit(NPROC, unsafe.Addr(&before))
		none = before
		none[0] = 1
		go func() {
			spin(stop)
			unsafe.AtomicAdd(ended, 1)
		}()
		setrlimit(NPROC, unsafe.Addr(&none))
		for range 5 {
			go func() {
				spin(stop)
				unsafe.AtomicAdd(ended, 1)
			}()
		}
		go func() { unsafe.AtomicStore(stop, 1) }()
		usleep(200000)
		setrlimit(NPROC, unsafe.Addr(&before))
	}
	spin(stop)
	waits(ended, 6)
	println("all have ended")
}`, "all have ended\n"},
	// The threads that stood in go away again, and are there the next time.
	{"loops without a call, again and again", `func main() {
	stop, ended := numbers[0], numbers[1]
	all := 0
	for round := range 20 {
		for range 3 {
			go func() {
				unsafe {
					for unsafe.AtomicLoad(stop) <= round {
					}
					unsafe.AtomicAdd(ended, 1)
				}
			}()
		}
		go func() { unsafe { unsafe.AtomicStore(stop, round+1) } }()
		all += 3
		waits(ended, all)
		for range round * 50 {
			go func() { unsafe { unsafe.AtomicAdd(ended, 1) } }()
		}
		all += round * 50
		waits(ended, all)
	}
	println("all have ended")
}`, "all have ended\n"},
	// More of them than threads can stand in for: each has to give its turn away.
	{"channels at which nobody waits", `func spin(c chan int) {
	c <- 1
	for {
		v := <-c or return
		c <- v
	}
}

func main() {
	done := make(chan int)
	for range 100 {
		go spin(make(chan int, 1))
	}
	go func() { done <- 1 }()
	println("came", <-done or { 0 })
}`, "came 1\n"},
	{"a select that never waits", `func main() {
	done, over := make(chan int), make(chan bool)
	for range 100 {
		go func() {
			n := 0
			for {
				select {
				case <-over:
					return
				default:
					n++
					if n < 0 {
						return
					}
				}
			}
		}()
	}
	go func() { done <- 2 }()
	println("came", <-done or { 0 })
	close(over)
}`, "came 2\n"},
}

// TestTurnsOfThreads: a goroutine that waits is given a turn also where all that run keep theirs.
// One that calls functions is asked to give its turn away, and beside one that cannot be asked
// another thread stands in.
func TestTurnsOfThreads(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range turns {
		for _, flags := range [][]string{{}, {"-O"}, {"--sanitize=address"}, {"-O", "--sanitize=thread"}, {"--sanitize=runtime"}} {
			t.Run(p.name+strings.Join(append([]string{""}, flags...), " "), func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "turns.cb")
				text := textOf(p.body)
				ways := []threading{{"CB_PROCS=1"}, {"CB_PROCS=2"}, {"CB_PROCS=4", "CB_SLICE=100"}}
				if strings.HasPrefix(p.body, "import ") {
					// Nobody looks at one thread that runs them all in the order of a seed: there each call has to
					// ask by itself whether others wait.
					ways = append(ways, threading{"CB_SEED=1"}, threading{"CB_SEED=2"})
				}
				text = strings.ReplaceAll(text, "NPROC", map[string]string{"linux": "6", "darwin": "7"}[runtime.GOOS])
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				program := builtFor(t, build, flags, []string{path})
				if program == "" {
					return
				}
				for _, way := range ways {
					res, err := inThreads(program, way)
					if err != nil || res.Exit != 0 || res.Stdout != p.stdout || res.Stderr != "" {
						t.Errorf("%v: %v, status %d, and the output is\n%s%s", way, err, res.Exit, res.Stdout, res.Stderr)
					}
				}
			})
		}
	}
}

// writers has two goroutines change a value that eight others read all the time.
const writers = `package main

import (
	"sync"
	"sync/atomic"
)

func main() {
	m, over := shared(sync.NewRWMutex(0)), shared(atomic.Bool{})
	readers, writers := shared(sync.WaitGroup{}), shared(sync.WaitGroup{})
	for range 8 {
		readers.Go(func() {
			for !over.Load() {
				m.RLock(func(v int) {
					for i := range 5000 {
						if v == -i-1 {
							println(i)
						}
					}
				})
			}
		})
	}
	for range 2 {
		writers.Go(func() {
			for range 10000 {
				m.Lock(func(v inout int) { v++ })
			}
		})
	}
	writers.Wait()
	over.Store(true)
	readers.Wait()
	println(m.RLockGet(func(v int) int { return v }))
}
`

// TestWritersGetTheirTurn: two goroutines that change a value are not held up by those that read it. Where
// one of the two is given the lock, and those that read run before it does, the program needs minutes.
func TestWritersGetTheirTurn(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	path := filepath.Join(t.TempDir(), "writers.cb")
	if err := os.WriteFile(path, []byte(writers), 0o644); err != nil {
		t.Fatal(err)
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{"-O"}, []string{path})
	if program == "" {
		return
	}
	for _, way := range []threading{{"CB_PROCS=2"}, {"CB_PROCS=4"}, {"CB_SEED=1"}} {
		if res, err := inThreads(program, way); err != nil || res.Exit != 0 || res.Stdout != "20000\n" || res.Stderr != "" {
			t.Errorf("%v: %v, status %d, and the output is\n%s%s", way, err, res.Exit, res.Stdout, res.Stderr)
		}
	}
}

// taken writes which of four goroutines had a lock. Each keeps it for about a tenth of a millisecond, and
// lets the others run meanwhile, so all of them wait for longer than the lock lets them compete for it.
const taken = `package main

import (
	"runtime"
	"sync"
)

func main() {
	order, wg := shared(sync.NewMutex([]int{})), shared(sync.WaitGroup{})
	for who := range 4 {
		wg.Go(func() {
			for range 30 {
				order.Lock(func(all inout var []int) {
					n := 0
					for i := range 100000 {
						n += i * who
					}
					if n == 7 {
						println(n) // it never is, but n is needed
					}
					all = append(all, who)
					runtime.Yield()
				})
			}
		})
	}
	wg.Wait()
	order.Lock(func(all inout []int) {
		for _, who := range all {
			print(who)
		}
		println()
	})
}
`

// TestSeedsDecide: with a seed the goroutines take their turns, and a lock, in one order in every run,
// however long a run takes, and in another order with another seed.
func TestSeedsDecide(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	path := filepath.Join(t.TempDir(), "taken.cb")
	if err := os.WriteFile(path, []byte(taken), 0o644); err != nil {
		t.Fatal(err)
	}
	orders := map[string]bool{}
	for _, flags := range [][]string{{}, {"-O"}} {
		program := builtFor(t, runner(os.Getenv("CB_BIN")), flags, []string{path})
		if program == "" {
			return
		}
		for _, seed := range []string{"CB_SEED=1", "CB_SEED=2", "CB_SEED=3"} {
			first := ""
			for range 4 {
				res, err := inThreads(program, threading{seed})
				if err != nil || res.Exit != 0 || len(res.Stdout) != 4*30+1 || res.Stderr != "" {
					t.Fatalf("%s: %v, status %d, and the output is\n%s%s", seed, err, res.Exit, res.Stdout, res.Stderr)
				}
				if first == "" {
					first = res.Stdout
				}
				if res.Stdout != first {
					t.Fatalf("%v, %s: one run gave the lock in the order\n%sand another one in\n%s", flags, seed, first, res.Stdout)
				}
			}
			orders[first] = true
		}
	}
	if len(orders) < 2 {
		t.Error("three seeds gave one order")
	}
}

// gone uses a variable of a function that has returned.
const gone = `package main

import (
	"runtime"
	"unsafe"
)

type Block struct{ a [8]int64 }

func fill(b inout Block, n int) {
	if n > 0 {
		b.a[n&7] = int64(n)
		fill(&b, n-1)
	}
}

func gone(n int) unsafe.Ptr[int64] {
	b := Block{}
	fill(&b, 5+n)
	return unsafe.Addr(&b.a[3])
}

func main() {
	go func() { println("another one") }()
	runtime.Yield()
	p := gone(1)
	unsafe { println(*p) }
}
`

// TestGoneFramesAreFound: the address sanitizer sees that a program with goroutines uses what lay in
// the frame of a function that has returned, as in one without them.
func TestGoneFramesAreFound(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	path := filepath.Join(t.TempDir(), "gone.cb")
	if err := os.WriteFile(path, []byte(gone), 0o644); err != nil {
		t.Fatal(err)
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{"--sanitize=address"}, []string{path})
	if program == "" {
		return
	}
	for _, way := range []threading{{"CB_PROCS=1"}, {"CB_SEED=4"}} {
		res, err := inThreads(program, append(way, "ASAN_OPTIONS=detect_stack_use_after_return=1"))
		if err != nil || res.Exit == 0 || !strings.Contains(res.Stderr, "stack-use-after-return") {
			t.Errorf("%v: %v, status %d, and the output is\n%s%s", way, err, res.Exit, res.Stdout, res.Stderr)
		}
	}
}

// used says how much memory a program has, in KB, on each system.
var used = map[string]string{
	"linux": `extern func open(path unsafe.Pointer, flags c.int, ...) c.int
extern func read(file c.int, to unsafe.Pointer, n c.size_t) c.ssize_t
extern func close(file c.int) c.int
extern func sysconf(name c.int) c.long

func used() int {
	var text [100]byte
	unsafe {
		file := open(unsafe.StringData("/proc/self/statm\x00"), 0)
		read(file, unsafe.Addr(&text), 100)
		close(file)
		n, i := 0, 0
		for text[i] != ' ' {
			i++
		}
		for i++; text[i] != ' '; i++ {
			n = n*10 + int(text[i]-'0')
		}
		return n * int(sysconf(30)) / 1024
	}
}`,
	"darwin": `extern func getpid() c.int
extern func proc_pid_rusage(process c.int, kind c.int, to unsafe.Pointer) c.int

func used() int {
	var numbers [64]uint64
	unsafe { proc_pid_rusage(getpid(), 0, unsafe.Addr(&numbers)) }
	return int(numbers[9] / 1024)
}`,
}

// unused has many goroutines at once use much of their stacks, three times, and nobody any stack in
// between. MEASURED is set where a sanitizer does not keep memory of its own.
const unused = `package main

import (
	"c"
	"runtime"
	"unsafe"
)

extern func usleep(microseconds c.uint) c.int

USED

type Count struct{ n unsafe.Cell[int64] }

func (f Count) add(by int64) { unsafe { unsafe.AtomicAdd(unsafe.CellData(&f.n), by) } }

func (f Count) get() int64 { unsafe { return unsafe.AtomicLoad(unsafe.CellData(&f.n)) } }

// down returns n. What it has on the stack is needed when the calls below it have returned.
func down(n int) int {
	var room [64]int
	for i := range 64 {
		room[i] = n + i
	}
	if n == 0 {
		return 0
	}
	below := down(n - 1)
	return room[below%64] - below%64
}

func main() {
	const measured, count = MEASURED, 2000
	for range 3 {
		here, sum := shared(Count{}), shared(Count{})
		for range count {
			go func() {
				here.add(1)
				for here.get() < count {
					runtime.Yield()
				}
				sum.add(int64(down(100)))
				here.add(1)
			}()
		}
		for here.get() < 2*count {
			runtime.Yield()
		}
		println("sum", sum.get())
		most := used()
		if measured && most < 50000 {
			println("the stacks took no more than", most, "KB")
		}
		for tries := 0; tries < 200 && (measured && used() > most/4 || !measured && tries < 5); tries++ {
			unsafe { usleep(50000) }
		}
		if measured && used() > most/4 {
			println("of", most, "KB the program kept", used())
		}
	}
}
`

// TestUnusedStacks: the memory of stacks that nobody has needed for some time goes back to the
// system, and a goroutine that is given such a stack finds it as good as new.
func TestUnusedStacks(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, flags := range [][]string{{}, {"-O"}, {"--sanitize=address"}, {"-O", "--sanitize=thread"}, {"--sanitize=runtime"}} {
		t.Run(strings.Join(append([]string{"as built"}, flags...), " "), func(t *testing.T) {
			measured := !strings.Contains(strings.Join(flags, " "), "sanitize")
			text := strings.NewReplacer("USED", used[runtime.GOOS], "MEASURED", strconv.FormatBool(measured)).Replace(unused)
			path := filepath.Join(t.TempDir(), "unused.cb")
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			program := builtFor(t, build, flags, []string{path})
			if program == "" {
				return
			}
			for _, way := range []threading{{"CB_PROCS=1", "CB_SLICE=100"}, {"CB_PROCS=4", "CB_SLICE=100"}} {
				res, err := inThreads(program, way)
				if err != nil || res.Exit != 0 || res.Stdout != strings.Repeat("sum 200000\n", 3) || res.Stderr != "" {
					t.Errorf("%v: %v, status %d, and the output is\n%s%s", way, err, res.Exit, res.Stdout, res.Stderr)
				}
			}
		})
	}
}

// races are programs in which two goroutines use a place at the same time, one of them to write it.
// Each of them sleeps behind that, on its thread: until it wakes up it does nothing that would order
// what the other one does after its own, so the race is there also where the two run in turn.
var races = []struct{ name, body string }{
	{"a variable that two goroutines change", `func main() {
	at := counter()
	n := counter()
	for range 2 {
		go func() {
			meet(at, 3)
			unsafe { *n += 1; usleep(30000) }
			meet(at, 5)
		}()
	}
	meet(at, 5)
}`},
	{"an argument that is printed", `func main() {
	at := counter()
	n := counter()
	go func() {
		meet(at, 2)
		unsafe { *n = 1; usleep(30000) }
		meet(at, 4)
	}()
	meet(at, 2)
	unsafe { println(*n); usleep(30000) }
	meet(at, 4)
}`},
}

// TestRacesAreFound: the thread sanitizer reports a race of the program.
func TestRacesAreFound(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range races {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "races.cb")
			if err := os.WriteFile(path, []byte(textOf(p.body)), 0o644); err != nil {
				t.Fatal(err)
			}
			program := builtFor(t, build, []string{"--sanitize=thread"}, []string{path})
			if program == "" {
				return
			}
			// Where both run on one thread it is missed, which happens in one run out of four.
			var res golden.Result
			for range 20 {
				var err error
				if res, err = inThreads(program, threading{"CB_PROCS=4"}); err != nil {
					t.Fatal(err)
				}
				if res.Exit != 0 && strings.Contains(res.Stderr, "WARNING: ThreadSanitizer: data race") {
					return
				}
			}
			t.Errorf("no race was found; the last run ended with status %d and wrote\n%s", res.Exit, res.Stderr)
		})
	}
}

// counts starts goroutines and says how many have run.
const counts = `package main

import (
	"runtime"
	"unsafe"
)

func main() {
	n := 0
	at := unsafe.Addr(&n)
	for i := range 10000 {
		for range 10 {
			go func() { unsafe { unsafe.AtomicAdd(at, 1) } }()
		}
		unsafe {
			for unsafe.AtomicLoad(at) < 10*(i+1) {
				runtime.Yield()
			}
		}
	}
	println(n)
}
`

// answers has a goroutine that calls nothing, and one more that waits for the worker of it. That of
// main has yielded a few times for nobody when it is asked for its turn, which it gives away.
const answers = `package main

import (
	"c"
	"runtime"
	"unsafe"
)

extern func calloc(n c.size_t, size c.size_t) unsafe.Pointer
extern func usleep(n c.uint) c.int

func counter() unsafe.Ptr[int] { unsafe { return unsafe.Ptr[int](calloc(1, 8)) } }

var stage, flag = counter(), counter()

func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func main() {
	go func() {
		unsafe {
			for unsafe.AtomicLoad(stage) == 0 {
			}
			go func() { unsafe.AtomicStore(flag, 1) }()
			for unsafe.AtomicLoad(flag) == 0 {
			}
			unsafe.AtomicStore(stage, 2)
		}
	}()
	unsafe {
		usleep(3000)
		for range 3 {
			runtime.Yield()
		}
		unsafe.AtomicStore(stage, 1)
		for unsafe.AtomicLoad(stage) != 2 {
			_ = fib(12)
		}
		usleep(50000)
	}
}
`

// TestWhoAnswersIsNotReplaced: no thread is started in the place of one whose goroutine gives its
// turn away when it is asked.
func TestWhoAnswersIsNotReplaced(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the threads of a program are counted where Linux lists them")
	}
	path := filepath.Join(t.TempDir(), "answers.cb")
	if err := os.WriteFile(path, []byte(answers), 0o644); err != nil {
		t.Fatal(err)
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{}, []string{path})
	if program == "" {
		return
	}
	// Two that run goroutines and the one that looks at them. On a machine with much to do a thread may
	// be stopped for long, and then another one stands in for it with good reason.
	most := 0
	for range 20 {
		cmd := exec.Command(program)
		cmd.Env = threading{"CB_PROCS=2"}.environment()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		over := make(chan error, 1)
		go func() { over <- cmd.Wait() }()
		most = 0
		for ends := false; !ends; {
			select {
			case err := <-over:
				if err != nil {
					t.Fatal(err)
				}
				ends = true
			case <-time.After(2 * time.Millisecond):
				tasks, _ := os.ReadDir("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/task")
				most = max(most, len(tasks))
			}
		}
		if most == 3 {
			return
		}
	}
	t.Errorf("the program had %d threads, and not 3", most)
}

// TestNumberOfThreads: a program has as many threads as it is told to have at most, starts them when
// there is work, and runs with those that the system gives it.
func TestNumberOfThreads(t *testing.T) {
	whole(t)
	if os.Getenv("CB_RACE") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	path := filepath.Join(t.TempDir(), "counts.cb")
	if err := os.WriteFile(path, []byte(counts), 0o644); err != nil {
		t.Fatal(err)
	}
	program := builtFor(t, runner(os.Getenv("CB_BIN")), []string{}, []string{path})
	if program == "" {
		return
	}
	for _, setting := range []string{"CB_PROCS=", "CB_PROCS=0", "CB_PROCS=x", "CB_PROCS=3x", "CB_PROCS=5000", "CB_PROCS=99999999999999999999", "CB_SEED=0", "CB_SEED=18446744073709551615", "CB_SEED="} {
		if res, err := inThreads(program, threading{setting}); err != nil || res.Exit != 0 || res.Stdout != "100000\n" || res.Stderr != "" {
			t.Errorf("%s: %v, status %d, and the output is\n%s%s", setting, err, res.Exit, res.Stdout, res.Stderr)
		}
	}
	// The user has more than one process, so the system gives no thread but the first. It does not
	// count those of the administrator. The sh of some systems has no such limit.
	cmd := exec.Command("bash", "-c", "ulimit -u 1 && exec \"$0\"", program)
	cmd.Env = threading{"CB_PROCS=8"}.environment()
	if out, err := cmd.CombinedOutput(); err != nil && !errors.Is(err, exec.ErrNotFound) || err == nil && string(out) != "100000\n" {
		t.Errorf("with no more threads: %v, and the output is\n%s", err, out)
	}
	if runtime.GOOS != "linux" {
		return
	}
	// Where there is room for some hundred stacks, no thread keeps one that is free from the others.
	cmd = exec.Command("bash", "-c", "ulimit -v 1000000 && exec \"$0\"", program)
	cmd.Env = threading{"CB_PROCS=16"}.environment()
	if out, err := cmd.CombinedOutput(); err != nil && !errors.Is(err, exec.ErrNotFound) || err == nil && string(out) != "100000\n" {
		t.Errorf("with few stacks: %v, and the output is\n%s", err, out)
	}
	// A process that may use one processor has one thread.
	cmd = exec.Command("taskset", "-c", "0", program)
	cmd.Env = threading{}.environment()
	if out, err := cmd.CombinedOutput(); err != nil && !errors.Is(err, exec.ErrNotFound) || err == nil && string(out) != "100000\n" {
		t.Errorf("on one processor: %v, and the output is\n%s", err, out)
	}
}
