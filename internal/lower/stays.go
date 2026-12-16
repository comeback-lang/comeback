package lower

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// A named result that is returned in its own position, as `return r` does, stays where it
// is: nothing is moved, and a deferred function literal that uses it finds it there. The
// values that follow it in the statement are computed after it, so in `return r, f(x)` it
// stays only where the call cannot change it. What has a borrow of `r` at that point is for
// the ownership checker to say, and it reads MIR. So the function is lowered with `r` in its
// place, the checker is asked, and where something can change `r` the function is lowered
// once more, with `r` moved out before the other values are computed.

// An ask is a result whose place is left to the ownership checker: value i of the `return`
// statement node. from is where the value was read, and to is where the values that follow
// it are computed.
type ask struct {
	node   int32
	i      int
	result int32
	from   own.Point
	to     own.Point
	stays  bool
}

// function lowers the body of one function of the program.
func (l *lowerer) function(fi int32) {
	l.unsure, l.answers = []ask{}, []ask{}
	before := l.mark(fi)
	l.body(fi)
	if len(l.unsure) == 0 {
		return
	}
	tried := l.prog
	tried.Types = l.info.Types
	waits := []own.Wait{}
	for _, a := range l.unsure {
		waits = append(waits, own.Wait{Result: a.result, From: a.from, To: a.to})
	}
	unchanged := own.Unchanged(tried, l.f, waits)
	answers := []ask{}
	moves := false
	for i, a := range l.unsure {
		a.stays = unchanged[i]
		moves = moves || !a.stays
		answers = append(answers, a)
	}
	if !moves {
		return
	}
	l.undo(fi, before)
	l.answers = answers
	l.body(fi)
}

// here returns the point that the next statement is added at.
func (l *lowerer) here() own.Point {
	return own.Point{Block: l.cur, Stmt: int32(len(l.f.Blocks[l.cur].Stmts))}
}

// computed notes that the values of a `return` statement are all computed here.
func (l *lowerer) computed(node int32) {
	for i := range l.unsure {
		if l.unsure[i].node == node {
			l.unsure[i].to = l.here()
		}
	}
}

// A mark is what lowering a function adds to, as it was before.
type mark struct {
	funcs  int
	f      mir.Func
	thunks map[string]int32
	names  map[string]string
}

// mark returns what there is before a function is lowered, for undo.
func (l *lowerer) mark(fi int32) mark {
	m := mark{funcs: len(l.prog.Funcs), f: l.prog.Funcs[l.funcAt[fi]], thunks: map[string]int32{}, names: map[string]string{}}
	for name, at := range l.thunks {
		m.thunks[name] = at
	}
	for key, name := range l.valueName {
		m.names[key] = name
	}
	return m
}

// undo gives up what lowering a function has added since a mark.
func (l *lowerer) undo(fi int32, m mark) {
	kept := []mir.Func{}
	for i := 0; i < m.funcs; i++ {
		kept = append(kept, l.prog.Funcs[i])
	}
	kept[l.funcAt[fi]] = m.f
	l.prog.Funcs, l.thunks, l.valueName = kept, m.thunks, m.names
}

// stays reports whether value i of a `return` statement is the result in the local result,
// by its name, so that returning it leaves it where it is. list has the values. A value of a
// copy type is copied as any other. A value before it may name the result where it only reads
// from it, which a value of a copy type does.
func (l *lowerer) stays(node int32, list int32, i int, result int32) bool {
	at := l.strip(l.tree.ListAt(list, i))
	if l.tree.Node(at).Kind != syntax.NodeIdent || l.info.Types.IsCopy(l.f.Locals[result].Type) {
		return false
	}
	obj := l.info.Ref[at]
	if local, known := l.locals[obj]; !known || local != result {
		return false
	}
	results := l.info.Funcs[l.fn].Results
	uses := func(j int) bool {
		return l.names(l.tree.ListAt(list, j), obj) && !l.info.Types.IsCopy(l.info.Objects[results[j]].Type)
	}
	for j := 0; j < i; j++ {
		if uses(j) {
			return false
		}
	}
	sure := true
	for j := i + 1; j < l.tree.ListLen(list); j++ {
		sure = sure && !l.changes(l.tree.ListAt(list, j)) && !uses(j)
	}
	if sure {
		return true
	}
	for _, a := range l.answers {
		if a.node == node && a.i == i {
			return a.stays
		}
	}
	l.unsure = append(l.unsure, ask{node: node, i: i, result: result, from: l.here(), to: l.here()})
	return true
}
