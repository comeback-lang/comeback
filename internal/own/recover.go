package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds what the ownership checker says about a function that can stop a panic.
// Such a function returns after the panic, with what its named results hold, so they hold
// a value at every point that a panic can come from. MIR has the return as a block that
// the blocks of the panic lead to, and a result that may hold nothing there is found like
// any other use of a place without a value. Here the message says where it comes from:
// the program wrote no `return` at that point.

// stopped reports whether a block is the one in which a function returns after one of its
// deferred calls recovered a panic.
func stopped(f mir.Func, block int32) bool {
	if !f.Stops {
		return false
	}
	ran := map[int32]bool{}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers && f.Locals[s.Dest.Root].Type == types.Bool {
				ran[s.Dest.Root] = true
			}
		}
	}
	for _, b := range f.Blocks {
		if b.Term.Kind == mir.TermBranch && b.Term.Then == block && b.Term.A.Kind == mir.OperandCopy && ran[b.Term.A.Place.Root] {
			return true
		}
	}
	return false
}

// acrossPanic reports a named result that may hold no value where a panic comes out of a
// function that can stop it.
func (c *checker) acrossPanic(facts Facts, pr problem) {
	gone := facts.paths.place(pr.at)
	name := "`" + c.f.Locals[gone.Root].Name + "`"
	// The first point in the program where a panic finds the result without a value.
	at, found := mir.Term{}, false
	for i, b := range c.f.Blocks {
		t := b.Term
		if !facts.reached[i] || t.Unwind == 0 || t.Kind == mir.TermAssert && t.Panic == mir.PanicDeferred {
			continue
		}
		empties := false
		fl := &flow{facts: facts, st: facts.in[i].clone(), block: int32(i), next: facts.first[i], found: []problem{}}
		fl.walk(func(to int32, st state) {
			empties = empties || to == t.Unwind && st.bits[pr.at]&empty != 0 && st.from[pr.at] == pr.from
		})
		if empties && (!found || t.Span.Start < at.Span.Start) {
			at, found = t, true
		}
	}
	if !found {
		c.internal("_" + name + " holds no value after a recovery, and no panic comes from where it holds none")
		return
	}
	deferred, has := mir.Stmt{}, false
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && c.p.Funcs[s.Func].Recovers && !has {
				deferred, has = s, true
			}
		}
	}
	c.lost(facts, pr, at, deferred)
}

// lost reports that a panic at a point of the function finds a result without a value,
// and that a deferred call can stop it.
func (c *checker) lost(facts Facts, pr problem, at mir.Term, deferred mir.Stmt) {
	T := c.p.Types
	gone := facts.paths.place(pr.at)
	result := c.f.Locals[gone.Root]
	name := "`" + result.Name + "`"
	if c.said["panic "+result.Name] {
		return
	}
	c.said["panic "+result.Name] = true
	what := "a panic here"
	switch at.Kind {
	case mir.TermPanic:
		what = "this panic"
	case mir.TermCall, mir.TermCallMethod, mir.TermCallValue:
		what = "a panic in this call"
	}
	d := diag.Diagnostic{
		Code:    diag.ResultAcrossPanic,
		Primary: diag.Label{Span: at.Span},
		Notes:   []string{"after a recovery a function returns what its named results hold, so each of them holds a value wherever a panic can come from"},
	}
	t := mir.PlaceType(c.p, c.f, gone)
	held, _, _ := c.name(gone)
	if pr.from == noSite {
		d.Message = "the result " + name + " may have no value when the function recovers from a panic"
		d.Primary.Text = what + " can be recovered, and " + name + " has no value yet"
		d.Related = []diag.Label{{Span: result.Span, Text: name + " is declared here without a value: " + T.A(result.Type) + " has no zero value"}}
		// A function literal that the function defers itself can name the result.
		call := strings.TrimSpace(strings.TrimPrefix(c.p.File.Slice(deferred.Span), "defer"))
		if strings.HasPrefix(call, "func") {
			d.Help = []string{"assign " + name + " in the deferred function literal where `recover` yields a value"}
		} else {
			d.Help = []string{"recover in a function literal, which can give " + name + " a value: `defer func() { if v := recover() { ... } }()`"}
		}
		d.Help = append(d.Help, "or give "+name+" a value before the first call that can panic")
	} else {
		move := facts.sites[pr.from]
		d.Message = "the result " + name + " may hold no value when the function recovers from a panic"
		into := move.span.Start >= at.Span.Start && move.span.End <= at.Span.End
		d.Primary.Text = what + " can be recovered, and `" + held + "` holds no value then"
		label := "`" + held + "` is moved here"
		if into && at.Kind != mir.TermPanic {
			label = "`" + held + "` is moved into the call"
		}
		d.Related = []diag.Label{{Span: move.span, Text: label}}
		d.HelpAt = move.span
		d.Notes = append(d.Notes, T.WhyMoves(t)+": the function gives it away, and gets no value back for it on the way of a panic")
		if returning(c.p.File, move.span) {
			d.Help = append(d.Help, computeFirst(name))
		}
		switch {
		case T.Kind(T.Underlying(t)) == types.KindOptional:
			d.Help = append(d.Help, "leave `none` behind: write `take(&"+held+")` in the place of `"+held+"`")
		case T.HasZero(t):
			d.Help = append(d.Help, "leave a value behind: write `replace(&"+held+", "+c.zeroText(t)+")` in the place of `"+held+"`")
		default:
			d.Help = append(d.Help, "leave a value behind: write `replace(&"+held+", value)` in the place of `"+held+"`, with a value for the function to return after a recovery")
		}
		if T.Cloneable(t) {
			d.Help = append(d.Help, "or move a copy of it: `clone("+held+")`")
		}
	}
	d.Related = append(d.Related, diag.Label{Span: source.Span{Start: deferred.Span.Start, End: deferred.Span.Start + len("defer")}, Text: "the deferred call can stop a panic, and the function then returns"})
	c.diags = append(c.diags, d)
}

// zeroText writes the zero value of a type of a result as the program would.
func (c *checker) zeroText(t types.Type) string {
	T := c.p.Types
	switch T.Under(t) {
	case types.KindString:
		return `""`
	case types.KindSlice, types.KindMap, types.KindStruct, types.KindArray:
		return strings.TrimSpace(T.String(t)) + "{}"
	}
	return "value"
}

// returning reports whether a place in the source stands in the values of a `return`
// statement that begins on its line.
func returning(file source.File, at source.Span) bool {
	text := file.Slice(source.Span{Start: file.LineStart(file.LineOf(at.Start)), End: at.Start})
	last := strings.LastIndexAny(text, ";{}")
	return strings.HasPrefix(strings.TrimLeft(text[last+1:], " \t"), "return ")
}

// valueAt returns which value of a `return` a span lies in, from 0, and how many values the
// statement has. The text of the statement is walked from its start: MIR has no place for a
// value that is made there and copied.
func valueAt(text string, at int) (int, int) {
	depth, count, found := 0, 1, 0
	for i := 0; i < len(text); i++ {
		if i == at {
			found = count - 1
		}
		switch b := text[i]; b {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				count++
			}
		case '"', '\'', '`':
			for i++; i < len(text) && text[i] != b; i++ {
				if text[i] == '\\' && b != '`' {
					i++
				}
			}
		case '/':
			if i+1 < len(text) && text[i+1] == '/' {
				for i < len(text) && text[i] != '\n' {
					i++
				}
			}
		}
	}
	return found, count
}

// lentResult reports whether what stands at a span of a `return` statement is made for a
// result that the function lends its caller, and not for one that is a value of its own.
func (c *checker) lentResult(use source.Span, at source.Span) bool {
	i, count := valueAt(c.p.File.Slice(use), at.Start-use.Start)
	return count != len(c.f.Results) || c.p.Types.HoldsBorrow(c.f.Locals[c.f.Results[i]].Type)
}

// oneResult reports whether two pieces of a `return` statement, which stands at use, belong to one
// of the values that it gives.
func (c *checker) oneResult(use source.Span, a source.Span, b source.Span) bool {
	text := c.p.File.Slice(use)
	i, _ := valueAt(text, a.Start-use.Start)
	j, _ := valueAt(text, b.Start-use.Start)
	return i == j
}

// isResult reports whether a local is a named result of the function. In a function that can
// fail those are the variables after its parameters, one for each value of its result.
func (c *checker) isResult(local int32) bool {
	T := c.p.Types
	if c.f.Locals[local].Kind == mir.LocalResult {
		return true
	}
	if len(c.f.Results) != 1 || T.Under(c.f.Locals[c.f.Results[0]].Type) != types.KindResult {
		return false
	}
	count := 1
	if v := T.Value(T.Underlying(c.f.Locals[c.f.Results[0]].Type)); T.Kind(v) == types.KindTuple {
		count = T.Count(v)
	}
	at := int(local) - len(c.f.Params)
	return at >= 0 && at < count && at < int(c.f.Results[0]) && c.f.Locals[local].Kind == mir.LocalVar && c.f.Results[0] == int32(len(c.f.Params)+count)
}

// computeFirst is the help for a result that a `return` moves because a value after it can
// change it.
func computeFirst(name string) string {
	return "give the results after " + name + " their values before the `return`: a result that is named in its own position stays where it is, where no value after it can change it"
}
