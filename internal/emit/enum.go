package emit

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
)

// Closed enums.
//
// A value of a closed enum is the integer it is stored as, and nothing more: LLVM is
// told no range for it and no default of a switch is marked as unreachable. A value
// that is no member can then only come from `unsafe` code, and where it reaches a
// switch that names every member the program ends with a fatal error in every build,
// optimized or not.

// member emits RvMember, the checked conversion to a closed enum: the destination, an
// optional of the enum, holds the operand as a member when a member has its value, and
// nothing otherwise.
//
// The operand is compared as it stands. It is made 128 bits wide by its own sign first,
// and the members by the sign of the type they are stored as, so that no value of a 64
// bit integer of either sign is taken for another: 0x151 is no member of an enum of
// bytes, and -1 is no member of an unsigned enum that has 0xFFFFFFFFFFFFFFFF.
func (e *emitter) member(s mir.Stmt) {
	T := e.p.Types
	at, dt := e.address(s.Dest)
	enum := T.Elem(T.Underlying(dt))
	base := T.EnumBase(enum)
	from := e.ty(s.A.Type)
	wide := e.def(pickText(e.isSigned(s.A.Type), "sext ", "zext ") + from + " " + e.value(s.A) + " to i128")
	// The values of the members, in order, as the numbers they are.
	unsigned := T.IsUnsigned(base)
	members := T.EnumMembers(enum)
	values := []int64{}
	for _, m := range members {
		values = append(values, m.Value)
	}
	sort.Slice(values, func(i int, j int) bool {
		if unsigned {
			return uint64(values[i]) < uint64(values[j])
		}
		return values[i] < values[j]
	})
	text := func(v int64) string {
		if unsigned {
			return strconv.FormatUint(uint64(v), 10)
		}
		return strconv.FormatInt(v, 10)
	}
	have, none, done := e.label("member"), e.label("nomember"), e.label("done")
	switch {
	case len(values) == 0:
		e.line("br label %" + none)
	case uint64(values[len(values)-1])-uint64(values[0]) == uint64(len(values)-1):
		// The members are every number from the least to the greatest: one test.
		off := e.def("sub i128 " + wide + ", " + text(values[0]))
		e.line("br i1 " + e.def("icmp ult i128 "+off+", "+strconv.Itoa(len(values))) + ", label %" + have + ", label %" + none)
	default:
		cases := []string{}
		for _, v := range values {
			cases = append(cases, "i128 "+text(v)+", label %"+have)
		}
		e.line("switch i128 " + wide + ", label %" + none + " [ " + strings.Join(cases, " ") + " ]")
	}
	e.mark(have)
	e.setTag(at, dt, mir.AltPresent)
	bt := e.ty(base)
	e.line("store " + bt + " " + e.def("trunc i128 "+wide+" to "+bt) + ", ptr " + e.payload(at, dt))
	e.line("br label %" + done)
	e.mark(none)
	e.setTag(at, dt, mir.AltAbsent)
	e.line("br label %" + done)
	e.mark(done)
}

// trap emits TermTrap: a value of a closed enum that is no member reached a switch that
// names every member. The program ends with a fatal error that says the type, the
// number and the place of the switch.
func (e *emitter) trap(t mir.Term) {
	T := e.p.Types
	enum := t.A.Type
	unsigned := "0"
	if T.IsUnsigned(T.EnumBase(enum)) {
		unsigned = "1"
	}
	// The call has a record, which says where the switch is in the trace of the error.
	// Nothing comes out of it.
	name := T.String(enum)
	e.where(t.Span)
	e.leaving(true, "", "void "+e.runtime("strayed")+"("+stringType+" { ptr "+e.m.Constant(name)+", i64 "+strconv.Itoa(len(name))+", ptr null }, i64 "+e.widen(e.value(t.A), enum)+", i8 "+unsigned+")", t.Span, 0)
	e.line("unreachable")
}

// pickText returns yes when the condition holds, and no otherwise.
func pickText(condition bool, yes string, no string) string {
	if condition {
		return yes
	}
	return no
}
