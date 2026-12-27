package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// turns holds a function to the rule on function values that borrow and are lent to a deferred
// call in a loop.
//
// What such a value holds, the address of the receiver or of what a literal captured, lies in
// the function that makes it, in one place for each statement that makes one. The deferred call
// keeps the value and not what it holds, so a value that a later turn makes there of another
// receiver would be called in place of the one that the call was given. A method value that is
// written as the argument is no such case: the deferred call is given the receiver.
func (c *checker) turns() {
	for b, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !s.Flag {
				continue
			}
			for _, arg := range s.Passed() {
				if o := arg.Value; arg.Pass == mir.PassLend && whole(o) >= 0 && c.p.Types.Under(o.Type) == types.KindFunc && c.f.Locals[o.Place.Root].Dependent {
					c.madeAnew(int32(b), s, o)
				}
			}
		}
	}
}

// madeAnew reports a function value that the deferred call of a statement in block b is lent, if
// a turn of the loop around the statement may have made another one in its place.
func (c *checker) madeAnew(b int32, s mir.Stmt, lent mir.Operand) {
	round := c.loopOf(b)
	if !round[b] {
		return
	}
	// The locals that the value may have come through.
	from := []int32{lent.Place.Root}
	for i := 0; i < len(from); i++ {
		for j, block := range c.f.Blocks {
			for _, made := range block.Stmts {
				if made.Kind != mir.StmtAssign || made.Dest.Global || made.Dest.Root != from[i] || len(made.Dest.Proj) > 0 {
					continue
				}
				if at := whole(made.A); made.Rv == mir.RvUse && at >= 0 {
					if !holdsLocal(from, at) {
						from = append(from, at)
					}
					continue
				}
				if made.Rv != mir.RvClosure || made.Flag || !round[j] {
					continue
				}
				for _, held := range made.Args {
					if held.Reads() && c.anotherPlace(held.Place, round) {
						c.lastTurn(s, lent, made)
						return
					}
				}
			}
		}
	}
}

func holdsLocal(list []int32, local int32) bool {
	for _, one := range list {
		if one == local {
			return true
		}
	}
	return false
}

// loopOf returns the blocks of the loop that a block is part of: those that it leads to and that
// lead back to it. The block itself is not among them where it runs at most once.
func (c *checker) loopOf(block int32) []bool {
	next, before := make([][]int32, len(c.f.Blocks)), make([][]int32, len(c.f.Blocks))
	for i, b := range c.f.Blocks {
		next[i] = succs(b.Term)
		for _, to := range next[i] {
			before[to] = append(before[to], int32(i))
		}
	}
	reach := func(ways [][]int32) []bool {
		seen, list := make([]bool, len(ways)), []int32{block}
		for i := 0; i < len(list); i++ {
			for _, to := range ways[list[i]] {
				if !seen[to] {
					seen[to] = true
					list = append(list, to)
				}
			}
		}
		return seen
	}
	round, back := reach(next), reach(before)
	for i := range round {
		round[i] = round[i] && back[i]
	}
	return round
}

// anotherPlace reports whether a function value that the blocks of a loop make may hold another
// place in another turn. It holds the same one where that is a variable, or a part of one that no
// index and no borrow leads to, and so does a borrow that was given its place before the loop.
// What an index or a call yields is not looked into: it counts as another place.
func (c *checker) anotherPlace(p mir.Place, round []bool) bool {
	for _, step := range p.Proj {
		if step.Kind == mir.ProjIndex && step.Local >= 0 || step.Kind == mir.ProjLent {
			return true
		}
	}
	if p.Global {
		return false
	}
	l := c.f.Locals[p.Root]
	if l.Kind != mir.LocalTemp && !l.Ref && !l.Dependent && !c.p.Types.HoldsBorrow(l.Type) {
		return false // it owns its value, and stays where it is
	}
	is := func(d mir.Place) bool { return !d.Global && d.Root == p.Root }
	for i, b := range c.f.Blocks {
		if !round[i] {
			continue
		}
		for _, s := range b.Stmts {
			switch s.Kind {
			case mir.StmtAssign, mir.StmtBorrow, mir.StmtHeld:
				if is(s.Dest) {
					return true
				}
			case mir.StmtSwap:
				if is(s.Dest) || is(s.Base) {
					return true
				}
			}
		}
		for _, d := range b.Term.Dests {
			if is(d) {
				return true
			}
		}
	}
	return false
}

// lastTurn reports the function value lent to the deferred call of a statement, which every
// turn of the loop makes anew.
func (c *checker) lastTurn(s mir.Stmt, lent mir.Operand, made mir.Stmt) {
	name := c.f.Locals[lent.Place.Root].Name
	what := "a function value"
	if name != "" {
		what = "`" + name + "`"
	}
	d := diag.Diagnostic{
		Code:    diag.BorrowOutlives,
		Message: what + " does not live until the function returns, where a deferred call uses it",
		Primary: diag.Label{Span: pick(lent, s.Span), Text: what + " is lent to a deferred call here, until the function returns"},
		Related: []diag.Label{{Span: made.Span, Text: "every turn of the loop makes this function value anew, in place of the one before"}},
		Notes:   []string{"a deferred call runs when the function returns, and what it uses has to be there until then; a variable that a loop declares ends with every turn"},
		Help:    []string{},
	}
	if value := c.text(made.Span); value != "" && made.Func >= 0 && c.p.Funcs[made.Func].Bound && name != "" {
		d.Related[0].Text = "every turn of the loop makes this method value anew, in place of the one before"
		// What follows the name in the statement, without the parentheses that the name may stand in.
		call := strings.TrimLeft(c.p.File.Slice(source.Span{Start: d.Primary.Span.End, End: s.Span.End}), " \t)")
		called := c.isDeferred(d.Primary.Span) && strings.HasPrefix(call, "(")
		if c.nextTo(made.Span, s.Span) && !strings.Contains(value+call, "\n") {
			// What the receiver is called means the same in the statement.
			if called {
				d.Help = append(d.Help, "defer the call of the method, as in `defer "+value+call+"`: the deferred call then holds the receiver")
			} else {
				d.Help = append(d.Help, "write the method value in the call that is deferred, `"+value+"` in place of `"+name+"`: the deferred call then holds the receiver")
			}
		} else if called {
			d.Help = append(d.Help, "defer the call of the method itself, and not of `"+name+"`: the deferred call then holds the receiver that is written there")
		} else {
			d.Help = append(d.Help, "write the method value in the call that is deferred, in place of `"+name+"`: the deferred call then holds the receiver that is written there")
		}
	}
	if len(d.Help) > 0 {
		d.Help = append(d.Help, "or "+oneTurn)
	} else {
		d.Help = append(d.Help, oneTurn)
	}
	c.diags = append(c.diags, d)
}

// nextTo reports whether nothing but blanks and comments stands between an expression and a
// statement after it. A name then means the same in both.
func (c *checker) nextTo(from source.Span, to source.Span) bool {
	if from.End > to.Start {
		return false
	}
	between := c.p.File.Slice(source.Span{Start: from.End, End: to.Start})
	for {
		between = strings.TrimLeft(between, " \t\r\n;")
		end := -1
		switch {
		case between == "":
			return true
		case strings.HasPrefix(between, "//"):
			end = strings.Index(between, "\n")
		case strings.HasPrefix(between, "/*"):
			end = strings.Index(between, "*/") + 1
		}
		if end <= 0 {
			return false
		}
		between = between[end+1:]
	}
}
