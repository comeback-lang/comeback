package load

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

// TestTogether checks which files an open one stands for.
func TestTogether(t *testing.T) {
	const program, part = "package main\n\nfunc main() {}\n", "package main\n\nfunc twice(n int) int { return 2 * n }\n"
	dir := module(t, map[string]string{
		"one/main.cb":            program,
		"one/more.cb":            part,
		"one/more_test.cb":       part,
		"one/_kept.cb":           program,
		"one/notes.txt":          program,
		"several/a.cb":           program,
		"several/b.cb":           program,
		"several/c.cb":           part,
		"targets/main_linux.cb":  program,
		"targets/main_darwin.cb": program,
		"targets/more.cb":        part,
		"library/a.cb":           "package shapes\n",
	})
	linux := target.Target{System: "linux", Processor: "amd64"}
	for _, c := range []struct {
		path string
		want []string
	}{
		{"one/main.cb", []string{"one"}},
		{"one/more.cb", []string{"one"}},
		{"one/more_test.cb", []string{"one/main.cb", "one/more.cb", "one/more_test.cb"}},
		{"one/_kept.cb", []string{"one/_kept.cb"}},
		{"several/a.cb", []string{"several/a.cb"}},
		{"several/c.cb", []string{"several/c.cb"}},
		{"targets/main_linux.cb", []string{"targets"}},
		{"library/a.cb", []string{"library"}},
		{"nowhere/a.cb", []string{"nowhere/a.cb"}},
	} {
		got := []string{}
		for _, path := range Together(Texts{}, filepath.Join(dir, c.path), linux) {
			name, err := filepath.Rel(dir, path)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, filepath.ToSlash(name))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s stands for %v and not for %v", c.path, got, c.want)
		}
	}
	// A file that an editor has open and no disk has yet counts as well.
	texts := Texts{}.With(filepath.Join(dir, "one/new.cb"), program)
	if got := Together(texts, filepath.Join(dir, "one/main.cb"), linux); len(got) != 1 || got[0] != filepath.Join(dir, "one/main.cb") {
		t.Errorf("with two programs in one folder a file stands for %v", got)
	}
}
