package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
)

// compare writes the table of a run, and returns the names of the programs that are worse than what
// was kept, and of those that are better, each with the measures. A program without numbers from
// before is shown alone.
func compare(w io.Writer, names []string, before map[string]result, now map[string]result, judged bool) (worse []string, better []string) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(t, "program\tinstructions\t\tcycles\t\tpeak memory\t\tsize\t\twall\t")
	for _, name := range names {
		r := now[name]
		was, known := before[name]
		fmt.Fprintf(t, "%s\t", name)
		up, down := []string{}, []string{}
		for _, m := range measures {
			fmt.Fprintf(t, "%s\t%s\t", count(m, m.of(r)), change(m.of(was), m.of(r), known))
			if known && judged && m.worse(m.of(was), m.of(r)) {
				up = append(up, m.name)
			}
			if known && judged && m.better(m.of(was), m.of(r)) {
				down = append(down, m.name)
			}
		}
		fmt.Fprintf(t, "%.0f ms\t\n", r.wall*1000)
		if len(up) > 0 {
			worse = append(worse, name+" ("+strings.Join(up, ", ")+")")
		}
		if len(down) > 0 {
			better = append(better, name+" ("+strings.Join(down, ", ")+")")
		}
	}
	t.Flush()
	return worse, better
}

// count writes a number as it is read: millions for what the processor counted, and KB for sizes.
func count(m measure, n int64) string {
	switch {
	case n < 0:
		return "-"
	case m.name == "peak memory":
		return fmt.Sprintf("%d KB", n)
	case m.name == "size":
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f M", float64(n)/1e6)
}

// change writes how far a number is from what it was, or nothing where it is the same.
func change(before int64, now int64, known bool) string {
	if !known || before <= 0 || now < 0 {
		return ""
	}
	by := (float64(now)/float64(before) - 1) * 100
	if by > -0.05 && by < 0.05 {
		return "="
	}
	return fmt.Sprintf("%+.1f%%", by)
}

// besideGo builds and runs each program in both languages, one after the other in each round, so that a
// change in the speed of the machine meets both.
func (b bench) besideGo(names []string) error {
	ours, theirs := map[string][]result{}, map[string][]result{}
	if err := b.each(names, func(name string) error {
		if _, err := b.build(name); err != nil {
			return err
		}
		_, err := command(filepath.Join(b.root, "bench"), "go", "build", "-o", filepath.Join(b.out, name+".go"), "./"+name)
		return err
	}); err != nil {
		return err
	}
	for range b.rounds {
		if err := b.each(names, func(name string) error {
			mine, err := b.once(name, filepath.Join(b.out, name), nil)
			if err != nil {
				return err
			}
			other, err := b.once(name, filepath.Join(b.out, name+".go"), nil)
			if err != nil {
				return fmt.Errorf("in Go: %w", err)
			}
			ours[name], theirs[name] = append(ours[name], mine), append(theirs[name], other)
			return b.same(name)
		}); err != nil {
			return err
		}
	}
	t := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(t, "program\twall\tGo\t\tcycles\tGo\t\tpeak memory\tGo\t\t")
	for _, name := range names {
		a, g := middle(ours[name]), middle(theirs[name])
		fmt.Fprintf(t, "%s\t%.0f ms\t%.0f ms\t%.2f\t", name, a.wall*1000, g.wall*1000, a.wall/g.wall)
		for _, m := range measures[1:3] {
			x, y := m.of(a), m.of(g)
			relation := ""
			if x >= 0 && y > 0 {
				relation = fmt.Sprintf("%.2f", float64(x)/float64(y))
			}
			fmt.Fprintf(t, "%s\t%s\t%s\t", count(m, x), count(m, y), relation)
		}
		fmt.Fprintln(t)
	}
	return t.Flush()
}

// same reports a program that does not print the same in both languages.
func (b bench) same(name string) error {
	mine, err := os.ReadFile(filepath.Join(b.out, name+".out"))
	if err != nil {
		return err
	}
	other, err := os.ReadFile(filepath.Join(b.out, name+".go.out"))
	if err != nil {
		return err
	}
	if string(mine) != string(other) {
		return fmt.Errorf("the two programs do not print the same: see %s.out and %s.go.out in %s", name, name, b.out)
	}
	return nil
}
