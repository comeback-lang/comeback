package own

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// This file warns of a function that calls itself on every way through it: a recursion that nothing
// ends. Without `-O` the program uses its stack up and stops with a report. With `-O` such calls can
// become a loop, which runs for ever and says nothing, and so cb tells of them when it compiles the
// program.
//
// Nothing is said where there is a way on which the function comes to its end, or to a stop, before it
// calls itself: one that returns or panics, one that stays in a loop, or one that calls a function which
// never returns. Whether a program ever goes that way is not looked at. A recursion through a second
// function is not followed either.

// Declared is where the declaration of a function has its name, and whether it is that of a method.
type Declared struct {
	Name   source.Span
	Method bool
}

// Endless returns a warning for each function of a program that calls itself on every way through it, in
// the order of the source. decls has the declarations of the program by where they begin, and ends says
// which functions of C never return.
func Endless(p mir.Program, decls map[int]Declared, ends []bool) []diag.Diagnostic {
	e := endless{p: p, ends: ends, asked: make([]bool, len(p.Funcs)), never: make([]bool, len(p.Funcs))}
	found := []diag.Diagnostic{}
	for i, f := range p.Funcs {
		// One that stops a panic returns from there, whatever its own ways are.
		if f.Made || f.Extern != "" || f.Stops || f.Pkg < 0 || p.Packages[f.Pkg].Held {
			continue
		}
		decl, is := decls[f.Span.Start]
		if !is {
			continue
		}
		if calls := e.always(int32(i)); len(calls) > 0 {
			found = append(found, e.warning(decl, calls))
		}
	}
	diag.Sort(found)
	return found
}

// endless is what is known while the functions are looked at: whether one was asked if it ever returns,
// and whether it never does.
type endless struct {
	p     mir.Program
	ends  []bool
	asked []bool
	never []bool
}

// always returns the calls of itself that a function comes to first, where there is one on every way
// through it, and nothing where there is not.
func (e *endless) always(at int32) []source.Span {
	f := e.p.Funcs[at]
	calls, some := e.deferred(f, at), false
	for i, b := range f.Blocks {
		if calls[i].End == 0 && b.Term.Kind == mir.TermCall && b.Term.Func == at {
			calls[i] = b.Term.Span
		}
		some = some || calls[i].End > 0
	}
	if !some {
		return []source.Span{}
	}
	reached := make([]bool, len(f.Blocks))
	work, first := []int32{0}, []source.Span{}
	reached[0] = true
	for next := 0; next < len(work); next++ {
		if at := calls[work[next]]; at.End > 0 {
			known := false
			for _, other := range first {
				known = known || other == at
			}
			if !known {
				first = append(first, at)
			}
			continue
		}
		for _, to := range e.next(f.Blocks[work[next]].Term) {
			if !reached[to] {
				reached[to] = true
				work = append(work, to)
			}
		}
	}
	// A way that never comes to such a call ends where it is, or goes round for ever.
	leads := make([]bool, len(f.Blocks))
	for again := true; again; {
		again = false
		for next := len(work) - 1; next >= 0; next-- {
			i := work[next]
			if leads[i] {
				continue
			}
			leads[i] = calls[i].End > 0 || f.Blocks[i].Term.Kind == mir.TermUnreachable
			if !leads[i] {
				for _, to := range e.next(f.Blocks[i].Term) {
					leads[i] = leads[i] || leads[to]
				}
			}
			again = again || leads[i]
		}
	}
	for _, i := range work {
		if !leads[i] {
			return []source.Span{}
		}
	}
	return first
}

// deferred returns, for each block of a function that runs the deferred calls, or that ends in a panic, which runs them
// too, the `defer` statement of a call of the function itself, where every way to the block comes by one. The call is
// made there: a function that ends the program first never makes it. A way on which the function calls itself before
// that goes no further.
func (e *endless) deferred(f mir.Func, at int32) []source.Span {
	calls := make([]source.Span, len(f.Blocks))
	defers, first := make([]bool, len(f.Blocks)), source.Span{}
	for i, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && e.hands(s.Func, at) {
				defers[i] = true
				if first.End == 0 || s.Span.Start < first.Start {
					first = s.Span
				}
			}
		}
	}
	if first.End == 0 {
		return calls
	}
	without := make([]bool, len(f.Blocks)) // reached without such a statement
	work := []int32{0}
	without[0] = true
	for next := 0; next < len(work); next++ {
		t := f.Blocks[work[next]].Term
		if defers[work[next]] || t.Kind == mir.TermCall && t.Func == at {
			continue
		}
		for _, to := range e.next(t) {
			if !without[to] {
				without[to] = true
				work = append(work, to)
			}
		}
	}
	for i, b := range f.Blocks {
		if !defers[i] && without[i] {
			continue
		}
		if b.Term.Kind == mir.TermPanic {
			calls[i] = first
		}
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
				calls[i] = first
			}
		}
	}
	return calls
}

// hands reports whether the function behind a `defer` statement calls another one, which the statement
// then names.
func (e *endless) hands(behind int32, to int32) bool {
	if behind < 0 || !e.p.Funcs[behind].Made {
		return false
	}
	for _, b := range e.p.Funcs[behind].Blocks {
		if b.Term.Kind == mir.TermCall && b.Term.Func == to {
			return true
		}
	}
	return false
}

// next returns the blocks that a block goes on at, and none behind a call that never comes back.
func (e *endless) next(t mir.Term) []int32 {
	if t.Kind == mir.TermCall && e.neverReturns(t.Func) {
		return []int32{}
	}
	return mir.Successors(t)
}

// neverReturns reports whether no way through a function comes to its end. Of functions that call each
// other in a circle, the first one that is asked for is taken for one that returns.
func (e *endless) neverReturns(at int32) bool {
	if at < 0 || int(at) >= len(e.p.Funcs) {
		return false
	}
	f := e.p.Funcs[at]
	if f.Extern != "" {
		return int(at) < len(e.ends) && e.ends[at]
	}
	if e.asked[at] || f.Stops || len(f.Blocks) == 0 {
		return e.never[at]
	}
	e.asked[at] = true
	reached := make([]bool, len(f.Blocks))
	work := []int32{0}
	reached[0] = true
	for next := 0; next < len(work); next++ {
		t := f.Blocks[work[next]].Term
		if t.Kind == mir.TermReturn {
			return false
		}
		for _, to := range e.next(t) {
			if !reached[to] {
				reached[to] = true
				work = append(work, to)
			}
		}
	}
	e.never[at] = true
	return true
}

// warning is what is said of a function that calls itself on every way through it, at the calls that it
// comes to first.
func (e *endless) warning(decl Declared, calls []source.Span) diag.Diagnostic {
	const most = 3
	name := "`" + e.p.File.Text[decl.Name.Start:decl.Name.End] + "`"
	d := diag.Diagnostic{
		Code:    diag.EndlessRecursion,
		Warning: true,
		Message: name + " calls itself on every way through it, so no call of it ever returns",
		Primary: diag.Label{Span: decl.Name, Text: "there is no way through " + name + " without another call of it"},
		Notes:   []string{"each call waits for the one that it makes. Without `-O` the program uses up its stack and stops with a report. With `-O` the calls can become a loop, which runs for ever and reports nothing"},
		Help:    []string{"look for the case that needs no further call, and return there before the call is made"},
	}
	for i, at := range calls {
		if i == most {
			break
		}
		text := "every call of " + name + " comes to this one"
		if len(calls) > 1 {
			text = name + " calls itself here"
		}
		if i > 0 {
			text = "and here, on another way"
		}
		d.Related = append(d.Related, diag.Label{Span: at, Text: text})
	}
	if decl.Method {
		d.Help = append(d.Help, "where the method of another value was meant, that of a field for example, write that value ahead of the dot")
	}
	d.Help = append(d.Help, "where it is meant to go on for ever, write a `for` loop, which needs no stack")
	return d
}
