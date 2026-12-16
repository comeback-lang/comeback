package emit_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
)

// TestEveryCallHasAPlace holds the debug information of every run program to what LLVM asks
// for, which drops all of it, without failing, when one call lacks a location: every
// function has a subprogram of its own, and every call of it a location in that subprogram.
// Without the debug information the module is the one that is written without it.
func TestEveryCallHasAPlace(t *testing.T) {
	define := regexp.MustCompile(`^define .* !dbg (![0-9]+) \{$`)
	place := regexp.MustCompile(`, !dbg (![0-9]+)$`)
	call := regexp.MustCompile(`^  (%[^ ]+ = )?(tail )?(call|invoke) `)
	location := regexp.MustCompile(`^(![0-9]+) = !DILocation\(line: [0-9]+, (?:column: [0-9]+, )?scope: (![0-9]+)\)$`)
	attached := regexp.MustCompile(`(?m),? !dbg ![0-9]+`)
	for path, text := range programs(t) {
		ir := emitText(t, path, text, emit.Options{Lines: true})
		scopes, subprograms := map[string]string{}, map[string]bool{}
		for _, line := range strings.Split(ir, "\n") {
			if m := location.FindStringSubmatch(line); m != nil {
				scopes[m[1]] = m[2]
			}
			if name, _, found := strings.Cut(line, " = distinct !DISubprogram("); found {
				subprograms[name] = true
			}
		}
		function, scope := "", ""
		for _, line := range strings.Split(ir, "\n") {
			if strings.HasPrefix(line, "define ") {
				m := define.FindStringSubmatch(line)
				if m == nil || !subprograms[m[1]] {
					t.Errorf("%s: a function without a subprogram of its own: %s", path, line)
					continue
				}
				function, scope = line, m[1]
				delete(subprograms, scope)
				continue
			}
			m := place.FindStringSubmatch(line)
			switch {
			case m != nil && scopes[m[1]] != scope:
				t.Errorf("%s: `%s` stands in another function than `%s`", path, strings.TrimSpace(line), function)
			case m == nil && call.MatchString(line):
				t.Errorf("%s: a call without a location in `%s`: %s", path, function, line)
			}
		}
		if len(subprograms) > 0 {
			t.Errorf("%s: %d subprograms are of no function", path, len(subprograms))
		}
		code, _, _ := strings.Cut(ir, "\n!llvm.dbg.cu")
		if plain := emitText(t, path, text, emit.Options{}); attached.ReplaceAllString(code, "") != plain {
			t.Errorf("%s: the debug information changes the module", path)
		}
	}
}
