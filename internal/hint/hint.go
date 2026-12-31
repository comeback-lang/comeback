// Package hint finds the signatures of a program that ask for more than the function needs: a parameter
// declared `inout` that is never written, `inout var` where `inout` would do, and a type declared `mutating func`
// that never holds a function which changes what it captured.
//
// A hint is no mistake of the program. `cb check` gives them where it is asked, and a build never does. What a
// body needs is asked of the MIR (see the package needs), and only for a program in which nothing is wrong.
package hint

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/needs"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// largest is how many words a value of a copy type has at most for which a hint offers the default mode. That
// mode copies the value for every call, and `inout` hands over its address, which may be why it is there.
const largest = 4

// program is what the hints are made from. Functions are known by where their declaration starts: a function with
// type parameters has an instance for each list of type arguments, and one declaration.
type program struct {
	tree   syntax.Tree
	info   check.Info
	layout types.Layout
	all    bool                 // also what another package can call
	named  map[string]bool      // the names in the files that are out of sight
	varies map[string]bool      // the names whose declaration may be another one in another program (see varying)
	need   map[int][]needs.Need // what the functions need of their parameters
	value  map[int]bool         // the functions that are used as values, or that the compiler calls
	raw    bool                 // whether a package of the program may have raw pointers (see raws)
	boxed  bool                 // whether it can ask for the type of a function literal (see boxesFuncs)
	lits   []source.Span        // where its function literals are, when it can
	listed map[string]bool      // the methods that interfaces ask for
	stored map[types.Type]bool  // the declared function types that a function of another type is stored in
}

// Of returns the hints for the package that was named, in the order of the text. lowered has the MIR of the
// program, and that of its functions with type parameters where these are followed by themselves. With all the
// functions that other packages can call are looked at as well: some of their calls may be out of sight. out tells of the
// files that lie beside those of the program: a hint holds for every program that has the function.
func Of(tree syntax.Tree, info check.Info, lowered []mir.Program, layout types.Layout, out Outside, all bool) []diag.Diagnostic {
	h := program{tree: tree, info: info, layout: layout, all: all, named: out.Names, boxed: out.Others, need: map[int][]needs.Need{}, value: map[int]bool{}, listed: map[string]bool{}, stored: map[types.Type]bool{}}
	for _, p := range lowered {
		h.ask(p)
		h.boxed = h.boxed || boxesFuncs(p)
		h.info.Types = p.Types // the program comes last, and its table has the methods as they are now
	}
	own, any := h.raws()
	if own || out.RawOwn {
		return []diag.Diagnostic{}
	}
	h.raw = any || out.Raw
	h.varies = h.varying(out.Varies)
	if h.boxed {
		h.lits = h.literals()
	}
	h.interfaces()
	hints, seen := []diag.Diagnostic{}, map[int]bool{}
	for _, f := range info.Funcs {
		if h.raw || f.Pkg != info.Target || f.Lit || f.Abstract || f.Value || f.Extern || f.Called || f.Decl <= 0 {
			continue
		}
		at := h.declared(f)
		need, is := h.need[at]
		if !is || seen[at] || h.value[at] || h.named[f.Name] || h.writes(f.Decl, h.varies, true) || f.Method && f.Name == "cleanup" || !all && h.imported(f) {
			continue
		}
		seen[at] = true
		if f.Method && h.listed[f.Name] {
			// The interface says how the receiver and the parameters are lent. Where the method asks for more, its
			// type does not implement the interface, and a program can ask for that while it runs.
			continue
		}
		if f.Recv != 0 {
			hints = append(hints, h.hints(f, h.tree.Node(f.Decl).D, -1, 1, need)...)
		}
		list := h.tree.Node(h.tree.Node(f.Decl).B).A
		for g, i := 0, 0; g < h.tree.ListLen(list); g++ {
			group := h.tree.ListAt(list, g)
			n := max(h.tree.ListLen(h.tree.Node(group).A), 1)
			hints = append(hints, h.hints(f, group, i, n, need)...)
			i += n
		}
	}
	hints = append(hints, h.types()...)
	diag.Sort(hints)
	return hints
}

func (h *program) declared(f check.Func) int {
	return h.tree.Node(f.Decl).Span.Start
}

// ask notes what the functions of a program need: of the instances of one function the most that any of them does. A
// function that is used as a value, or that the compiler calls, is noted as well.
func (h *program) ask(p mir.Program) {
	for i, f := range p.Funcs {
		for _, block := range f.Blocks {
			for k, arg := range block.Term.Args {
				if block.Term.Kind == mir.TermCall && k < len(p.Funcs[block.Term.Func].Params) {
					to := p.Funcs[block.Term.Func]
					h.store(p, f, to.Locals[to.Params[k]].Type, arg.Value)
				}
			}
			for _, s := range block.Stmts {
				if s.Kind == mir.StmtAssign {
					dest := mir.PlaceType(p, f, s.Dest)
					h.store(p, f, dest, s.A)
					for _, o := range s.Args {
						h.store(p, f, dest, o)
					}
				}
				if s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer || s.Rv == mir.RvCode) {
					h.value[p.Funcs[s.Func].Span.Start] = true
				}
			}
			if f.Made && block.Term.Kind == mir.TermCall {
				h.value[p.Funcs[block.Term.Func].Span.Start] = true
			}
		}
		if f.Made || f.Loop || f.Extern != "" || !done(f) {
			continue
		}
		at, need := f.Span.Start, needs.Of(p, int32(i))
		if known, is := h.need[at]; is && len(known) == len(need) {
			for k := range need {
				need[k] = max(need[k], known[k])
			}
		}
		h.need[at] = need
	}
}

// store notes that a value is stored in a place of another type, which is a declared function type or an optional of
// one. The value has the type of the place that it stands in: an operand has that of the place that it goes to.
func (h *program) store(p mir.Program, f mir.Func, to types.Type, o mir.Operand) {
	if o.Kind != mir.OperandCopy && o.Kind != mir.OperandMove {
		return
	}
	T, from := p.Types, mir.PlaceType(p, f, o.Place)
	if T.Kind(to) == types.KindOptional {
		to = T.Elem(to)
	}
	if T.Kind(from) == types.KindOptional {
		from = T.Elem(from)
	}
	if to != from && T.Kind(to) == types.KindNamed && T.Under(to) == types.KindFunc {
		h.stored[to] = true
		h.stored[T.Origin(to)] = true
	}
}

// done reports whether a function does something and comes back. One that does nothing yet, or only panics, is
// still to be written: nobody knows what it will need.
func done(f mir.Func) bool {
	does := false
	for i, block := range f.Blocks {
		if block.Term.Kind != mir.TermReturn {
			continue
		}
		does = does || i > 0
		for _, s := range block.Stmts {
			does = does || s.Kind != mir.StmtEnd
		}
	}
	return does
}

// interfaces notes the methods that the interfaces of the program ask for.
func (h *program) interfaces() {
	T := h.info.Types
	for i := 0; i < T.NumTypes(); i++ {
		t := types.Type(i)
		if T.Kind(t) != types.KindInterface {
			continue
		}
		for k := 0; k < T.NumIMethods(t); k++ {
			h.listed[T.IMethod(t, k).Name] = true
		}
	}
}

// imported reports whether another package can call a function: its signature is a promise then, which may ask for more
// than the body needs today, and its calls there are out of sight.
func (h *program) imported(f check.Func) bool {
	return h.promised(f.Name)
}

// promised reports whether another package can name what the package that was named declares under a name.
func (h *program) promised(name string) bool {
	return types.Exported(name) && h.info.Packages[h.info.Target].Name != "main"
}

// hints returns the hints for the n parameters from number i on that one mode stands behind, or for the receiver, where i
// is -1. Where all of them need the same they get one hint, and else each that needs less than it asks for its own.
func (h *program) hints(f check.Func, group int32, i int, n int, needed []needs.Need) []diag.Diagnostic {
	reads, writes := []int{}, []int{}
	for k := i; k < i+n; k++ {
		o, at := h.param(f, k), k
		if f.Recv != 0 {
			at++
		}
		if o.Mode != types.ModeInout || at >= len(needed) {
			continue
		}
		T := h.info.Types
		switch {
		case needed[at] == needs.Reads && T.HoldsCell(o.Type):
			// What a cell guards is changed through a borrow for reading: the mode may say so to the reader.
		case needed[at] == needs.Reads && h.boxed && h.marked(o.Type):
			// The parameter would have another type, and the program can ask for it.
		case needed[at] == needs.Reads && (!T.IsCopy(o.Type) || T.Size(o.Type, h.layout) <= largest*int64(h.layout.Pointer)):
			reads = append(reads, k)
		case needed[at] == needs.Writes && o.Whole:
			// Without `var` the function has the length that the slice had when it was called.
			writes = append(writes, k)
		}
	}
	out := []diag.Diagnostic{}
	for need, list := range [][]int{reads, writes} {
		if len(list) == n {
			out = append(out, h.hint(f, group, list, true, needs.Need(need))...)
			continue
		}
		for _, k := range list {
			out = append(out, h.hint(f, group, []int{k}, false, needs.Need(need))...)
		}
	}
	return out
}

func (h *program) param(f check.Func, i int) check.Object {
	if i < 0 {
		return h.info.Objects[f.Recv]
	}
	return h.info.Objects[f.Params[i]]
}

// hint returns the hint for some of the parameters that one mode stands behind, or for all of them: need is what the
// function needs of each.
func (h *program) hint(f check.Func, group int32, list []int, all bool, need needs.Need) []diag.Diagnostic {
	mode := h.mode(group)
	if mode.End == mode.Start {
		return []diag.Diagnostic{}
	}
	o := h.param(f, list[0])
	text := strings.TrimRight(h.tree.File.Slice(mode), " ")
	names := []string{}
	for _, k := range list {
		names = append(names, "`"+h.param(f, k).Name+"`")
	}
	name, never := names[0], "never writes it"
	is, them := " is declared `", "it"
	switch {
	case len(list) == 2:
		name, never = names[0]+" and "+names[1], "writes neither"
	case len(list) > 2:
		name, never = strings.Join(names[:len(names)-1], ", ")+" and "+names[len(names)-1], "writes none of them"
	case o.Name == "" || o.Name == "_":
		name = "a parameter of type `" + h.tree.Text(h.tree.Node(group).B) + "`"
		if list[0] < 0 {
			name = "the receiver"
		}
	}
	if len(list) > 1 {
		is, them = " are declared `", "them"
	}
	d := diag.Diagnostic{Warning: true, Hint: true, Primary: diag.Label{Span: source.Span{Start: mode.Start, End: mode.Start + len(text)}}}
	if !all {
		// Another name of the group may get a hint of its own.
		d.Primary.Span = h.tree.Node(h.tree.ListAt(h.tree.Node(group).A, h.within(group, o.Name))).Span
	}
	fix := diag.Fix{Span: mode, Text: "remove `" + text + "`", Choice: h.imported(f)}
	if need == needs.Writes {
		d.Code = diag.NeverReplaced
		d.Message = name + is + "inout var`, and `" + f.Name + "` never gives " + them + " another value"
		d.Primary.Text = "asks the caller for the variable itself"
		d.Notes = []string{"without `var` the value is lent for writing just as well, also from a place that is no variable of this type"}
		if h.info.Types.Under(o.Type) == types.KindSlice {
			whose := "its elements"
			if len(list) > 1 {
				whose = "their elements"
			}
			d.Message = name + is + "inout var`, and `" + f.Name + "` changes no more than " + whose
			d.Notes = []string{"without `var` the elements are lent for writing just as well, also those of a part of a slice"}
		}
		fix.Span.Start += strings.Index(h.tree.File.Slice(mode), "var")
		fix.Text = "remove `var`"
		if !all {
			fix.Span, fix.Replacement, fix.Text = h.tree.Node(group).Span, h.apart(group, o.Name, "inout "), "declare "+name+" without `var`"
		}
		d.Fixes = []diag.Fix{fix}
		return []diag.Diagnostic{d}
	}
	d.Code = diag.NeverWritten
	d.Message = name + is + text + "`, and `" + f.Name + "` " + never
	d.Primary.Text = "asks the caller for a place that can be written"
	d.Notes = []string{"nothing else may use a place while it is lent for writing, and a place that can only be read is not lent so at all"}
	if !all {
		fix.Span, fix.Replacement, fix.Text = h.tree.Node(group).Span, h.apart(group, o.Name, ""), "declare "+name+" without `"+text+"`"
	}
	where := map[int]bool{} // where the calls are
	for _, k := range list {
		calls, sure := h.calls(f, k)
		if !sure {
			return []diag.Diagnostic{}
		}
		fix.Also = append(fix.Also, calls...)
		for _, call := range calls {
			where[call.Span.Start] = true
		}
	}
	also := ", and the `&` in the "
	if !all {
		also = ", and remove the `&` in the "
	}
	switch n := len(where); {
	case n == 1:
		fix.Text += also + "call"
	case n > 1 && len(list) > 1:
		fix.Text += ", and each `&` for " + them + " in the calls"
	case n > 1:
		fix.Text += also + strconv.Itoa(n) + " calls"
	}
	d.Fixes = []diag.Fix{fix}
	return []diag.Diagnostic{d}
}

// within returns which of the names of a group a parameter has.
func (h *program) within(group int32, name string) int {
	g := h.tree.Node(group)
	for k := 0; k < h.tree.ListLen(g.A); k++ {
		if h.tree.Text(h.tree.ListAt(g.A, k)) == name {
			return k
		}
	}
	return 0
}

// types returns the hints for the declared types over a `mutating func`. Whether a function that changes what it
// captured is stored in one is not asked here: the change that such a hint offers does not compile then, and
// package build leaves out each hint whose change does not.
func (h *program) types() []diag.Diagnostic {
	out := []diag.Diagnostic{}
	if h.boxed || h.opensFunc() {
		return out
	}
	for at, o := range h.info.Objects {
		if o.Kind != check.ObjType || o.Pkg != h.info.Target || o.Ident == 0 || !h.stored[o.Type] {
			continue
		}
		spec := h.spec(o.Ident)
		n := h.tree.Node(h.tree.Node(spec).B)
		if spec == 0 || n.Kind != syntax.NodeFuncType || n.Flag&syntax.FlagMutating == 0 {
			continue
		}
		outside, promised := false, false
		if o.Func < 0 {
			outside, promised = h.leadTo(int32(at))
		}
		if outside || promised && !h.all {
			continue
		}
		word := source.Span{Start: n.Span.Start, End: n.Span.Start + len("mutating")}
		if h.tree.File.Slice(word) != "mutating" {
			continue
		}
		rest := h.tree.File.Text[word.End:n.Span.End]
		out = append(out, diag.Diagnostic{
			Code:    diag.NeverMutates,
			Warning: true,
			Hint:    true,
			Message: "`" + o.Name + "` is declared `mutating func`, and no function that is stored in it changes what it captured",
			Primary: diag.Label{Span: word, Text: "asks for a place that can be written, wherever such a function is called"},
			Notes:   []string{"a `func` can also be called where it is only lent for reading, as in a field of a parameter without `inout`"},
			Fixes: []diag.Fix{{
				Span:   source.Span{Start: word.Start, End: word.End + len(rest) - len(strings.TrimLeft(rest, " "))},
				Text:   "remove `mutating`",
				Choice: promised,
			}},
		})
	}
	return out
}

// spec returns the declaration of a type by the name in it.
func (h *program) spec(ident int32) int32 {
	for i, n := range h.tree.Nodes {
		if n.Kind == syntax.NodeTypeSpec && n.A == ident {
			return int32(i)
		}
	}
	return 0
}

// mode returns where the mode of a group of parameters, or of a receiver, is written, with the blanks behind it.
func (h *program) mode(group int32) source.Span {
	g := h.tree.Node(group)
	from, to := g.Span.Start, h.tree.Node(g.B).Span.Start
	if g.Kind == syntax.NodeReceiver {
		if g.A != 0 {
			from = h.tree.Node(g.A).Span.End
		}
	} else if n := h.tree.ListLen(g.A); n > 0 {
		from = h.tree.Node(h.tree.ListAt(g.A, n-1)).Span.End
	}
	text := source.New("", h.tree.File.Text[from:to])
	toks, _ := syntax.Lex(text)
	for i, t := range toks {
		if text.Slice(t.Span) != "inout" {
			continue
		}
		// A comment behind the words stays where it is.
		end := t.Span.End
		if g.Flag&syntax.FlagVar != 0 {
			if toks[i+1].Kind != syntax.Var || strings.TrimLeft(h.tree.File.Text[from+end:from+toks[i+1].Span.Start], " \t") != "" {
				break
			}
			end = toks[i+1].Span.End
		}
		rest := h.tree.File.Text[from+end : to]
		return source.Span{Start: from + t.Span.Start, End: to - len(strings.TrimLeft(rest, " \t"))}
	}
	return source.Span{Start: to, End: to}
}

// apart returns the text of a group of parameters in which one name has another mode than the others. What stands
// between the names, as a comment, stays there: the type is written once more behind the name in front of the one
// name, and behind that one.
func (h *program) apart(group int32, name string, mode string) string {
	g, old := h.tree.Node(group), h.mode(group)
	typed := h.tree.Text(g.B)
	others := strings.TrimRight(h.tree.File.Slice(old), " \t") + " " + typed
	out, at, last := "", g.Span.Start, h.tree.ListLen(g.A)-1
	for k := 0; k <= last; k++ {
		own := h.tree.Node(h.tree.ListAt(g.A, k)).Span
		out += h.tree.File.Text[at:own.End]
		at = own.End
		switch {
		case k == last:
		case h.tree.File.Slice(own) == name:
			out += " " + mode + typed
		case h.tree.Text(h.tree.ListAt(g.A, k+1)) == name:
			out += " " + others
		}
	}
	if h.tree.Text(h.tree.ListAt(g.A, last)) == name {
		return out + h.tree.File.Text[at:old.Start] + mode + h.tree.File.Text[old.End:g.Span.End]
	}
	return out + h.tree.File.Text[at:g.Span.End]
}

// calls returns what removes the `&` in front of an argument in each call of a function. i is the place of the
// parameter, or -1 for the receiver, which has none. It reports false where the program could do something else: a
// value of a copied type is copied where the argument is written, and what is lent is found when the call is made. In
// `show(&n, next(&n))` the two are not the same, and in `show(&xs[i], 100/k)` two arguments may panic, of which the one
// that is read first does. In front of the argument no more than what is lent as well can come behind it.
func (h *program) calls(f check.Func, i int) ([]diag.Edit, bool) {
	out, seen := []diag.Edit{}, map[int]bool{}
	for n, node := range h.tree.Nodes {
		if node.Kind != syntax.NodeCall || n >= len(h.info.Calls) {
			continue
		}
		c := h.info.Calls[n]
		if c.Kind != check.CallFunc && c.Kind != check.CallMethod || h.info.Funcs[c.Func].Decl <= 0 || h.declared(h.info.Funcs[c.Func]) != h.declared(f) {
			continue
		}
		place := node.A
		if i >= 0 && i < h.tree.ListLen(node.B) {
			place = h.tree.ListAt(node.B, i)
		}
		if h.opens(place) {
			return out, false
		}
		lent := h.param(h.info.Funcs[c.Func], i).Type
		if open := h.info.Types.Under(lent) == types.KindInterface || h.info.Types.Mentions(lent); h.unsettled(int32(n), open) {
			return out, false
		}
		copied := h.mayBeCopied(lent)
		if i >= 0 && i < h.tree.ListLen(node.B) {
			// The parameter may be of an interface type, and what is lent for it a value of a copied one.
			copied = copied || h.mayBeCopied(h.info.TypeOf[h.tree.Node(h.tree.ListAt(node.B, i)).A])
		}
		if h.boxed && h.inLiteral(node.Span.Start) {
			return out, false
		}
		if copied {
			calm := !h.plain(place, true)
			if calm && i >= 0 && !h.ordered(node.A) {
				return out, false
			}
			for earlier := 0; earlier < i && calm; earlier++ {
				if !h.ordered(h.tree.ListAt(node.B, earlier)) {
					return out, false
				}
			}
			for later := i + 1; later < h.tree.ListLen(node.B); later++ {
				if !h.plain(h.tree.ListAt(node.B, later), calm) {
					return out, false
				}
			}
		}
		if i < 0 || i >= h.tree.ListLen(node.B) {
			continue
		}
		arg := h.tree.Node(h.tree.ListAt(node.B, i))
		if arg.Kind != syntax.NodeUnary || seen[arg.Span.Start] {
			continue
		}
		seen[arg.Span.Start] = true
		// A comment behind the `&` stays, and so does the line that ends there.
		behind := h.tree.File.Text[arg.Span.Start+1 : h.tree.Node(arg.A).Span.Start]
		out = append(out, diag.Edit{Span: source.Span{Start: arg.Span.Start, End: h.tree.Node(arg.A).Span.Start - len(strings.TrimLeft(behind, " \t"))}})
	}
	return out, true
}
