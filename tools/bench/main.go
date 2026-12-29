// Command bench measures the programs in bench/ and compares them with the numbers that are kept
// beside them.
//
// Usage:
//
//	go run ./tools/bench [flags] [program ...]     (default: every program)
//
// Each program is built with `cb build -O` and run a few times. What is judged are the numbers that
// come out the same on a busy machine: the instructions of the program, its peak memory and the size
// of the executable. Its cycles are judged too, with a wide margin, since a program can lose most of
// its time without one more instruction. Times are shown and never judged.
//
// The exit status is 1 where a program got worse than its margin allows. A number that is meant to
// change is written to bench/numbers.json with -update, and the reason belongs in the commit.
//
// The numbers belong to a system, an architecture and a version of clang. Where there are none for
// these, or where the processor counts nothing, as on a virtual machine without such counters and on
// macOS, what is missing is shown as a dash and not judged.
//
// With -go the same programs in Go are built and run beside them, each as its user would run it, and
// the relation between the two is shown. Their output has to be the same.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// A result is what one program needed. A number that could not be counted is -1.
type result struct {
	Instructions int64 `json:"instructions"`
	Cycles       int64 `json:"cycles"`
	Peak         int64 `json:"peak_kb"`
	Size         int64 `json:"size"`

	wall float64 // seconds
}

// kept are the numbers of one system and architecture.
type kept struct {
	Clang    string            `json:"clang"` // the major version that made the programs
	Programs map[string]result `json:"programs"`
}

// A measure is one of the numbers, with how much worse it may get before the program counts as worse:
// by a part of what it was, and by an amount that is too small to matter.
type measure struct {
	name   string
	of     func(r result) int64
	part   float64
	amount int64
}

var measures = []measure{
	{"instructions", func(r result) int64 { return r.Instructions }, 0.01, 1_000_000},
	{"cycles", func(r result) int64 { return r.Cycles }, 0.15, 10_000_000},
	{"peak memory", func(r result) int64 { return r.Peak }, 0.03, 200},
	{"size", func(r result) int64 { return r.Size }, 0.01, 512},
}

// worse reports whether a number is beyond the margin of its measure, and better whether it is as far
// on the other side.
func (m measure) worse(before, now int64) bool {
	if before < 0 || now < 0 {
		return false
	}
	return now-before > max(m.amount, int64(m.part*float64(before)))
}

func (m measure) better(before, now int64) bool { return m.worse(now, before) }

// beyond reports whether one of the numbers is worse or better than its margin allows.
func (r result) beyond(now result) bool {
	for _, m := range measures {
		if m.worse(m.of(r), m.of(now)) || m.better(m.of(r), m.of(now)) {
			return true
		}
	}
	return false
}

// written returns the text of numbers.json, with one line for each program.
func written(all map[string]kept) string {
	var s strings.Builder
	s.WriteString("{\n")
	for i, platform := range slices.Sorted(maps.Keys(all)) {
		if i > 0 {
			s.WriteString(",\n")
		}
		fmt.Fprintf(&s, "\t%q: {\n\t\t\"clang\": %q,\n\t\t\"programs\": {", platform, all[platform].Clang)
		for j, name := range slices.Sorted(maps.Keys(all[platform].Programs)) {
			if j > 0 {
				s.WriteString(",")
			}
			r := all[platform].Programs[name]
			fmt.Fprintf(&s, "\n\t\t\t%q: {\"instructions\": %d, \"cycles\": %d, \"peak_kb\": %d, \"size\": %d}", name, r.Instructions, r.Cycles, r.Peak, r.Size)
		}
		s.WriteString("\n\t\t}\n\t}")
	}
	s.WriteString("\n}\n")
	return s.String()
}

// bench holds the settings of one run.
type bench struct {
	root   string // the folder of the repository
	out    string // where the programs are built
	cb     string
	clang  string
	launch string
	rounds int
}

func main() {
	cb := flag.String("cb", "_OUT/cb", "the compiler that builds the programs")
	rounds := flag.Int("rounds", 3, "how many times each program is run")
	update := flag.Bool("update", false, "write what was measured to bench/numbers.json")
	withGo := flag.Bool("go", false, "compare with the same programs in Go")
	flag.Parse()
	if err := run(*cb, *rounds, *update, *withGo, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "bench:", err)
		os.Exit(1)
	}
}

func run(cb string, rounds int, update bool, withGo bool, only []string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	b := bench{root: root, out: filepath.Join(root, "_OUT", "bench"), rounds: max(rounds, 1)}
	if b.cb, err = filepath.Abs(cb); err != nil {
		return err
	}
	if err := os.MkdirAll(b.out, 0o755); err != nil {
		return err
	}
	names, err := programs(filepath.Join(root, "bench"), only)
	if err != nil {
		return err
	}
	compiler := os.Getenv("CB_CLANG")
	if compiler == "" {
		compiler = "clang"
	}
	if b.clang, err = version(compiler); err != nil {
		return err
	}
	b.launch = filepath.Join(b.out, "launch")
	if _, err := command(root, compiler, "-O2", "-o", b.launch, "bench/launch.c"); err != nil {
		return err
	}
	if withGo {
		return b.besideGo(names)
	}

	now := map[string]result{}
	if err := b.each(names, func(name string) error {
		r, err := b.build(name)
		now[name] = r
		return err
	}); err != nil {
		return err
	}
	// One goroutine at a time, and no turns by the clock: the scheduler then does the same in each run.
	env := []string{"CB_PROCS=1", "CB_SLICE=0"}
	runs := map[string][]result{}
	for range b.rounds {
		if err := b.each(names, func(name string) error {
			r, err := b.once(name, filepath.Join(b.out, name), env)
			runs[name] = append(runs[name], r)
			return err
		}); err != nil {
			return err
		}
	}
	for _, name := range names {
		r := middle(runs[name])
		r.Size = now[name].Size
		now[name] = r
	}

	file := filepath.Join(root, "bench", "numbers.json")
	all := map[string]kept{}
	if text, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(text, &all); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	before := all[platform]
	if before.Clang != "" && before.Clang != b.clang {
		fmt.Printf("The numbers of %s were kept with clang %s, and this is clang %s: nothing is judged.\n\n", platform, before.Clang, b.clang)
	}
	worse, better := compare(os.Stdout, names, before.Programs, now, before.Clang == b.clang)
	if update {
		if before.Clang != b.clang || before.Programs == nil {
			before = kept{Clang: b.clang, Programs: map[string]result{}}
		}
		all[platform] = before
		for _, name := range names {
			// What is within its margin stays as it was: small steps in one direction then add up
			// until they are seen.
			if was, known := before.Programs[name]; !known || was.beyond(now[name]) {
				before.Programs[name] = now[name]
			}
		}
		return os.WriteFile(file, []byte(written(all)), 0o644)
	}
	if len(better) > 0 {
		fmt.Printf("\nbetter than what is kept, which `just bench-update` writes down: %s\n", strings.Join(better, ", "))
	}
	if len(worse) > 0 {
		return fmt.Errorf("worse than what is kept: %s", strings.Join(worse, ", "))
	}
	return nil
}

// programs returns the names of the programs, which are the folders with a main.cb.
func programs(dir string, only []string) ([]string, error) {
	found, err := filepath.Glob(filepath.Join(dir, "*", "main.cb"))
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, f := range found {
		names = append(names, filepath.Base(filepath.Dir(f)))
	}
	slices.Sort(names)
	for _, name := range only {
		if !slices.Contains(names, name) {
			return nil, fmt.Errorf("there is no program %q in %s", name, dir)
		}
	}
	if len(only) > 0 {
		return only, nil
	}
	return names, nil
}

// version returns the major version of a clang.
func version(compiler string) (string, error) {
	out, err := command(".", compiler, "--version")
	if err != nil {
		return "", err
	}
	m := regexp.MustCompile(`version (\d+)`).FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%s does not tell its version", compiler)
	}
	return m[1], nil
}

func command(dir string, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

// each calls f for every program and names the one that failed.
func (b bench) each(names []string, f func(name string) error) error {
	for _, name := range names {
		if err := f(name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func (b bench) build(name string) (result, error) {
	out := filepath.Join(b.out, name)
	if _, err := command(b.root, b.cb, "build", "-O", "-o", out, filepath.Join("bench", name, "main.cb")); err != nil {
		return result{}, err
	}
	info, err := os.Stat(out)
	if err != nil {
		return result{}, err
	}
	return result{Size: info.Size()}, nil
}

// once runs a program one time. What it prints stays beside it, in a file that ends in .out.
func (b bench) once(name string, program string, env []string) (result, error) {
	c := exec.Command(b.launch, program+".out", program)
	c.Env = append(os.Environ(), env...)
	out, err := c.Output()
	if err != nil {
		return result{}, err
	}
	r, status, cpu := result{}, 0, 0.0
	if _, err := fmt.Sscan(string(out), &status, &r.wall, &cpu, &r.Peak, &r.Instructions, &r.Cycles); err != nil {
		return result{}, fmt.Errorf("launch printed %q: %w", out, err)
	}
	if status != 0 {
		return result{}, fmt.Errorf("the program ended with %d, and printed what is in %s.out", status, program)
	}
	return r, nil
}

// middle returns the median of each number.
func middle(runs []result) result {
	pick := func(of func(r result) int64) int64 {
		all := []int64{}
		for _, r := range runs {
			all = append(all, of(r))
		}
		slices.Sort(all)
		return all[len(all)/2]
	}
	return result{
		Instructions: pick(func(r result) int64 { return r.Instructions }),
		Cycles:       pick(func(r result) int64 { return r.Cycles }),
		Peak:         pick(func(r result) int64 { return r.Peak }),
		wall:         float64(pick(func(r result) int64 { return int64(r.wall * 1e9) })) / 1e9,
	}
}
