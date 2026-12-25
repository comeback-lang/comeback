package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// narrower returns the clause that a function could be declared with where its own names a
// whole parameter and everything that it returns lies in one field of that: `r.buf` for a
// method with `from r` that returns `r.buf[r.start:r.end]`. The path leads to the field; it is
// empty where there is none, or where that cannot be told.
//
// With several names in the clause it is asked for the one at the place source: what is returned
// may lie in the others as well.
func narrower(p mir.Program, f mir.Func, source int) []int32 {
	path := []int32{}
	others := make([]bool, len(f.Locals))
	for i, from := range f.From {
		if from.At < 0 || from.At >= len(f.Params) {
			return path
		}
		others[f.Params[from.At]] = i != source
	}
	param := f.Params[f.From[source].At]
	if len(f.From[source].Path) > 0 || others[param] {
		return path // the same parameter is named twice, by two fields of it
	}
	if T := p.Types; T.Under(f.Locals[param].Type) != types.KindStruct || T.HoldsBorrow(f.Locals[param].Type) {
		return path
	}
	// holds reports whether a place may hold a borrow.
	holds := func(place mir.Place) bool {
		return p.Types.HoldsBorrow(mir.PlaceType(p, f, place)) || !place.Global && len(place.Proj) == 0 && f.Locals[place.Root].Dependent
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			// What a view or a list of views is given in one of these ways is not followed.
			switch {
			case s.Kind == mir.StmtSwap && holds(s.Base):
				return path
			case s.Kind == mir.StmtAssign && s.Rv == mir.RvReplace && holds(s.Base):
				return path
			case s.Kind == mir.StmtAssign && s.Rv == mir.RvCopy && s.A.Reads() && p.Types.HoldsBorrow(s.A.Type):
				return path
			}
		}
	}
	found, common := false, 0 // so many steps of path are common to all that is returned
	seen := make([]bool, len(f.Locals))
	todo := []int32{}
	ok := true
	// leads follows what a local that is returned refers to, one step back.
	leads := func(at mir.Place) {
		switch {
		case at.Global:
			ok = false
		case others[at.Root]:
		case at.Root == param:
			fields := []int32{}
			for _, step := range at.Proj {
				if step.Kind != mir.ProjField {
					break
				}
				fields = append(fields, step.Field)
			}
			if !found {
				path, common, found = fields, len(fields), true
			}
			n := 0
			for n < common && n < len(fields) && path[n] == fields[n] {
				n++
			}
			common = n
		case !seen[at.Root]:
			seen[at.Root] = true
			todo = append(todo, at.Root)
		}
	}
	for _, r := range f.Results {
		if t := f.Locals[r].Type; p.Types.HoldsBorrow(t) {
			seen[r] = true
			todo = append(todo, r)
		}
	}
	for i := 0; i < len(todo) && ok; i++ {
		local := todo[i]
		if l := f.Locals[local]; l.Kind == mir.LocalParam || !l.Dependent && !l.Ref && !p.Types.HoldsBorrow(l.Type) {
			return []int32{} // a value of the function, or another parameter
		}
		given := func(o mir.Operand) {
			if !o.Reads() || !p.Types.HoldsBorrow(o.Type) && p.Types.IsCopy(o.Type) {
				return
			}
			if root := f.Locals[o.Place.Root]; !o.Place.Global && o.Kind == mir.OperandMove && root.Kind != mir.LocalParam && !root.Ref && !root.Dependent && !p.Types.HoldsBorrow(root.Type) {
				return // the function made it and gives it away: the error of a result, say
			}
			leads(o.Place)
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Dest.Global || s.Dest.Root != local {
					continue
				}
				switch {
				case s.Kind == mir.StmtBorrow || s.Kind == mir.StmtHeld:
					leads(s.Base)
				case s.Kind != mir.StmtAssign:
				case s.Rv == mir.RvUse:
					given(s.A)
				case s.Rv == mir.RvBuild:
					for _, arg := range s.Args {
						given(arg)
					}
				case s.Rv == mir.RvWindow || s.Rv == mir.RvMapEntry || s.Rv == mir.RvMapKey || s.Rv == mir.RvMapValue || s.Rv == mir.RvMapLookup:
					leads(s.Base)
				default:
					ok = false
				}
			}
			for _, d := range block.Term.Dests {
				if !d.Global && d.Root == local && block.Term.Kind == mir.TermFind {
					leads(block.Term.A.Place)
				}
			}
		}
	}
	if !ok || !found {
		return []int32{}
	}
	shared := []int32{}
	for i := 0; i < common; i++ {
		shared = append(shared, path[i])
	}
	return shared
}

// narrowed returns what could be done where a place is changed beside a field of it that a call
// lends, and the clause of what is called names the whole: name the field there. what is how a
// message calls the whole. "" where that would not help, and for a function of another package,
// whose clause is not this one's to change.
func (c *checker) narrowed(l loan, what string, changed mir.Place) string {
	for _, block := range c.f.Blocks {
		t := block.Term
		if t.Kind != mir.TermCall || t.Span != l.carrier || t.Func < 0 {
			continue
		}
		callee := c.p.Funcs[t.Func]
		if callee.Pkg != c.f.Pkg || c.wholeWanted(callee) {
			continue
		}
		at := c.sourceOf(callee, l)
		if at < 0 {
			continue
		}
		path := narrower(c.p, callee, at)
		lent := l.place
		for _, field := range path {
			lent = mir.Field(lent, int(field))
		}
		if len(path) == 0 || relate(lent, changed) != apart {
			continue
		}
		field := ""
		for i, from := range callee.From {
			param := callee.Locals[callee.Params[from.At]]
			steps := from.Path
			if i == at {
				steps = path
			}
			if i > 0 {
				field += ", "
			}
			if from.Self {
				field += "&"
			}
			field += param.Name + c.p.Types.PathText(param.Type, steps)
		}
		if len(callee.From) > 1 {
			field = "(" + field + ")"
		}
		of := ""
		if len(callee.From) > 1 {
			of = "of `" + callee.Locals[callee.Params[callee.From[at].At]].Name + "` "
		}
		name := c.shownAs(callee)
		if isLiteral(callee) {
			name = "the function literal"
		}
		return "or declare " + name + " with `from " + field + "`: everything that it lends " + of + "lies there, and the rest of " + what + " is then free while the result is used"
	}
	return ""
}

// sourceOf returns the place in the clause of a function of the name that a loan came by, which
// is told by the type of what is lent, or -1 where two of them could be meant.
func (c *checker) sourceOf(callee mir.Func, l loan) int {
	if len(callee.From) == 1 {
		return 0
	}
	found := -1
	for i, from := range callee.From {
		if callee.Locals[callee.Params[from.At]].Type != mir.PlaceType(c.p, c.f, l.place) {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

// wholeWanted reports whether the program may need the clause of a function as it is: an
// interface or a constraint lists a method of its name that borrows, and names the whole of
// what that is called on, or the function is a value somewhere, of a type that has the clause.
func (c *checker) wholeWanted(f mir.Func) bool {
	T := c.p.Types
	name := f.Name
	for i := 0; i < len(f.Name); i++ {
		if f.Name[i] == '.' {
			name = f.Name[i+1:]
		}
	}
	for x := types.Type(1); int(x) < T.NumTypes(); x++ {
		if T.Kind(x) != types.KindInterface {
			continue
		}
		if at := T.IMethodSpelled(x, name); at >= 0 && T.Borrows(T.IMethod(x, at).Sig) {
			return true
		}
	}
	for _, g := range c.p.Funcs {
		for _, block := range g.Blocks {
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && !isLiteral(f) && c.p.Funcs[s.Func].Span == f.Span && c.p.Funcs[s.Func].File == f.File {
					return true
				}
			}
		}
	}
	return false
}
