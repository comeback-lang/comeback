package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// A deferral is what is known of a value that a deferred call took over where its `defer` statement
// stands, for the help on a later use of it.
type deferral struct {
	is    bool
	by    mir.Stmt // the statement
	plain bool     // the value is the receiver of the call, or an argument, and no literal gives it away
}

// afterDefer writes what helps where a value is used that a deferred call took over. A function literal
// that the `defer` statement calls itself takes a variable over when the function returns, as long as
// the block of the variable does not end before that, so a literal around the call is what most
// programs need. itself says that the statement has such a literal, and the block ends. used is the
// variable that is used, and gone the part of it that went to the call.
func (c *checker) afterDefer(d *diag.Diagnostic, pr problem, move site, waits deferral, itself bool, used string, gone string) {
	at := waits.by.Span
	call := strings.TrimSpace(c.p.File.Slice(source.Span{Start: at.Start + len("defer"), End: at.End}))
	at.Start = at.End - len(call)
	wraps := !itself && pr.how == howRead && c.givesOnly(waits)
	literal := "`defer func() { " + call + " }()`"
	if strings.Contains(call, "\n") || len(call) > 40 {
		literal = "`defer func() { ... }()`"
	}
	stays, given := c.untilReturn(move)
	block := "what the block does"
	if c.comesRound(move.block) {
		block = "what one turn of the loop does"
	}
	switch {
	case covers(waits.by.Span, pr.span):
		c.besideArgument(d, pr, stays, itself, gone, block)
	case wraps && stays && c.lentToDefer(pr):
		// A literal that takes the variable over would find it lent to the other call.
		d.Help = []string{"defer a function literal for each of the two calls, " + literal + " for the one that takes `" + gone + "` over: `" + gone + "` goes to both when the function returns, and the one that is deferred last runs first"}
	case wraps && stays && c.isResult(move.place.Root):
		// What the results hold when the deferred calls have run is what the function returns.
		d.Help = []string{"hold the value in a variable of its own, in place of the result `" + c.f.Locals[move.place.Root].Name + "`, and defer a function literal that makes the call: it takes a variable over when the function returns, and no result"}
	case wraps && stays && given:
		d.Help = []string{"defer a function literal that makes the call, " + literal + ": it takes over what `" + gone + "` holds when the function returns, which is another value where `" + gone + "` was given one"}
	case wraps && stays && !strings.Contains(call, "\n"):
		d.Help = []string{}
		d.Fixes = append(d.Fixes, diag.Fix{Span: at, Replacement: "func() { " + call + " }()", Text: "defer a function literal that makes the call: it takes `" + gone + "` over when the function returns, and `" + used + "` can be used until then"})
	case wraps && stays:
		d.Help = []string{"defer a function literal that makes the call, " + literal + ": it takes `" + gone + "` over when the function returns, and `" + used + "` can be used until then"}
	case !itself && stays:
		d.Help = append(d.Help, "a deferred call that takes a value over takes it where the `defer` statement stands, and runs when the function returns: make the call where `"+used+"` is last used, without `defer`, or use `"+used+"` before the `defer` statement")
	default:
		or := ""
		if !c.inDefer(pr) {
			// What another deferred call reads is read when the function returns, wherever that stands.
			or = "or "
			d.Help = append(d.Help, "write the `defer` statement after the last use of `"+used+"`: the deferred call takes `"+gone+"` over where the statement stands")
		}
		more := ": `" + used + "` can be used there until that function returns"
		if wraps {
			more = ", and defer a function literal there, " + literal + ": it takes `" + gone + "` over when that function returns"
		}
		d.Help = append(d.Help, or+"put "+block+" into a function of its own"+more)
	}
}

// besideArgument writes what helps where the statement that defers a call names, in an argument, a part
// of what the call takes over. stays and block say how long the variable lives, as in afterDefer.
func (c *checker) besideArgument(d *diag.Diagnostic, pr problem, stays bool, itself bool, gone string, block string) {
	T := c.p.Types
	part, t := c.p.File.Slice(pr.span), mir.PlaceType(c.p, c.f, pr.place)
	if itself {
		d.Help = append(d.Help, "name `"+part+"` in the function literal, before it gives `"+gone+"` away, in place of passing it")
		if T.Cloneable(t) && !T.IsCopy(t) {
			d.Help = append(d.Help, "or pass a copy of it: `clone("+part+")`")
		}
		return
	}
	if T.IsCopy(t) {
		d.Help = append(d.Help, "read `"+part+"` into a variable before the `defer` statement, and pass that")
		return
	}
	first := "make a copy before the `defer` statement, `v := clone(" + part + ")`, and pass that"
	if !T.Cloneable(t) {
		first = "read what the call needs of `" + part + "` before the `defer` statement, and pass that"
	}
	if !stays {
		first = "put " + block + " into a function of its own: there, " + first
	}
	d.Help = append(d.Help, first)
}

// lentToDefer reports whether a use lends a variable to a deferred call until that has run. A function
// literal that the statement calls itself is no such call: it takes the variable over with the others
// when the function returns.
func (c *checker) lentToDefer(pr problem) bool {
	for _, s := range c.f.Blocks[pr.block].Stmts {
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !covers(s.Span, pr.span) {
			continue
		}
		captured, lent := capturedBy(c.p, s)
		for i, arg := range s.Passed() {
			own := captured[i] && lent[i].End == lent[i].Start
			if arg.Pass != mir.PassCopy && !own && arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == pr.place.Root {
				return true
			}
		}
	}
	return false
}

// givesOnly reports whether a deferred call is given nothing but what it takes over and what function
// literals reach that it is lent: a literal around the call then computes nothing later than the
// statement did. A function that recovers has to be deferred by itself.
func (c *checker) givesOnly(waits deferral) bool {
	s := waits.by
	if c.p.Funcs[s.Func].Recovers {
		return false
	}
	if waits.plain {
		return len(s.Args) == 1
	}
	captured, _ := capturedBy(c.p, s)
	for i, arg := range s.Args {
		if local := whole(arg); !captured[i] && (local < 0 || !c.f.Locals[local].Slot) {
			return false
		}
	}
	return true
}

// inDefer reports whether a use stands in a `defer` statement.
func (c *checker) inDefer(pr problem) bool {
	for _, s := range c.f.Blocks[pr.block].Stmts {
		if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && covers(s.Span, pr.span) {
			return true
		}
	}
	return false
}

// untilReturn follows every way from where a deferred call took a value over. stays says that the block
// of the variable ends no earlier than the function does: a deferred function literal that gives it away
// takes it over when the function returns. given says that the variable is given a value on one of them.
func (c *checker) untilReturn(from site) (bool, bool) {
	given := false
	seen := make([]bool, len(c.f.Blocks))
	work := []int32{from.block}
	for next := 0; next < len(work); next++ {
		b := c.f.Blocks[work[next]]
		first := 0
		if next == 0 {
			first = int(from.stmt) + 1
		}
		runs := false
		for j := first; j < len(b.Stmts) && !runs; j++ {
			if b.Stmts[j].Kind == mir.StmtEnd && ends(b.Stmts[j], from.place.Root) {
				return false, given
			}
			given = given || assigned(b.Stmts[j]) == from.place.Root
			runs = b.Stmts[j].Kind == mir.StmtAssign && b.Stmts[j].Rv == mir.RvRunDefers
		}
		if runs {
			continue
		}
		for _, dest := range b.Term.Dests {
			given = given || !dest.Global && dest.Root == from.place.Root && len(dest.Proj) == 0
		}
		for _, to := range succs(b.Term) {
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return true, given
}
