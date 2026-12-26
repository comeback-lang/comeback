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

// goroutines are how the names of the run cases begin that start goroutines.
var goroutines = regexp.MustCompile(`^go_`)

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
}

// A way to run a program with goroutines: on so many threads, or in an order that a seed decides.
type threading struct{ variable, value string }

func (w threading) String() string { return w.variable + "=" + w.value }

// TestThreads runs the programs with goroutines on several threads, and on one in orders that a
// seed decides. Each does what its case expects, with its lines in any order. They are built
// plainly, with the address sanitizer, and with the one for threads, which watches the program in
// one build and the runtime as well in another.
//
// Use `just race`. `just stress 60` runs the same programs again and again for so many seconds,
// without the sanitizers, which are slow. Without CB_THREADS the test is skipped.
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
	if os.Getenv("CB_THREADS") == "" {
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
		ways = append(ways, threading{"CB_PROCS", strconv.Itoa(n)})
	}
	for i := range seeds {
		ways = append(ways, threading{"CB_SEED", strconv.Itoa((round-1)*seeds + i + 1)})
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
	cmd.Env = append([]string{"TSAN_OPTIONS=atexit_sleep_ms=100"}, append(os.Environ(), way.String())...)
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

func down(n int) int { return down(n+1) + n }

func index(xs []int, i int) int { return xs[i] }

func touch(at uintptr) int {
	unsafe { return int(*unsafe.Ptr[int8](unsafe.Pointer(at))) }
}

// beyond touches the guard of its stack, as a function of C does that takes more than is left.
func beyond() {
	x := 1
	at := uintptr(unsafe.Pointer(unsafe.Addr(&x)))
	println(touch(at - at%(1<<20) + 65535))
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
	threads    int    // how many it needs, since some goroutines never give their turn away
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
}

// TestEndsOfThreads: a program ends once, with one whole report, whoever else is about to end it or
// goes on. No line of the output is mixed with another one.
func TestEndsOfThreads(t *testing.T) {
	whole(t)
	if os.Getenv("CB_THREADS") == "" {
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
				if err := os.WriteFile(path, []byte(strings.Replace(together, "BODY", p.body, 1)), 0o644); err != nil {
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
						ways = []threading{{"CB_PROCS", strconv.Itoa(p.threads)}}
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
	if os.Getenv("CB_THREADS") == "" {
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
			if err := os.WriteFile(path, []byte(strings.Replace(together, "BODY", p.body, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			program := builtFor(t, build, p.flags, []string{path})
			if program == "" {
				return
			}
			for round := 1; round <= p.rounds && !t.Failed(); round++ {
				res, err := inThreads(program, threading{"CB_PROCS", p.threads})
				if err != nil || res.Exit != 0 || res.Stdout != "all have run\n" || res.Stderr != "" {
					t.Errorf("%v, status %d, and the output is\n%s%s", err, res.Exit, res.Stdout, res.Stderr)
				}
			}
		})
	}
}

// races are programs in which two goroutines use a place at the same time, one of them to write it.
var races = []struct{ name, body string }{
	{"a variable that two goroutines change", `func main() {
	at := counter()
	n := counter()
	for range 2 {
		go func() {
			meet(at, 3)
			unsafe { *n += 1 }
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
		unsafe { *n = 1 }
		meet(at, 4)
	}()
	meet(at, 2)
	unsafe { println(*n) }
	meet(at, 4)
}`},
}

// TestRacesAreFound: the thread sanitizer reports a race of the program.
func TestRacesAreFound(t *testing.T) {
	whole(t)
	if os.Getenv("CB_THREADS") == "" {
		t.Skip("the suite of threads is off; run `just race`")
	}
	build := runner(os.Getenv("CB_BIN"))
	for _, p := range races {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "races.cb")
			if err := os.WriteFile(path, []byte(strings.Replace(together, "BODY", p.body, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			program := builtFor(t, build, []string{"--sanitize=thread"}, []string{path})
			if program == "" {
				return
			}
			// Where both run on one thread, or the one long before the other, it may be missed.
			var res golden.Result
			for range 20 {
				var err error
				if res, err = inThreads(program, threading{"CB_PROCS", "4"}); err != nil {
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

// TestNumberOfThreads: a program has as many threads as it is told to have at most, starts them when
// there is work, and runs with those that the system gives it.
func TestNumberOfThreads(t *testing.T) {
	whole(t)
	if os.Getenv("CB_THREADS") == "" {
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
		name, value, _ := strings.Cut(setting, "=")
		if res, err := inThreads(program, threading{name, value}); err != nil || res.Exit != 0 || res.Stdout != "100000\n" || res.Stderr != "" {
			t.Errorf("%s: %v, status %d, and the output is\n%s%s", setting, err, res.Exit, res.Stdout, res.Stderr)
		}
	}
	// The user has more than one process, so the system gives no thread but the first. It does not
	// count those of the administrator. The sh of some systems has no such limit.
	cmd := exec.Command("bash", "-c", "ulimit -u 1 && exec \"$0\"", program)
	cmd.Env = append(os.Environ(), "CB_PROCS=8")
	if out, err := cmd.CombinedOutput(); err != nil && !errors.Is(err, exec.ErrNotFound) || err == nil && string(out) != "100000\n" {
		t.Errorf("with no more threads: %v, and the output is\n%s", err, out)
	}
	if runtime.GOOS != "linux" {
		return
	}
	// Where there is room for some hundred stacks, no thread keeps one that is free from the others.
	cmd = exec.Command("bash", "-c", "ulimit -v 1000000 && exec \"$0\"", program)
	cmd.Env = append(os.Environ(), "CB_PROCS=16")
	if out, err := cmd.CombinedOutput(); err != nil && !errors.Is(err, exec.ErrNotFound) || err == nil && string(out) != "100000\n" {
		t.Errorf("with few stacks: %v, and the output is\n%s", err, out)
	}
	// A process that may use one processor has one thread.
	cmd = exec.Command("taskset", "-c", "0", program)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "CB_PROCS=") })
	if out, err := cmd.CombinedOutput(); err != nil && !errors.Is(err, exec.ErrNotFound) || err == nil && string(out) != "100000\n" {
		t.Errorf("on one processor: %v, and the output is\n%s", err, out)
	}
}
