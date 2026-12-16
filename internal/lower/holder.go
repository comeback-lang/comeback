package lower

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/own"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// A named result whose type has no zero value may hold nothing when a panic passes the
// function, and a place that holds nothing is never lent. So a function literal that the
// function defers itself, and that names such a result, is not lent the result: it is
// handed a holder, an optional of the result's type.
//
// The holder is empty while the function runs. Where the function is left, right before
// its deferred calls run, the result moves into the holder if it holds a value, and where
// the function returns with its results it moves back after them. In the literal the name
// of the result stands for what the holder holds: an assignment fills the holder, and every
// other use first claims that it is full (PanicHeld). The ownership checker says which of
// those claims may not hold.
//
// A result that surely holds a value where the `defer` statement stands, and wherever the
// function is left after it, needs none of that, and is lent where it is, as any variable.

// pair is a result that a deferred literal names: the `defer` statement, the literal and
// the variable.
type pair struct {
	node int32
	lit  int32
	obj  int32
}

// handed finds the results of a function that its deferred literals are handed through
// holders, and says so in what those literals take. Whether a result surely holds a value
// is read from the function lowered without holders, which is then given up.
func (l *lowerer) handed(fi int32) {
	T := &l.info.Types
	cf := l.info.Funcs[fi]
	pairs := []pair{}
	for _, node := range cf.Defers {
		fn := l.strip(l.tree.Node(l.strip(l.tree.Node(node).A)).A)
		if l.tree.Node(fn).Kind != syntax.NodeFuncLit {
			continue
		}
		lit, ok := l.litAt[fn]
		if !ok {
			continue
		}
		for _, obj := range cf.Results {
			if o := l.info.Objects[obj]; o.Name == "" || o.Name == "_" || T.HasZero(o.Type) {
				continue
			}
			for _, c := range l.lits[lit] {
				if c.obj == obj {
					pairs = append(pairs, pair{node: node, lit: lit, obj: obj})
					break
				}
			}
		}
	}
	if len(pairs) == 0 {
		return
	}
	funcs := len(l.prog.Funcs)
	before := l.prog.Funcs[l.funcAt[fi]]
	thunks, names := map[string]int32{}, map[string]string{}
	for name, at := range l.thunks {
		thunks[name] = at
	}
	for key, name := range l.valueName {
		names[key] = name
	}
	l.function(fi)
	tried := l.prog
	tried.Types = l.info.Types
	kinds := []mir.HolderKind{}
	given := []int32{}
	for _, p := range pairs {
		there, always, returned := own.Holding(tried, l.f, l.holders[p.node], l.locals[p.obj])
		kind := mir.HolderOpen
		switch {
		case always:
			kind = mir.HolderFull
		case returned:
			kind = mir.HolderReturned
		}
		if !(there && always) && !holds(given, p.obj) {
			given = append(given, p.obj)
		}
		kinds = append(kinds, kind)
	}
	kept := []mir.Func{}
	for i := 0; i < funcs; i++ {
		kept = append(kept, l.prog.Funcs[i])
	}
	kept[l.funcAt[fi]] = before
	l.prog.Funcs, l.thunks, l.valueName = kept, thunks, names
	if len(given) == 0 {
		return
	}
	l.given[fi] = given
	for i, p := range pairs {
		if !holds(given, p.obj) {
			continue
		}
		caps := []capture{}
		for _, c := range l.lits[p.lit] {
			if c.obj != p.obj {
				caps = append(caps, c)
				continue
			}
			if holds(captives(caps), p.obj) {
				continue // another part of the same result
			}
			o := l.info.Objects[p.obj]
			caps = append(caps, capture{obj: p.obj, fields: []int32{}, typ: T.Optional(o.Type), name: o.Name, node: c.node, holder: kinds[i]})
		}
		l.lits[p.lit] = caps
		l.prog.Funcs[l.funcAt[p.lit]] = l.signature(l.prog.Funcs[l.funcAt[p.lit]].Name, l.info.Funcs[p.lit], caps)
	}
}

// captives returns the variables of a list of captures.
func captives(caps []capture) []int32 {
	out := []int32{}
	for _, c := range caps {
		out = append(out, c.obj)
	}
	return out
}

func holds(list []int32, x int32) bool {
	for _, y := range list {
		if x == y {
			return true
		}
	}
	return false
}

// empty makes the holders of the function, each of which starts empty.
func (l *lowerer) empty(fi int32) {
	for _, obj := range l.given[fi] {
		o := l.info.Objects[obj]
		t := l.info.Types.Optional(o.Type)
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Name: o.Name, Type: t, Holder: mir.HolderOpen, Span: l.span(o.Ident)})
		local := int32(len(l.f.Locals) - 1)
		l.held[obj] = local
		l.keep(local)
		l.use(mir.LocalPlace(local), mir.Zero(t), l.f.Span)
	}
}

// filled returns the statements that move the results into their holders where the function
// is left. maybe is set where a result may hold no value.
func (l *lowerer) filled(maybe bool, span source.Span) []mir.Stmt {
	out := []mir.Stmt{}
	for _, obj := range l.given[l.fn] {
		result := mir.Move(l.variable(obj), l.info.Objects[obj].Type)
		out = append(out, mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: mir.LocalPlace(l.held[obj]), Alt: mir.AltPresent, Args: []mir.Operand{result}, Flag: maybe, Span: span})
	}
	return out
}

// back moves what the holders hold into the results, where the function returns them.
func (l *lowerer) back(span source.Span) {
	for _, obj := range l.given[l.fn] {
		holder, t := l.held[obj], l.info.Objects[obj].Type
		l.check(mir.PanicHeld, mir.Copy(mir.LocalPlace(holder), l.f.Locals[holder].Type), mir.Operand{}, span)
		l.use(l.variable(obj), mir.Copy(mir.Payload(holder, mir.AltPresent), t), span)
	}
}

// opened returns the path of a result that the literal is handed through a holder: what
// the holder holds, which has to be there.
func (l *lowerer) opened(c capture, param int32, at source.Span) path {
	l.check(mir.PanicHeld, mir.Copy(mir.LocalPlace(param), c.typ), mir.Operand{}, at)
	return path{root: mir.Payload(param, mir.AltPresent), typ: l.info.Objects[c.obj].Type, steps: []step{}}
}

// whole returns the holder that stands for a path, when that is the whole of a result
// which the literal is handed through one.
func (l *lowerer) whole(p path) (int32, bool) {
	if p.cap == 0 || len(p.steps) > 0 {
		return 0, false
	}
	for i, c := range l.caps {
		if c.obj == p.cap && c.holder != mir.NotHolder {
			return l.f.Params[i], true
		}
	}
	return 0, false
}
