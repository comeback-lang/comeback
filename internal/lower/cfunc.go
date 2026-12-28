package lower

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// callPointer lowers a call through a `c.Func`. The address is computed before the arguments, as
// everything that is called is, and handed with them to a function that makes the call: one for
// each signature, which holds that call and nothing else, as a function declared with `extern` does.
func (l *lowerer) callPointer(node int32) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	callee := l.info.Funcs[l.callOf(node).Func]
	if fn := l.strip(n.A); !T.IsCopy(l.typeOf(fn)) {
		return l.callOwned(node, fn, callee)
	}
	at := l.value(n.A, types.Invalid)
	if l.rest(n.B) {
		at = l.fix(at, span)
	}
	// A type declared over a `c.Func` is called as that is.
	code := T.Underlying(at.Type)
	at.Type = code
	fn := l.throughPointer(code, callee, span)
	list := []pending{{value: at, pass: mir.PassCopy, typ: code, span: l.span(n.A)}}
	for _, p := range l.arguments(node, callee) {
		list = append(list, p)
	}
	return l.yielding(node, callee, list, false, func(args []mir.Arg, dests []mir.Place) mir.Term {
		return mir.Term{Kind: mir.TermCall, Func: fn, Args: args, Dests: dests, Span: span}
	}, span)
}

// callOwned lowers a call through a `c.Func` of a type with a cleanup method. The value stays where it is
// until the call is over, as a function value does, so that a call that is deferred is not made
// through one whose cleanup method ran.
func (l *lowerer) callOwned(node int32, fn int32, callee check.Func) []mir.Operand {
	span := l.tree.Node(node).Span
	code := l.info.Types.Underlying(l.typeOf(fn))
	through := l.throughPointer(code, callee, span)
	at, rest := mir.Place{}, []pending{}
	if l.placeUnder(fn) || l.staysUnder(fn) {
		from := l.pathFor(fn, false)
		rest = l.arguments(node, callee)
		at, _ = l.commit(from)
	} else {
		at = l.hold(l.fix(l.value(fn, types.Invalid), span), span)
		rest = l.arguments(node, callee)
	}
	return l.yielding(node, callee, rest, false, func(args []mir.Arg, dests []mir.Place) mir.Term {
		all := []mir.Arg{{Value: mir.Copy(at, code), Pass: mir.PassCopy}}
		if l.deferring == node {
			// The deferred call is lent the value, and reads the address when it runs.
			all[0] = mir.Arg{Value: mir.Copy(at, l.typeOf(fn)), Pass: mir.PassLend}
			all[0].Value.Span = l.span(fn)
		}
		all = append(all, args...)
		return mir.Term{Kind: mir.TermCall, Func: through, Args: all, Dests: dests, Span: span}
	}, span)
}

// throughPointer returns the function that calls what a `c.Func` of a type points at, and writes it
// where the program has none for that type yet. callee is what the call was checked against: it has a parameter
// for each argument that goes behind the `...` of the function.
func (l *lowerer) throughPointer(code types.Type, callee check.Func, span source.Span) int32 {
	T := &l.info.Types
	sig := T.CSignature(code)
	passed, behind := []types.Type{}, ""
	for i, p := range callee.Params {
		t := l.obj(p).Type
		passed = append(passed, t)
		if callee.Dots > 0 && i >= int(callee.Dots)-1 {
			behind += " " + strconv.Itoa(int(t))
		}
	}
	key := strconv.Itoa(int(code)) + behind
	if at, ok := l.pointed[key]; ok {
		return at
	}
	// Two types may be written alike: a type that is declared in two functions, say.
	first := T.String(code)
	if behind != "" {
		first += l.behindDots(passed, callee.Dots)
	}
	name := first
	for n := 2; l.pointedAs[name]; n++ {
		name = first + "$" + strconv.Itoa(n)
	}
	l.pointedAs[name] = true
	f := mir.Func{Made: true, Pkg: l.f.Pkg, File: l.f.File, Name: name, Span: span, Params: []int32{0}, Results: []int32{}, Blocks: []mir.Block{}, From: []types.Source{}, UnsafeBlocks: []source.Span{}, Extern: mir.ThroughPointer}
	f.Locals = []mir.Local{{Kind: mir.LocalParam, Type: code, Span: span}}
	if callee.Dots > 0 {
		f.Dots = callee.Dots + 1 // behind the address
	}
	for _, t := range passed {
		f.Params = append(f.Params, int32(len(f.Locals)))
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalParam, Type: t, Span: span})
	}
	dest := int32(len(f.Locals))
	if list := T.Results(sig); T.Count(list) == 1 {
		f.Results = append(f.Results, dest)
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalResult, Type: T.At(list, 0), Span: span})
	} else {
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalTemp, Type: types.Int, Span: span})
	}
	f.Blocks = []mir.Block{{
		Stmts: []mir.Stmt{{Kind: mir.StmtAssign, Rv: mir.RvExtern, Dest: mir.LocalPlace(dest), Args: []mir.Operand{}, Span: span}},
		Term:  mir.Term{Kind: mir.TermReturn, Span: span},
	}}
	at := int32(len(l.prog.Funcs))
	l.prog.Funcs = append(l.prog.Funcs, f)
	l.pointed[key] = at
	return at
}

// behindDots names a function that was made for a call with arguments behind the `...` of a function of C by the
// types of those: `printf` with ` ... c.int, c.double`.
func (l *lowerer) behindDots(passed []types.Type, dots int32) string {
	said := []string{}
	for _, t := range passed[dots-1:] {
		said = append(said, l.info.Types.String(t))
	}
	return " ... " + strings.Join(said, ", ")
}
