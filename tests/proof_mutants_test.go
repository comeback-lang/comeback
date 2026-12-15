package tests

// The mutants of decision 12 of the plan of the proof: programs one change away from the
// run programs, given to cb and to the model as the programs of the corpus are.

import (
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// mutantBatch is how many mutants are given to the model at once. The JSON of a program
// takes about 65 KB, so a batch keeps what is on disk small however many mutants run.
const mutantBatch = 250

// mutable is a run program of one file, with its syntax tree, that mutants are made from.
type mutable struct {
	name    string // the name of the case, as run.clone.cb
	text    string
	file    source.File
	tree    syntax.Tree
	inScope map[string]bool // the functions the model judges, by their name in MIR
}

// mutationKind is the one change a mutant makes.
type mutationKind uint8

const (
	dropStatement   mutationKind = iota // a statement is left out
	swapStatements                      // two statements of one block change places
	borrowToMove                        // `&p` becomes `p`
	moveToUse                           // a name given as a value becomes `clone(name)`
	usePastAssign                       // a statement goes past an assignment to a name it uses, either way
	repeatStatement                     // a statement is written twice
	readAfter                           // `_ = x` follows a statement that names the local x
	writeAfter                          // `x = clone(x)` follows a statement that names the local x
	mutationKinds
)

// mutationNames name the kinds of change in the report.
var mutationNames = map[mutationKind]string{
	dropStatement: "a statement left out", swapStatements: "two statements swapped",
	borrowToMove: "a borrow made a move", moveToUse: "a move made a use",
	usePastAssign: "a statement put past an assignment", repeatStatement: "a statement repeated",
	readAfter: "a local read after a statement", writeAfter: "a local written after a statement",
}

// kindTally counts the mutants of one kind of change.
type kindTally struct{ judged, rejecting, refused int }

// mutation is one change to one program: its kind, the nodes it is made at, and the
// local it reads.
type mutation struct {
	program int
	kind    mutationKind
	a, b    int32
	name    string
}

// mutableRuns returns the programs of one file of the corpus, parsed, with the functions
// of each that the model judges rather than calling out of scope: the run programs, the
// programs of the MIR suite, and the must fail cases of the ownership checker, which sit
// closest to the rules. A program of several files or packages is left out, since a
// mutant is written as one file, and so is a must fail case the type checker rejects.
func mutableRuns(t *testing.T, model string) []mutable {
	t.Helper()
	dir := t.TempDir()
	programs := []mutable{}
	for _, c := range proofCorpus(t) {
		if len(c.targets) != 1 || !strings.HasSuffix(c.targets[0], ".cb") {
			continue
		}
		lowered, diags := build.Lowered(c.targets)
		if len(diags) > 0 {
			if c.expected == "" {
				t.Fatalf("%s does not lower", c.name)
			}
			continue
		}
		data, err := os.ReadFile(c.targets[0])
		if err != nil {
			t.Fatal(err)
		}
		file := source.New(c.targets[0], string(data))
		toks, diags := syntax.Lex(file)
		tree, parseDiags := syntax.Parse(file, toks)
		if len(diags)+len(parseDiags) > 0 {
			t.Fatalf("%s does not parse", c.name)
		}
		if err := os.WriteFile(filepath.Join(dir, c.name+".json"), []byte(mir.JSON(lowered)), 0o644); err != nil {
			t.Fatal(err)
		}
		programs = append(programs, mutable{name: c.name, text: string(data), file: file, tree: tree, inScope: map[string]bool{}})
	}
	if len(programs) == 0 {
		t.Fatal("the corpus gives the mutator no program")
	}
	verdicts := modelVerdicts(t, model, dir)
	for _, p := range programs {
		for _, v := range verdicts[p.name+".json"] {
			if v.kind != "outside" {
				p.inScope[v.name] = true
			}
		}
	}
	return programs
}

// mutations returns every change the mutator can make to one program, in the order of
// the text. It changes only the functions the model judges: a change elsewhere would
// meet a function the model calls out of scope, and compare nothing.
func (m mutable) mutations(program int) []mutation {
	out := []mutation{}
	decls := m.tree.Node(m.tree.Root).A
	for i := 0; i < m.tree.ListLen(decls); i++ {
		d := m.tree.ListAt(decls, i)
		fn := m.tree.Node(d)
		if fn.Kind != syntax.NodeFuncDecl || fn.C == 0 || !m.inScope[m.funcName(d)] {
			continue
		}
		out = m.walk(program, fn.C, m.declared(d, map[string]bool{}), out)
	}
	return out
}

// funcName returns the name MIR gives a function declaration: the package, the type of
// the receiver for a method, and the name, joined by dots.
func (m mutable) funcName(d int32) string {
	fn := m.tree.Node(d)
	name := m.tree.Name(fn.A)
	if fn.D != 0 {
		typ := m.tree.Node(fn.D).B
		for m.tree.Node(typ).Kind == syntax.NodePointerType || m.tree.Node(typ).Kind == syntax.NodeInstance {
			typ = m.tree.Node(typ).A
		}
		if m.tree.Node(typ).Kind != syntax.NodeIdent {
			return ""
		}
		name = m.tree.Name(typ) + "." + name
	}
	return m.tree.Name(m.tree.Package) + "." + name
}

// declared adds the locals a function declares to a set: its receiver and parameters,
// and every name that `:=`, `var` or a range loop declares in it.
func (m mutable) declared(n int32, into map[string]bool) map[string]bool {
	node := m.tree.Node(n)
	idents := func(list int32) {
		for i := 0; i < m.tree.ListLen(list); i++ {
			if x := m.tree.ListAt(list, i); m.tree.Node(x).Kind == syntax.NodeIdent && m.tree.Name(x) != "_" {
				into[m.tree.Name(x)] = true
			}
		}
	}
	switch {
	case node.Kind == syntax.NodeParam, node.Kind == syntax.NodeVarSpec:
		idents(node.A)
	case node.Kind == syntax.NodeAssign && node.Op == syntax.Define, node.Kind == syntax.NodeRange && node.Op == syntax.Define:
		idents(node.A)
	case node.Kind == syntax.NodeReceiver && node.A != 0:
		into[m.tree.Name(node.A)] = true
	}
	for _, c := range m.tree.Children(n) {
		m.declared(c, into)
	}
	return into
}

// walk adds the changes the mutator can make below a node of a function whose locals
// are given.
func (m mutable) walk(program int, n int32, locals map[string]bool, out []mutation) []mutation {
	value := func(x int32) {
		if m.tree.Node(x).Kind == syntax.NodeIdent && m.tree.Name(x) != "_" {
			out = append(out, mutation{program: program, kind: moveToUse, a: x})
		}
	}
	values := func(list int32) {
		for i := 0; i < m.tree.ListLen(list); i++ {
			value(m.tree.ListAt(list, i))
		}
	}
	node := m.tree.Node(n)
	switch node.Kind {
	case syntax.NodeBlock:
		out = m.statementMutations(program, node.A, locals, out)
	case syntax.NodeCase:
		out = m.statementMutations(program, node.B, locals, out)
	case syntax.NodeUnary:
		if node.Op == syntax.And {
			out = append(out, mutation{program: program, kind: borrowToMove, a: n})
		}
	case syntax.NodeCall, syntax.NodeAssign, syntax.NodeCompositeLit:
		values(node.B)
	case syntax.NodeReturn:
		values(node.A)
	case syntax.NodeKeyValue:
		value(node.B)
	}
	for _, c := range m.tree.Children(n) {
		out = m.walk(program, c, locals, out)
	}
	return out
}

// statementMutations adds the changes made to the statements of one list: each left
// out, written twice, swapped with one of the next two, put past an assignment to a name
// it uses, later or earlier in the list, and followed by a read and by a write of each
// local it names.
func (m mutable) statementMutations(program int, list int32, locals map[string]bool, out []mutation) []mutation {
	count := m.tree.ListLen(list)
	for i := 0; i < count; i++ {
		s := m.tree.ListAt(list, i)
		out = append(out, mutation{program: program, kind: dropStatement, a: s})
		out = append(out, mutation{program: program, kind: repeatStatement, a: s})
		for j := i + 1; j < count && j <= i+2; j++ {
			out = append(out, mutation{program: program, kind: swapStatements, a: s, b: m.tree.ListAt(list, j)})
		}
		used := m.names(s, map[string]bool{})
		for j := 0; j < count; j++ {
			other := m.tree.ListAt(list, j)
			if j == i {
				continue
			}
			for _, name := range m.assigned(other) {
				if used[name] {
					out = append(out, mutation{program: program, kind: usePastAssign, a: s, b: other})
					break
				}
			}
		}
		read := []string{}
		for name := range used {
			if locals[name] {
				read = append(read, name)
			}
		}
		sort.Strings(read)
		for _, name := range read {
			out = append(out, mutation{program: program, kind: readAfter, a: s, name: name})
			out = append(out, mutation{program: program, kind: writeAfter, a: s, name: name})
		}
	}
	return out
}

// names adds the identifiers under a node to a set.
func (m mutable) names(n int32, into map[string]bool) map[string]bool {
	if m.tree.Node(n).Kind == syntax.NodeIdent {
		into[m.tree.Name(n)] = true
	}
	for _, c := range m.tree.Children(n) {
		m.names(c, into)
	}
	return into
}

// assigned returns the locals a statement assigns to, in whole or in part, without
// declaring them: the left of `=`, of `+=` and the like, and of `++` and `--`.
func (m mutable) assigned(s int32) []string {
	n := m.tree.Node(s)
	lefts := []int32{}
	switch {
	case n.Kind == syntax.NodeAssign && n.Op != syntax.Define:
		for i := 0; i < m.tree.ListLen(n.A); i++ {
			lefts = append(lefts, m.tree.ListAt(n.A, i))
		}
	case n.Kind == syntax.NodeIncDec:
		lefts = append(lefts, n.A)
	}
	names := []string{}
	for _, l := range lefts {
		if root := m.root(l); root != 0 {
			names = append(names, m.tree.Name(root))
		}
	}
	return names
}

// root returns the identifier a place starts at, or 0 when it starts at none.
func (m mutable) root(n int32) int32 {
	for {
		node := m.tree.Node(n)
		switch node.Kind {
		case syntax.NodeIdent:
			return n
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeParen:
			n = node.A
		case syntax.NodeUnary:
			if node.Op != syntax.Mul {
				return 0
			}
			n = node.A
		default:
			return 0
		}
	}
}

// apply returns the text of the mutant, and what the mutation changes, for the report.
func (m mutable) apply(mu mutation) (string, string) {
	a := m.tree.Node(mu.a).Span
	at := func(span source.Span) string {
		line, _ := m.file.Position(span.Start)
		return "line " + strconv.Itoa(line) + " `" + shortText(m.text[span.Start:span.End]) + "`"
	}
	switch mu.kind {
	case dropStatement:
		return m.text[:a.Start] + m.text[a.End:], "leave out " + at(a)
	case swapStatements:
		b := m.tree.Node(mu.b).Span
		return m.text[:a.Start] + m.text[b.Start:b.End] + m.text[a.End:b.Start] + m.text[a.Start:a.End] + m.text[b.End:],
			"swap " + at(a) + " and " + at(b)
	case borrowToMove:
		return m.text[:a.Start] + m.text[a.Start+1:], "borrow to move at " + at(a)
	case moveToUse:
		return m.text[:a.Start] + "clone(" + m.text[a.Start:a.End] + ")" + m.text[a.End:], "move to use at " + at(a)
	case repeatStatement:
		return m.text[:a.End] + "\n" + m.text[a.Start:a.End] + m.text[a.End:], "repeat " + at(a)
	case readAfter:
		return m.text[:a.End] + "\n_ = " + mu.name + m.text[a.End:], "read `" + mu.name + "` after " + at(a)
	case writeAfter:
		return m.text[:a.End] + "\n" + mu.name + " = clone(" + mu.name + ")" + m.text[a.End:],
			"write `" + mu.name + "` after " + at(a)
	default:
		b := m.tree.Node(mu.b).Span
		if b.Start < a.Start {
			return m.text[:b.Start] + m.text[a.Start:a.End] + "\n" + m.text[b.Start:a.Start] + m.text[a.End:],
				"put " + at(a) + " before " + at(b)
		}
		return m.text[:a.Start] + m.text[a.End:b.End] + "\n" + m.text[a.Start:a.End] + m.text[b.End:],
			"put " + at(a) + " after " + at(b)
	}
}

// shortText returns the first line of a piece of source, cut to a length a report line
// can hold.
func shortText(text string) string {
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i] + " ..."
	}
	if len(text) > 60 {
		text = text[:57] + "..."
	}
	return text
}

// splitMix is a small generator of pseudo random numbers (SplitMix64): the same seed
// gives the same mutants on every machine and every version of Go.
type splitMix struct{ state uint64 }

func (r *splitMix) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// shuffle puts the mutations in an order given by the seed.
func shuffle(list []mutation, seed uint64) {
	r := splitMix{state: seed}
	for i := len(list) - 1; i > 0; i-- {
		j := int(r.next() % uint64(i+1))
		list[i], list[j] = list[j], list[i]
	}
}

// envCount returns the number an environment variable holds, or a default.
func envCount(t *testing.T, name string, def int) int {
	t.Helper()
	text := os.Getenv(name)
	if text == "" {
		return def
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		t.Fatalf("%s=%q is not a count", name, text)
	}
	return n
}

// lowerMutant lowers the program in path as cb build does. A panic of the compiler is a
// finding of its own, and fails the test with the mutant that caused it.
func lowerMutant(t *testing.T, path string, what string, text string) (program mir.Program, diags []diag.Diagnostic) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("cb panics on a mutant (%s): %v\n%s", what, r, text)
		}
	}()
	return build.Lowered([]string{path})
}

// mutant is a mutant that lowered, with what it changes.
type mutant struct {
	name    string // as run.clone.cb#17, the program and the number of the mutant
	kind    mutationKind
	what    string
	text    string
	program mir.Program
}

// TestProofMutants gives the model the mutants of decision 12 of the plan of the proof.
// Each mutant changes one thing in a run program of one file: it leaves out a statement,
// swaps two statements of a block, turns a borrow into a move (`&p` into `p`), turns a
// value given by name into a copy (`x` into `clone(x)`), or puts a statement after a later
// one that assigns a name it uses. A mutant that the passes before the ownership checker
// refuse is dropped; the others are judged by cb and by the model, function by function, as
// TestProofOracle judges the corpus, and a disagreement fails the test with the change
// that led to it.
//
// CB_PROOF_MUTANTS says how many mutants to judge (2000 unless set) and CB_PROOF_SEED the
// seed that picks them (1 unless set), so that a run can be repeated exactly.
func TestProofMutants(t *testing.T) {
	model := proofModel(t)
	want := envCount(t, "CB_PROOF_MUTANTS", 2000)
	seed := envCount(t, "CB_PROOF_SEED", 1)
	programs := mutableRuns(t, model)
	candidates := []mutation{}
	for i, p := range programs {
		candidates = append(candidates, p.mutations(i)...)
	}
	shuffle(candidates, uint64(seed))

	src := filepath.Join(t.TempDir(), "mutant.cb")
	dir := t.TempDir()
	seen := map[uint64]bool{}
	tally := newOracleTally()
	tried, refused, rejecting, rejectingInScope, judged := 0, 0, 0, 0, 0
	batch := []mutant{}
	failed := []mutant{}
	kinds := map[mutationKind]*kindTally{}
	for k := dropStatement; k < mutationKinds; k++ {
		kinds[k] = &kindTally{}
	}
	flush := func() {
		if len(batch) == 0 {
			return
		}
		verdicts := modelVerdicts(t, model, dir)
		for i, m := range batch {
			before := len(tally.disagreements)
			inScope, rejects := tally.judge(t, m.name+" ("+m.what+")", m.program, verdicts["m"+strconv.Itoa(i)+".json"])
			kinds[m.kind].judged++
			if rejects {
				kinds[m.kind].rejecting++
				rejecting++
				if inScope {
					rejectingInScope++
				}
			}
			if len(tally.disagreements) > before {
				failed = append(failed, m)
			}
			if err := os.Remove(filepath.Join(dir, "m"+strconv.Itoa(i)+".json")); err != nil {
				t.Fatal(err)
			}
		}
		judged += len(batch)
		batch = batch[:0]
	}
	for _, c := range candidates {
		if judged+len(batch) == want {
			break
		}
		p := programs[c.program]
		text, what := p.apply(c)
		h := fnv.New64a()
		h.Write([]byte(text))
		if seen[h.Sum64()] {
			continue
		}
		seen[h.Sum64()] = true
		tried++
		if err := os.WriteFile(src, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		lowered, diags := lowerMutant(t, src, p.name+": "+what, text)
		if len(diags) > 0 {
			kinds[c.kind].refused++
			refused++
			continue
		}
		name := p.name + "#" + strconv.Itoa(tried)
		path := filepath.Join(dir, "m"+strconv.Itoa(len(batch))+".json")
		if err := os.WriteFile(path, []byte(mir.JSON(lowered)), 0o644); err != nil {
			t.Fatal(err)
		}
		batch = append(batch, mutant{name: name, kind: c.kind, what: what, text: text, program: lowered})
		if len(batch) == mutantBatch {
			flush()
		}
	}
	flush()

	report := []string{
		fmt.Sprintf("seed %d: %d mutants judged; %d more were refused before the ownership checker, of %d changes the mutator can make",
			seed, judged, refused, len(candidates)),
		fmt.Sprintf("cb rejects a function in %d mutants, and in %d of them the model judges every function cb rejects", rejecting, rejectingInScope),
	}
	for k := dropStatement; k < mutationKinds; k++ {
		report = append(report, fmt.Sprintf("%s: %d judged, cb rejects a function in %d; %d refused before",
			mutationNames[k], kinds[k].judged, kinds[k].rejecting, kinds[k].refused))
	}
	report = append(report, tally.counts()...)
	report = append(report, tally.reasons()...)
	t.Log("the mutants:\n" + strings.Join(report, "\n"))
	if judged < want {
		t.Errorf("the mutator made %d mutants that lower, fewer than the %d asked for", judged, want)
	}
	if len(tally.disagreements) > 0 {
		shown := []string{}
		for i, m := range failed {
			if i == 3 {
				shown = append(shown, fmt.Sprintf("and %d more mutants", len(failed)-3))
				break
			}
			shown = append(shown, "mutant "+m.name+", "+m.what+":\n"+m.text)
		}
		t.Fatalf("cb and the model disagree on %d functions of mutants:\n%s\n\n%s",
			len(tally.disagreements), strings.Join(tally.disagreements, "\n"), strings.Join(shown, "\n\n"))
	}
}
