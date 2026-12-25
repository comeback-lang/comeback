package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// sharedMethod lowers a method value that owns its receiver by being one more owner of a shared
// value (check.ValueShares): `cfg.Lookup`, or `cfg.table.Lookup`, where `cfg` is a `shared T`.
// The function is one the compiler writes. It takes the shared value, which is what the function
// value captured, and calls the method on the receiver where that is. behind is set where the
// receiver is a pointer to the shared value, as it may be in a function with type parameters.
func (l *lowerer) sharedMethod(node int32, behind bool) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	sel := l.selection(l.info.Sel[node])
	// The steps from the shared value to the receiver, the last one first.
	outward := [][]step{}
	by := l.strip(n.A)
	for !behind && !T.IsShared(l.typeOf(by)) {
		at := l.tree.Node(by)
		one := []step{{deref: true}}
		if at.Kind == syntax.NodeSelector {
			for _, field := range l.selection(l.info.Sel[by]).Path {
				one = append(one, step{field: int(field)})
			}
		}
		outward = append(outward, one)
		by = l.strip(at.A)
	}
	steps := []step{}
	for i := len(outward) - 1; i >= 0; i-- {
		steps = append(steps, outward[i]...)
	}
	steps = append(steps, step{deref: true})
	callee, method := check.Func{}, sel.Asked.Name
	if sel.Kind == types.MethodSel {
		for _, field := range sel.Path {
			steps = append(steps, step{field: int(field)})
		}
		steps = append(steps, step{deref: true})
		callee, method = l.info.Funcs[sel.Method.Func], l.prog.Funcs[l.funcAt[sel.Method.Func]].Name
	} else {
		callee = l.info.Funcs[sel.Asked.Func]
	}
	// One function for each type of a shared value, way to the receiver, and method.
	t := l.typeOf(by)
	if behind {
		t = T.Elem(T.Underlying(t))
	}
	key := "shared " + strconv.Itoa(int(t)) + "." + method
	for _, s := range steps {
		key += "," + strconv.Itoa(s.field)
	}
	name := l.valueName[key]
	if name == "" {
		name = l.prefix(l.f.Pkg) + "." + T.String(t) + "." + l.tree.Name(n.B) + ".value"
		first := name
		for k := 2; l.written(name); k++ {
			name = first + "$" + strconv.Itoa(k)
		}
		l.valueName[key] = name
	}
	fn, ok := l.thunks[name]
	if !ok {
		params := []mir.Local{paramFor("", t, mir.PassRef)}
		more, passes := l.paramsOf(callee)
		params = append(params, more...)
		fn = l.thunk(name, span, params, l.resultsOf(callee), 1, callee.Sig, func(ps []int32, rs []int32) {
			rest := func() []mir.Arg {
				out := []mir.Arg{}
				for i, pass := range passes {
					out = append(out, l.forwarded(ps, i+1, pass, span))
				}
				return out
			}
			dests := []mir.Place{}
			for _, r := range rs {
				dests = append(dests, mir.LocalPlace(r))
			}
			place, at := l.commit(path{root: mir.LocalPlace(ps[0]), typ: t, steps: steps})
			switch {
			case sel.Kind == types.MethodSel:
				args := []mir.Arg{{Value: mir.Copy(place, l.obj(callee.Recv).Type), Pass: l.passOf(callee.Recv)}}
				args = append(args, rest()...)
				l.handsOn(mir.Term{Kind: mir.TermCall, Func: l.funcAt[sel.Method.Func], Args: args, Dests: dests, Span: span})
			case T.IsUnion(at):
				// A temporary stands for the union: its tag is asked of a local.
				l.dispatch(l.stand(place, at, false, span), at, sel.Asked.Name, sel.Asked.Pkg, false, rest, dests, span)
			default:
				args := []mir.Arg{{Value: mir.Copy(place, at), Pass: mir.PassLend}}
				args = append(args, rest()...)
				l.handsOn(mir.Term{Kind: mir.TermCallMethod, Slot: sel.Index, Args: args, Dests: dests, Span: span})
			}
		})
		bound := l.prog.Funcs[fn]
		bound.Bound = true
		l.prog.Funcs[fn] = bound
		l.thunks[name] = fn
	}
	handle := mir.Operand{}
	if behind {
		place, _ := l.commit(l.base(by))
		handle = l.give(mir.Copy(place, t))
	} else {
		handle = l.give(l.value(by, t))
	}
	handle.Span = l.span(by)
	pass := mir.PassCopy
	if handle.Kind == mir.OperandMove {
		pass = mir.PassMove
	}
	return l.closure(l.typeOf(node), fn, []mir.Arg{{Value: handle, Pass: pass}}, true, span)
}
