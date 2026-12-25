package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file names shared values in the messages of the checker: a value that is given away
// twice wants a second owner, and what is reached through a shared value is held by a copy of
// the owner, which costs a count.

// moreOwners says how a value that was moved, and is now moved again, gets a second owner. It
// returns "" for a value that is mostly wanted twice as two values: those are cloned.
func (c *checker) moreOwners(pr problem, move site, name string, t types.Type) string {
	T := c.p.Types
	if move.stmt >= 0 {
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && s.Rv == mir.RvShare {
			if pr.how == howPart {
				return "`shared(" + name + ")` took the value over, and nothing changes what is shared: change `" + name + "` before it is shared"
			}
			return "`shared(" + name + ")` took the value over and gave its first owner: keep that owner in a variable, and use the variable here, since each copy of it is one more owner of the same value"
		}
	}
	if pr.how != howMove || T.HoldsBorrow(t) {
		return ""
	}
	const several = "for one value that several owners read and none of them changes, "
	switch {
	case T.Kind(t) == types.KindPointer:
		if c.isParam(pr.place) {
			return several + "declare `" + name + "` as a `shared " + T.String(T.Elem(t)) + "`, which the caller makes with `shared(...)`: each copy of it is one more owner"
		}
		return several + "make it with `shared(...)` in place of `new(...)`: `" + name + "` is then a `shared " + T.String(T.Elem(t)) + "`, and each copy of it is one more owner"
	case T.IsDynamic(t):
		methods := ", whose methods are called as before"
		if T.NumIMethods(t) == 0 {
			methods = ""
		}
		return several + "share it: `shared(" + name + ")` is a `shared " + T.String(t) + "`" + methods + ", and each copy of it is one more owner"
	case T.Under(t) == types.KindFunc && !T.IsMutating(t):
		of := T.String(t)
		if T.Kind(t) == types.KindFunc {
			of = "(" + of + ")"
		}
		owner := c.another("own")
		return several + "share it: `" + owner + " := shared(" + name + ")` is a `shared " + of + "`, called as `(*" + owner + ")(...)`, and each copy of it is one more owner"
	}
	return ""
}

// isParam reports whether a place is a parameter of the function, as a whole.
func (c *checker) isParam(place mir.Place) bool {
	for _, p := range c.f.Params {
		if !place.Global && len(place.Proj) == 0 && p == place.Root {
			return true
		}
	}
	return false
}

// ownerOf finds the shared value that a place is reached through, the first on the way to it.
// It returns the owner as the program writes it, a name for a variable that holds another owner
// of the same value, and the place as it is reached through that: `s.cfg`, `cfg` and
// `cfg.hosts`. ok is false where no shared value leads to the place, or where the program has
// no name for it.
func (c *checker) ownerOf(place mir.Place) (owner string, name string, through string, ok bool) {
	at := -1
	for i, step := range place.Proj {
		if step.Kind == mir.ProjShared {
			at = i
			break
		}
	}
	if at < 0 {
		return "", "", "", false
	}
	up := upTo(place, at)
	owner, ok = c.part(up)
	if !ok || strings.ContainsAny(owner, "*[(") || c.elementOf(up) {
		return "", "", "", false
	}
	whole, ok := c.part(place)
	name = c.another(owner)
	switch {
	case ok && strings.HasPrefix(whole, owner+"."):
		return owner, name, name + strings.TrimPrefix(whole, owner), true
	case ok && whole == "*"+owner:
		return owner, name, "*" + name, true
	}
	return "", "", "", false
}

// upTo returns the place that the first steps of a place lead to.
func upTo(place mir.Place, steps int) mir.Place {
	proj := make([]mir.Proj, steps)
	copy(proj, place.Proj)
	place.Proj = proj
	return place
}

// elementOf reports whether a place is reached through an index or another step that `part`
// leaves out of its name.
func (c *checker) elementOf(place mir.Place) bool {
	for _, step := range place.Proj {
		if step.Kind != mir.ProjField && step.Kind != mir.ProjDeref && step.Kind != mir.ProjShared {
			return true
		}
	}
	return false
}

// another returns a name for a variable that holds a copy of the owner that is written as text:
// the name of the field, where no local of the function has it.
func (c *checker) another(text string) string {
	names := []string{"own", "kept", "held"}
	if dot := strings.LastIndex(text, "."); dot >= 0 {
		names = []string{text[dot+1:], "own", "kept", "held"}
	}
	for _, name := range names {
		taken := false
		for _, l := range c.f.Locals {
			taken = taken || l.Name == name
		}
		if !taken {
			return name
		}
	}
	return names[0]
}

// sharedArgument returns, for what a call reads, the shared value that it is or is reached
// through, as the program writes it, and a name for another owner of the same value.
func (c *checker) sharedArgument(a access) (string, string) {
	if owner, name, _, ok := c.ownerOf(a.place); ok {
		return owner, name
	}
	place := a.place
	if n := len(place.Proj); n > 0 && place.Proj[n-1].Kind == mir.ProjShared {
		place = upTo(place, n-1)
	}
	if !c.p.Types.IsShared(mir.PlaceType(c.p, c.f, place)) || c.elementOf(place) {
		return "", ""
	}
	owner, ok := c.part(place)
	if !ok || strings.HasPrefix(owner, "*") {
		return "", ""
	}
	return owner, c.another(owner)
}
