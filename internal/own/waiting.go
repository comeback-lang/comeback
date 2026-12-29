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
	switch {
	case covers(waits.by.Span, pr.span):
		read := "read `" + c.p.File.Slice(pr.span) + "` into a variable before the `defer` statement, and pass that: a copy, or a `clone` where its type is a move type"
		if itself {
			d.Help = append(d.Help, "name `"+c.p.File.Slice(pr.span)+"` in the function literal, before it gives `"+gone+"` away, in place of passing it")
			read = "or " + read
		}
		d.Help = append(d.Help, read)
	case wraps && c.staysUntilReturn(move) && !strings.Contains(call, "\n"):
		d.Help = []string{}
		d.Fixes = append(d.Fixes, diag.Fix{Span: at, Replacement: "func() { " + call + " }()", Text: "defer a function literal that makes the call: it takes `" + gone + "` over when the function returns, and `" + used + "` can be used until then"})
	case wraps && c.staysUntilReturn(move):
		d.Help = []string{"defer a function literal that makes the call, " + literal + ": it takes `" + gone + "` over when the function returns, and `" + used + "` can be used until then"}
	case !itself && c.staysUntilReturn(move):
		d.Help = append(d.Help, "a deferred call that takes a value over takes it where the `defer` statement stands, and runs when the function returns: make the call where `"+used+"` is last used, without `defer`, or use `"+used+"` before the `defer` statement")
	default:
		or := ""
		if !c.inDefer(pr) {
			// What another deferred call reads is read when the function returns, wherever that stands.
			or = "or "
			d.Help = append(d.Help, "write the `defer` statement after the last use of `"+used+"`: the deferred call takes `"+gone+"` over where the statement stands")
		}
		block := "what the block does"
		if c.comesRound(move.block) {
			block = "what one turn of the loop does"
		}
		more := ": `" + used + "` can be used there until that function returns"
		if wraps {
			more = ", and defer a function literal there, " + literal + ": it takes `" + gone + "` over when that function returns"
		}
		d.Help = append(d.Help, or+"put "+block+" into a function of its own"+more)
	}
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
	captured := capturedBy(c.p, s)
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

// staysUntilReturn reports whether the block that declares what a deferred call took over ends no
// earlier than the function does, on every way from there: a deferred function literal that gives it
// away takes it over when the function returns.
func (c *checker) staysUntilReturn(from site) bool {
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
				return false
			}
			runs = b.Stmts[j].Kind == mir.StmtAssign && b.Stmts[j].Rv == mir.RvRunDefers
		}
		if runs {
			continue
		}
		for _, to := range succs(b.Term) {
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return true
}
