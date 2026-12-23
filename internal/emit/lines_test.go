package emit_test

import (
	"regexp"
	"strconv"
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

// TestCallsStandWhereTheirRecordsSay: a call that a panic may leave has a record, which is
// what the trace of a panic names for its frame, and a location, which is what a debugger
// names for it. In every run program of one file the two name the same line. A record
// that a trace does not show names no line, and is left out.
func TestCallsStandWhereTheirRecordsSay(t *testing.T) {
	invoke := regexp.MustCompile(`^  (?:%[^ ]+ = )?invoke .* unwind label %([^ ,]+), !dbg (![0-9]+)$`)
	pad := regexp.MustCompile(`landingpad \{ ptr, i32 \} cleanup catch ptr (@cb\.at\.[0-9]+)`)
	record := regexp.MustCompile(`^(@cb\.at\.[0-9]+) = internal constant \{ i32, i32, i32, i32, i32 \} \{ .*, i32 ([0-9]+), i32 [0-9]+, i32 ([0-9]+) \}$`)
	location := regexp.MustCompile(`^(![0-9]+) = !DILocation\(line: ([0-9]+), `)
	const hidden = 1
	checked := 0
	for path, text := range programs(t) {
		ir := emitText(t, path, text, emit.Options{Lines: true})
		lines := strings.Split(ir, "\n")
		named, placed := map[string]string{}, map[string]string{}
		for _, line := range lines {
			if m := record.FindStringSubmatch(line); m != nil {
				if marks, _ := strconv.Atoi(m[3]); marks&hidden == 0 {
					named[m[1]] = m[2]
				}
			}
			if m := location.FindStringSubmatch(line); m != nil {
				placed[m[1]] = m[2]
			}
		}
		// The record of each pad of a function, by the label of the pad, and its calls.
		records, calls := map[string]string{}, [][]string{}
		for i, line := range lines {
			switch {
			case strings.HasPrefix(line, "define "):
				records, calls = map[string]string{}, nil
			case strings.HasSuffix(line, ":") && i+1 < len(lines):
				if m := pad.FindStringSubmatch(lines[i+1]); m != nil {
					records[strings.TrimSuffix(line, ":")] = m[1]
				}
			case line == "}":
				for _, m := range calls {
					at, found := records[m[1]]
					if !found {
						t.Errorf("%s: a call whose pad has no record: %s", path, strings.TrimSpace(m[0]))
						continue
					}
					want, shown := named[at]
					if !shown {
						continue
					}
					checked++
					if got := placed[m[2]]; got != want {
						t.Errorf("%s: the record of a call names line %s, and the call stands at line %s: %s", path, want, got, strings.TrimSpace(m[0]))
					}
				}
			default:
				if m := invoke.FindStringSubmatch(line); m != nil {
					calls = append(calls, m)
				} else if strings.Contains(line, " invoke ") && !strings.Contains(line, " constant ") {
					t.Errorf("%s: a call that this test cannot read: %s", path, strings.TrimSpace(line))
				}
			}
		}
	}
	if checked == 0 {
		t.Error("no call with a record was found")
	}
}
