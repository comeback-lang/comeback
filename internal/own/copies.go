package own

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// The third part of the ownership checker follows the copies that function literals
// hold. A literal that is stored, returned or given away may run when the function that
// made it has returned, so it holds copies of the variables of copy types that it uses.
// In Go the literal and the function share those variables. Nothing is unsafe in the
// difference, and it is silent, so the programs that could tell are rejected:
//
//   - a literal changes its copy, and the variable is used again where the literal is
//     made, or later: read, assigned, or held by another literal;
//   - a literal only reads its copy, and the variable is assigned later, by the
//     function or by another literal.
//
// Later means on a path from the point where the literal is made, until the storage of
// the variable ends. A literal that keeps a count nobody else looks at is the common
// case, and it is right.
//
// A use counts when it is made through something that was given the variable before
// the literal was made: a borrow, a window, a function value that borrows, a deferred
// call. A named result is read where the function returns. And a function literal that
// is held as a value may run again with the same variables, so in its body the end
// leads back to the start for what it captured: a literal made inside it that changes
// a copy of a captured variable is made several times, as in a loop.

// kept is one copy of a place that a function value holds.
type kept struct {
	place  mir.Place   // what was copied, as the function that is checked names it
	writes bool        // the literal assigns its copy
	lit    source.Span // the literal
	assign source.Span // where the literal assigns its copy, when that is known
	block  int32       // where the function value is made
	stmt   int32
}

// The ways a use of a variable can differ from Go once a literal holds a copy of it.
const (
	useRead     = iota // the function reads the variable
	useAssigned        // the function assigns it
	useHeld            // another literal takes a copy of it, or borrows it
	useChanged         // another literal assigns it
	useReturned        // the function returns it, a named result
	useThrough         // it is reached through something that borrowed it before
)

// strayed is one use of a variable that a literal holds a copy of.
type strayed struct {
	copy int // the copy, in the list of the function
	how  int
	span source.Span
	// What a useThrough goes through: how the loan was made, whether the variable is
	// written through it, where it was made and the variable that holds it.
	via    uint8
	writes bool
	made   source.Span
	user   int32
}

// firstWrite returns where a function assigns one of its parameters, or no span.
func firstWrite(f mir.Func, param int32) source.Span {
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && !s.Dest.Global && s.Dest.Root == param {
				return s.Span
			}
		}
		for _, d := range block.Term.Dests {
			if !d.Global && d.Root == param {
				return block.Term.Span
			}
		}
	}
	return source.Span{}
}

// rooted returns the place of an operand when it is read from a variable or a part of
// one, and false for a constant and for a package variable.
func rooted(o mir.Operand) (mir.Place, bool) {
	if o.Kind != mir.OperandCopy || o.Place.Global {
		return mir.Place{}, false
	}
	return o.Place, true
}

// under returns the place a literal names when it names a part of what it captured:
// the place the function around it gave it, and the steps the literal adds.
func under(outer mir.Place, inner mir.Place) mir.Place {
	proj := []mir.Proj{}
	proj = append(proj, outer.Proj...)
	proj = append(proj, inner.Proj...)
	return mir.Place{Global: outer.Global, Root: outer.Root, Proj: proj}
}

// held returns the copies that function values take of the places a function passes
// along: the copies of an owning literal, and those made inside a literal that borrows,
// or that is called where it is written, which reach the variable of the function
// through what the literal captured. passed is what one statement hands to a function,
// with the function and how many of its first parameters are captures.
func (c *checker) held(fn int32, passed []mir.Arg, owning bool, span source.Span, depth int) []kept {
	out := []kept{}
	if fn < 0 || int(fn) >= len(c.p.Funcs) || depth > 8 {
		return out
	}
	callee := c.p.Funcs[fn]
	if callee.Bound {
		// A method value holds its receiver as Go does: as it was when it was made.
		return out
	}
	for i, arg := range passed {
		if i >= int(callee.Captures) || i >= len(callee.Params) {
			break
		}
		place, ok := rooted(arg.Value)
		if !ok {
			continue
		}
		param := callee.Params[i]
		switch arg.Pass {
		case mir.PassCopy:
			if owning {
				// A literal made inside this one that changes a copy of the copy is
				// reported where it is made: this one may run more than once.
				out = append(out, kept{place: place, writes: !callee.Locals[param].ReadOnly, lit: span, assign: firstWrite(callee, param)})
			}
		case mir.PassRef, mir.PassInout:
			// The literal reaches the variable where it is: a copy that is made inside
			// it is a copy of the variable.
			for _, k := range c.within(fn, param, depth+1) {
				k.place = under(place, k.place)
				out = append(out, k)
			}
		}
	}
	return out
}

// within returns the copies that function values made inside a function take of what
// one of its parameters stands for. The places are those of the parameter, without its
// root.
func (c *checker) within(fn int32, param int32, depth int) []kept {
	out := []kept{}
	f := c.p.Funcs[fn]
	add := func(found []kept) {
		for _, k := range found {
			if k.place.Root == param {
				k.place = mir.Place{Proj: k.place.Proj}
				out = append(out, k)
			}
		}
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer) {
				add(c.held(s.Func, s.Passed(), s.Rv == mir.RvClosure && s.Flag, s.Span, depth))
			}
		}
		if t := block.Term; t.Kind == mir.TermCall {
			add(c.held(t.Func, t.Args, false, t.Span, depth))
		}
	}
	return out
}

// copies reports the uses of a variable that differ from Go because a function literal
// holds a copy of it.
func (c *checker) copies() {
	ls := borrows(c.p, c.f)
	list := []kept{}
	made := [][][]int{}
	for b, block := range c.f.Blocks {
		at := [][]int{}
		for j := 0; j <= len(block.Stmts); j++ {
			found := []kept{}
			if s, ok := ls.stmtAt(b, j); ok {
				if s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer) {
					found = c.held(s.Func, s.Passed(), s.Rv == mir.RvClosure && s.Flag, s.Span, 0)
				}
			} else if t := block.Term; t.Kind == mir.TermCall {
				found = c.held(t.Func, t.Args, false, t.Span, 0)
			}
			ids := []int{}
			for _, k := range found {
				if _, _, ok := c.name(k.place); !ok {
					continue // a temporary of the compiler: no variable of the program
				}
				k.block, k.stmt = int32(b), int32(j)
				ids = append(ids, len(list))
				list = append(list, k)
			}
			at = append(at, ids)
		}
		made = append(made, at)
	}
	if len(list) == 0 {
		return
	}
	// What is held where each block starts: a copy is held from where it is made to
	// where the storage of its variable ends, on every path.
	in := [][]bool{}
	seen := []bool{}
	for range c.f.Blocks {
		in = append(in, make([]bool, len(list)))
		seen = append(seen, false)
	}
	step := func(st []bool, b int, j int) {
		for _, a := range ls.accesses(b, j) {
			if a.how != accFree || a.place.Global {
				continue
			}
			for id, k := range list {
				if k.place.Root == a.place.Root && relate(a.place, k.place) != apart {
					st[id] = false
				}
			}
		}
		for _, id := range made[b][j] {
			st[id] = true
		}
	}
	seen[0] = true
	for changed := true; changed; {
		changed = false
		for b, block := range c.f.Blocks {
			if !seen[b] {
				continue
			}
			st := make([]bool, len(list))
			copy(st, in[b])
			for j := 0; j <= len(block.Stmts); j++ {
				step(st, b, j)
			}
			for _, to := range succs(block.Term) {
				if !seen[to] {
					seen[to] = true
					changed = true
				}
				for id := range st {
					if st[id] && !in[to][id] {
						in[to][id] = true
						changed = true
					}
				}
			}
			if c.again && block.Term.Kind == mir.TermReturn {
				// The literal may run again: what a function value made in this run
				// holds of a captured variable is held when the next run starts.
				for id := range st {
					if st[id] && c.capture(list[id].place.Root) && !in[0][id] {
						in[0][id] = true
						changed = true
					}
				}
			}
		}
	}
	// What was lent before a copy is made, and is used after: the borrows of the
	// function, by the analysis that checks them.
	follows := len(ls.holders) > 0 && len(ls.list) > 0
	// Every use of a variable while a copy of it is held.
	found := []strayed{}
	for b, block := range c.f.Blocks {
		if !seen[b] {
			continue
		}
		st := make([]bool, len(list))
		copy(st, in[b])
		lent := []uint64{}
		later := [][]bool{}
		if follows && ls.reached[b] {
			lent = make([]uint64, len(ls.holders)*ls.words)
			copy(lent, ls.in[b])
			later = make([][]bool, len(block.Stmts)+1)
			live := ls.after(b)
			for j := len(block.Stmts); j >= 0; j-- {
				keep := make([]bool, len(live))
				copy(keep, live)
				later[j] = keep
				ls.back(live, b, j)
			}
		}
		for j := 0; j <= len(block.Stmts); j++ {
			if len(lent) > 0 {
				for _, id := range made[b][j] {
					k := list[id]
					for lid, l := range ls.list {
						if l.place.Global || relate(l.place, k.place) == apart {
							continue
						}
						writes := l.kind == loanExcl || l.mut
						if !k.writes && !writes {
							continue // a copy that is only read, and a variable that is only read
						}
						span, user := ls.next(lent, later[j], ls.defines(b, j), int32(lid), b, j)
						if user < 0 {
							continue
						}
						found = append(found, strayed{copy: id, how: useThrough, span: span, via: l.via, writes: writes, made: l.span, user: user})
					}
				}
				ls.step(lent, b, j)
			}
			if j == len(block.Stmts) && block.Term.Kind == mir.TermReturn {
				// A named result is read where the function returns.
				for id, k := range list {
					if st[id] && k.writes && c.result(k.place.Root) {
						found = append(found, strayed{copy: id, how: useReturned, span: block.Term.Span})
					}
				}
			}
			making := len(made[b][j]) > 0
			if s, ok := ls.stmtAt(b, j); ok {
				making = making || (s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure)
			}
			for _, a := range ls.accesses(b, j) {
				if a.how == accFree || a.place.Global {
					continue
				}
				for id, k := range list {
					if !st[id] || relate(a.place, k.place) == apart {
						continue
					}
					how := useRead
					switch {
					case a.how.changes() && (making || a.captured):
						how = useChanged
					case a.how.changes():
						how = useAssigned
					case making || a.captured:
						how = useHeld
					}
					if !k.writes && how != useAssigned && how != useChanged {
						continue // a copy that is only read, and a variable that is only read
					}
					found = append(found, strayed{copy: id, how: how, span: a.span})
				}
			}
			// A literal that changes its copy, made while another holds one.
			for _, id := range made[b][j] {
				if !list[id].writes {
					continue
				}
				for other, k := range list {
					if other != id && st[other] && !k.writes && relate(list[id].place, k.place) != apart {
						found = append(found, strayed{copy: other, how: useChanged, span: list[id].lit})
					}
				}
			}
			step(st, b, j)
		}
	}
	// One message for a variable: the first use in the source.
	first := map[int32]int{}
	roots := []int32{}
	for i, x := range found {
		root := list[x.copy].place.Root
		at, ok := first[root]
		if !ok {
			first[root] = i
			roots = append(roots, root)
			continue
		}
		if x.span.Start < found[at].span.Start {
			first[root] = i
		}
	}
	for _, root := range roots {
		c.strays(list, found[first[root]])
	}
}

// capture reports whether a local is a parameter that stands for a variable the
// function literal captured.
func (c *checker) capture(local int32) bool {
	for i, p := range c.f.Params {
		if p == local {
			return i < int(c.f.Captures)
		}
	}
	return false
}

// result reports whether a local is a named result of the function.
func (c *checker) result(local int32) bool {
	for _, r := range c.f.Results {
		if r == local && c.f.Locals[local].Name != "" {
			return true
		}
	}
	return false
}

// word returns the span of the keyword `func` a literal starts with: a label on the
// whole literal would cover its body.
func (c *checker) word(lit source.Span) source.Span {
	if lit.End-lit.Start > 4 {
		return source.Span{Start: lit.Start, End: lit.Start + 4}
	}
	return lit
}

// strays reports one use of a variable that a function literal holds a copy of.
func (c *checker) strays(list []kept, x strayed) {
	k := list[x.copy]
	text, _, _ := c.name(k.place)
	name := "`" + text + "`"
	t := c.p.Types.String(mir.PlaceType(c.p, c.f, k.place))
	holds := "a function literal that holds a copy of it was made"
	if k.writes {
		holds = "a function literal that changes its own copy of it was made"
	}
	d := diag.Diagnostic{Code: diag.CopyHeldApart}
	switch x.how {
	case useRead:
		d.Message = name + " is read after " + holds
		d.Primary = diag.Label{Span: x.span, Text: "this reads the " + name + " of the function, which the literal never changes"}
	case useAssigned:
		d.Message = name + " is assigned after " + holds
		d.Primary = diag.Label{Span: x.span, Text: "this does not reach the copy the literal holds"}
	case useHeld:
		d.Message = name + " is used by another function literal after " + holds
		d.Primary = diag.Label{Span: c.word(x.span), Text: "this literal does not see what the other one does to its copy"}
	case useChanged:
		d.Message = name + " is changed by another function literal after " + holds
		d.Primary = diag.Label{Span: c.word(x.span), Text: "what this literal does to " + name + " does not reach the copy the other one holds"}
	case useReturned:
		d.Message = name + " is returned after " + holds
		d.Primary = diag.Label{Span: x.span, Text: "this returns the " + name + " of the function, which the literal never changes"}
	}
	d.Related = []diag.Label{{Span: c.word(k.lit), Text: "this literal may run later, so it holds a copy of " + name}}
	if x.how == useThrough {
		c.through(&d, x, name, holds)
	}
	if c.again && x.how != useThrough && x.span.Start < k.lit.Start {
		d.Notes = append(d.Notes, "the function literal around this may run again, with the same "+name+": what one run does comes after the copies that an earlier run handed out")
	}
	if x.how == useHeld && x.span == k.lit {
		// The literal itself, in a later turn of a loop.
		d.Message = name + " is used by a function literal that is made several times, and each function value changes a copy of its own"
		d.Primary.Text = "every time this is reached, a function value is made with a copy of " + name + " as it is then"
		d.Related = []diag.Label{}
		if c.again {
			d.Related = append(d.Related, diag.Label{Span: c.word(c.f.Span), Text: "this literal may run more than once, and every run reaches the literal inside it again"})
		}
	}
	if k.writes && k.assign.End > k.assign.Start {
		d.Related = append(d.Related, diag.Label{Span: k.assign, Text: "and it changes that copy here"})
	}
	notes := []string{
		"a function literal that is stored, returned or given away can run when the function that made it has returned, so it copies the variables of copy types that it uses",
		"in Go the literal and the function share one variable, and this program would behave differently there: cb reports it in place of letting the difference pass in silence",
	}
	notes = append(notes, d.Notes...)
	d.Notes = notes
	switch {
	case k.writes:
		d.Help = []string{
			"let the literal return the new value, and assign it where the literal is called, as in `" + text + " = f(" + text + ")`",
			"or give the literal the variable when it is called: a parameter `" + parameterFor(text) + " inout " + t + "`, and `&" + text + "` at the call",
		}
		if x.how == useRead {
			d.Help = append(d.Help, "a literal that keeps a count of its own is fine: then nothing else uses "+name+" once the literal is made")
		}
	default:
		d.Help = []string{
			"make the literal after the last change of " + name + ", so that its copy is the final value",
			"or give the literal the value when it is called: a parameter `" + parameterFor(text) + " " + t + "`",
		}
	}
	c.diags = append(c.diags, d)
}

// through writes the words for a variable that is reached, after a literal took a copy
// of it, through something that was given the variable before: a borrow, a window, a
// function value that borrows it, or a deferred call.
func (c *checker) through(d *diag.Diagnostic, x strayed, name string, holds string) {
	holder, _, named := c.name(mir.LocalPlace(x.user))
	reads := "this reads the " + name + " of the function, which the literal never changes"
	changes := "what this does to " + name + " does not reach the copy the literal holds"
	switch x.via {
	case viaDefer:
		d.Message = name + " is read by a deferred call after " + holds
		d.Primary = diag.Label{Span: x.made, Text: "this runs when the function returns: it reads the " + name + " of the function, which the literal never changes"}
		if x.writes {
			d.Message = name + " is changed by a deferred call after " + holds
			d.Primary.Text = "this runs when the function returns: what it does to " + name + " does not reach the copy the literal holds"
		}
		return
	case viaClosure, viaMethod:
		when, label := "a function value made before is called", "a function value is made here, before the literal: it uses the "+name+" of the function, not a copy"
		if named {
			when, label = "`"+holder+"` is called", "`"+holder+"` is made here, before the literal: it uses the "+name+" of the function, not a copy"
		}
		d.Message = name + " is read when " + when + ", after " + holds
		d.Primary = diag.Label{Span: x.span, Text: reads}
		if x.writes {
			d.Message = name + " is changed when " + when + ", after " + holds
			d.Primary.Text = changes
		}
		d.Related = append(d.Related, diag.Label{Span: x.made, Text: label})
		return
	}
	by, label := "a borrow", "the borrow of "+name+" is made here, before the literal"
	if named {
		by, label = "`"+holder+"`", "`"+holder+"` borrows "+name+" here, before the literal"
	}
	d.Message = name + " is read through " + by + " after " + holds
	d.Primary = diag.Label{Span: x.span, Text: reads}
	if x.writes {
		d.Message = name + " can be changed through " + by + " after " + holds
		d.Primary.Text = changes
	}
	d.Related = append(d.Related, diag.Label{Span: x.made, Text: label})
}

// parameterFor returns a name for the parameter that would take a place of the
// program: the place itself when it is a variable, the last field of `p.name`, and a
// plain name for anything else.
func parameterFor(place string) string {
	name := place
	for i := len(place) - 1; i >= 0; i-- {
		if place[i] == '.' {
			name = place[i+1:]
			break
		}
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if !(ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch >= 0x80) {
			return "v"
		}
	}
	if name == "" {
		return "v"
	}
	return name
}
