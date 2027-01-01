package emit_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// everyCallHasAPlace holds the debug information of a run program to what LLVM asks for,
// which drops all of it, without failing, when one call lacks a location: every
// function has a subprogram of its own, and every call of it a location in that subprogram.
// A function that only calls one of C has neither.
// Without the debug information the module is the one that is written without it.
func everyCallHasAPlace(t *testing.T, p made) int {
	define := regexp.MustCompile(`^define .* !dbg (![0-9]+) \{$`)
	place := regexp.MustCompile(`, !dbg (![0-9]+)$`)
	call := regexp.MustCompile(`^  (%[^ ]+ = )?(tail )?(call|invoke) `)
	location := regexp.MustCompile(`^(![0-9]+) = !DILocation\(line: [0-9]+, (?:column: [0-9]+, )?scope: (![0-9]+)\)$`)
	block := regexp.MustCompile(`^(![0-9]+) = distinct !DILexicalBlock\(scope: (![0-9]+), `)
	declared := regexp.MustCompile(`^  #dbg_declare\(ptr %[^ ]+, ![0-9]+, !DIExpression\((?:DW_OP_deref)?\), (![0-9]+)\)$`)
	attached := regexp.MustCompile(`(?m),? !dbg ![0-9]+|^  #dbg_declare\(.*\n`)
	ir := p.placed
	scopes, around, subprograms := map[string]string{}, map[string]string{}, map[string]bool{}
	for _, line := range strings.Split(ir, "\n") {
		if m := block.FindStringSubmatch(line); m != nil {
			around[m[1]] = m[2]
		}
		if m := location.FindStringSubmatch(line); m != nil {
			scopes[m[1]] = m[2]
		}
		if name, _, found := strings.Cut(line, " = distinct !DISubprogram("); found {
			subprograms[name] = true
		}
	}
	// within returns the subprogram that a location stands in, through the blocks around it.
	within := func(at string) string {
		scope := scopes[at]
		for around[scope] != "" {
			scope = around[scope]
		}
		return scope
	}
	function, scope := "", ""
	for _, line := range strings.Split(ir, "\n") {
		if strings.HasPrefix(line, "define ") {
			m := define.FindStringSubmatch(line)
			if function, scope = line, ""; strings.Contains(line, " alwaysinline") {
				continue // what it does is put into each place that calls it, and has the location of that call
			}
			if m == nil || !subprograms[m[1]] {
				t.Errorf("%s: a function without a subprogram of its own: %s", p.path, line)
				continue
			}
			scope = m[1]
			delete(subprograms, scope)
			continue
		}
		m := place.FindStringSubmatch(line)
		if strings.HasPrefix(line, "  #dbg_") {
			if m = declared.FindStringSubmatch(line); m == nil {
				t.Errorf("%s: a variable is declared in another form: %s", p.path, line)
				continue
			}
		}
		if strings.HasPrefix(line, "@") {
			continue // a package variable
		}
		switch {
		case m != nil && within(m[1]) != scope:
			t.Errorf("%s: `%s` stands in another function than `%s`", p.path, strings.TrimSpace(line), function)
		case m == nil && scope != "" && call.MatchString(line):
			t.Errorf("%s: a call without a location in `%s`: %s", p.path, function, line)
		}
	}
	if len(subprograms) > 0 {
		t.Errorf("%s: %d subprograms are of no function", p.path, len(subprograms))
	}
	// The one node of a module without debug information says how often a branch is taken. It has
	// another number beside that information, and stands behind it.
	code, _, _ := strings.Cut(ir, "\n!llvm.dbg.cu")
	weights, node := regexp.MustCompile(`, !prof ![0-9]+`), regexp.MustCompile(`(?m)^!0 = !\{!"branch_weights", .*\n`)
	if used := strings.Contains(p.plain, " !prof !0"); used != node.MatchString(p.plain) {
		t.Errorf("%s: a branch has weights: %v, and the module defines them: %v", p.path, used, !used)
	}
	if weights.ReplaceAllString(attached.ReplaceAllString(code, ""), "") != node.ReplaceAllString(weights.ReplaceAllString(p.plain, ""), "") {
		t.Errorf("%s: the debug information changes the module", p.path)
	}
	return 1
}

// callsStandWhereTheirRecordsSay: a call that a panic may leave has a record, which is
// what the trace of a panic names for its frame, and a location, which is what a debugger
// names for it. In a run program of one file the two name the same line. A record
// that a trace does not show names no line, and is left out.
func callsStandWhereTheirRecordsSay(t *testing.T, p made) int {
	checked := 0
	invoke := regexp.MustCompile(`^  (?:%[^ ]+ = )?invoke .* unwind label %([^ ,]+), !dbg (![0-9]+)$`)
	pad := regexp.MustCompile(`landingpad \{ ptr, i32 \} cleanup catch ptr (@cb\.at\.[0-9]+)`)
	record := regexp.MustCompile(`^(@cb\.at\.[0-9]+) = internal constant \{ i32, i32, i32, i32, i32 \} \{ .*, i32 ([0-9]+), i32 [0-9]+, i32 ([0-9]+) \}$`)
	location := regexp.MustCompile(`^(![0-9]+) = !DILocation\(line: ([0-9]+), `)
	const hidden = 1
	ir := p.placed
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
					t.Errorf("%s: a call whose pad has no record: %s", p.path, strings.TrimSpace(m[0]))
					continue
				}
				want, shown := named[at]
				if !shown {
					continue
				}
				checked++
				if got := placed[m[2]]; got != want {
					t.Errorf("%s: the record of a call names line %s, and the call stands at line %s: %s", p.path, want, got, strings.TrimSpace(m[0]))
				}
			}
		default:
			if m := invoke.FindStringSubmatch(line); m != nil {
				calls = append(calls, m)
			} else if strings.Contains(line, " invoke ") && !strings.Contains(line, " constant ") {
				t.Errorf("%s: a call that this test cannot read: %s", p.path, strings.TrimSpace(line))
			}
		}
	}
	return checked
}
