package hint

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// SameDeeds reports whether two programs do the same things in the same order: the one that a hint is given for, and
// the one that its change leaves. It is asked beside the rules that a hint is given by. Those know why a change is
// right, and this knows nothing of them: it finds what a rule has not thought of, as a value that is freed at another
// time, a check that comes before another one, or a value of another type in an interface.
//
// Only what is lent, and whether it is lent for writing, may be different. The functions that cb holds itself are the
// same in both.
func SameDeeds(before mir.Program, files source.File, after mir.Program, changed source.File) bool {
	a, b := declaredIn(before, files), declaredIn(after, changed)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if deeds(before, before.Funcs[a[i]]) != deeds(after, after.Funcs[b[i]]) {
			return false
		}
	}
	return true
}

// declaredIn returns the functions of a program that its own files declare.
func declaredIn(p mir.Program, files source.File) []int {
	out := []int{}
	for i, f := range p.Funcs {
		if !files.Part(f.Span.Start).Held {
			out = append(out, i)
		}
	}
	return out
}

// deeds writes down what a function does, block by block: what it calls, frees, gives away, prints, checks and makes a
// value of a type of. What it reads and borrows is left out.
func deeds(p mir.Program, f mir.Func) string {
	var b strings.Builder
	b.WriteString(f.Name) // with its type arguments
	named := func(at mir.Place) string {
		root := "a global"
		if !at.Global {
			root = f.Locals[at.Root].Name
			if root == "" {
				root = p.Types.String(f.Locals[at.Root].Type)
			}
		}
		return root + "." + strconv.Itoa(len(at.Proj))
	}
	given := func(o mir.Operand) {
		if o.Kind == mir.OperandMove && !p.Types.IsCopy(mir.PlaceType(p, f, o.Place)) {
			b.WriteString(" gives " + named(o.Place))
		}
	}
	for i, block := range f.Blocks {
		b.WriteString("\n" + strconv.Itoa(i) + ":")
		for _, s := range block.Stmts {
			switch s.Kind {
			case mir.StmtDrop:
				b.WriteString(" frees " + named(s.Base))
			case mir.StmtAssign:
				if s.Rv != mir.RvUse || s.Drops {
					b.WriteString(" makes " + strconv.Itoa(int(s.Rv)))
				}
				if s.Drops {
					b.WriteString(" in place of " + named(s.Dest))
				}
				if s.Rv == mir.RvInterface || s.Rv == mir.RvBuild && p.Types.Under(mir.PlaceType(p, f, s.Dest)) == types.KindInterface {
					// The type is kept with the value, and a program can ask for it.
					b.WriteString(" of " + p.Types.String(s.A.Type))
					for _, o := range s.Args {
						b.WriteString(" of " + p.Types.String(o.Type))
					}
				}
			case mir.StmtBorrow, mir.StmtEnd, mir.StmtHeld:
				continue
			default:
				b.WriteString(" does " + strconv.Itoa(int(s.Kind)))
			}
			given(s.A)
			given(s.B)
			for _, o := range s.Args {
				given(o)
			}
		}
		b.WriteString(" ends " + strconv.Itoa(int(block.Term.Kind)) + " " + strconv.Itoa(int(block.Term.Panic)))
		if block.Term.Kind == mir.TermAssert {
			// Which check it is: a program can tell which of two was made first.
			for _, o := range []mir.Operand{block.Term.X, block.Term.Y} {
				if o.Kind == mir.OperandCopy || o.Kind == mir.OperandMove {
					b.WriteString(" on " + named(o.Place))
				}
			}
		}
		if block.Term.Kind == mir.TermCall {
			b.WriteString(" " + p.Funcs[block.Term.Func].Name)
		}
		given(block.Term.A)
		for _, a := range block.Term.Args {
			given(a.Value)
		}
	}
	return b.String()
}
