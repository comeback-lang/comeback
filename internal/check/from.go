package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the `from` clause. A function or method whose one result is
// a function value may end its signature with `from p`, where p is its receiver or one
// of its parameters: the function value that is returned borrows from p. So may a function
// literal, and a function type, whose parameter then has a name.
//
// The clause comes in two forms, by the mode of p. Where p is lent (the default mode,
// or `inout`), the function is a constructor: what it returns borrows p where it is,
// and the argument stays lent for as long as the result is used. Where p is given
// (`sink`) and is itself a function value, the function is an adapter: it takes the
// argument over, and its result borrows from whatever the argument borrowed from.
//
// The mark is part of the type of the function (types.Borrowing), so that a function
// with the clause is never taken for one without it.

// Source returns the parameter, or the receiver, that the result of a function borrows
// from, as its `from` clause says: the object, or 0 for a function without the clause.
// The type of the function is where that is kept, so an instance of a function with
// type parameters answers for its own parameters.
func (info *Info) Source(f Func) int32 {
	index, ok := info.Types.Borrows(f.Sig)
	switch {
	case !ok:
	case index < 0:
		return f.Recv
	case index < len(f.Params):
		return f.Params[index]
	}
	return 0
}

// receiverName is what a `from` clause calls the value that a method of an interface is called
// on, which has no name of its own there.
const receiverName = "receiver"

// receiverOf adds the object that stands for that value: one of any type, which is lent in the
// way that the interface lists the method.
func (c *checker) receiverOf(fi int32, spec syntax.Node) int32 {
	o := Object{Kind: ObjVar, Type: c.info.Types.Interface([]types.IMethod{}, []types.Type{}), Func: fi, Param: true, Name: receiverName, Ident: spec.A, Used: true, state: resolved}
	switch {
	case spec.Flag&syntax.FlagInout != 0:
		o.Mode, o.Whole = types.ModeInout, spec.Flag&syntax.FlagVar != 0
	case spec.Flag&syntax.FlagSink != 0:
		o.Mode = types.ModeSink
	}
	return c.add(o)
}

// lentValue returns the type of what a function of a type with a `from` clause lends: its
// result, without the error and without the optional that may hold nothing.
func (info *Info) lentValue(sig types.Type) types.Type {
	T := &info.Types
	held := T.At(T.Results(sig), 0)
	if T.Kind(held) == types.KindResult {
		held = T.Value(held)
	}
	if T.Lends(sig)&types.LendsMaybe != 0 && T.Under(held) == types.KindOptional {
		held = T.Elem(T.Underlying(held))
	}
	return held
}

// onlyClause reports whether two function types are the same in everything but what their
// `from` clauses say.
func (c *checker) onlyClause(a types.Type, b types.Type) bool {
	T := &c.info.Types
	return T.Kind(a) == types.KindFunc && T.Kind(b) == types.KindFunc && !T.SameLending(a, b) && T.Promising(T.Owning(T.Promising(a))) == T.Promising(T.Owning(T.Promising(b)))
}

// clauseAsked returns the parameter of a function literal without a clause that the type
// which is asked for there names in its own, or 0. The signature of f is known.
func (c *checker) clauseAsked(f Func) int32 {
	T := &c.info.Types
	if !f.Lit || f.Loop || f.Wanted == types.Invalid || f.Sig == types.Invalid {
		return 0
	}
	want := T.Underlying(f.Wanted)
	if !c.onlyClause(f.Sig, want) {
		return 0
	}
	if at, wanted := T.Borrows(want); wanted && at >= 0 && at < len(f.Params) {
		return f.Params[at]
	}
	return 0
}

// literalAt returns the function of the literal that is written at a node, or minus one.
func (c *checker) literalAt(node int32) int32 {
	for fi := len(c.info.Funcs) - 1; fi >= 0; fi-- {
		if f := c.info.Funcs[fi]; f.Lit && f.Decl == node {
			return int32(fi)
		}
	}
	return -1
}

// clausesApart adds, to a message on a function value of the wrong type, what the `from`
// clause has to do with it: where the two types are the same but for the clause. It returns
// true where the value is a literal whose clause was refused, which was told.
func (c *checker) clausesApart(d *diag.Diagnostic, node int32, target types.Type) bool {
	T := &c.info.Types
	found := c.info.TypeOf[c.strip(node)]
	if found == types.Invalid || target == types.Invalid {
		return false
	}
	named := target
	found, target = c.heldPair(found, target)
	a, b := T.Underlying(found), T.Underlying(target)
	if !c.onlyClause(a, b) {
		return false
	}
	literal := c.literalAt(c.strip(node))
	if literal >= 0 && c.info.Funcs[literal].Waits != 0 && c.tree.Node(c.tree.Node(c.info.Funcs[literal].Decl).B).E != 0 {
		return true
	}
	from, lends := T.Borrows(a)
	asked, wanted := T.Borrows(b)
	name, lit := c.text(node), c.tree.Node(c.strip(node)).Kind == syntax.NodeFuncLit
	either := a
	if wanted {
		either = b
	}
	held := c.info.lentValue(either)
	kinds := "a function with a `from` clause lends its caller a place of what it was passed, and the caller frees nothing. Without the clause a call gives a value that the caller owns"
	if T.Under(held) == types.KindFunc && T.Lends(either) == 0 || T.HoldsBorrow(held) {
		kinds = "what a function with a `from` clause returns borrows from what it was passed, which stays lent for as long as the caller uses the result. Without the clause what is returned borrows from nothing"
	}
	kinds += ". The two are called in different ways, so neither stands for the other"
	switch {
	case lends && !wanted:
		d.Notes = append(d.Notes, kinds)
		params, args, ok := c.passedOn(a)
		plain := T.Lends(a)&types.LendsMaybe == 0 && T.Kind(T.At(T.Results(a), 0)) != types.KindResult && T.Under(held) != types.KindFunc && !T.HoldsBorrow(held)
		if ok && !lit && plain && (T.IsCopy(held) || c.cloneable(held)) {
			call := name + "(" + args + ")"
			if !T.IsCopy(held) {
				call = "clone(" + call + ")"
			}
			d.Help = append(d.Help, "to give the caller a copy of what is lent, pass a function that makes one: `func("+params+") "+c.typeName(held)+" { return "+call+" }`")
		} else if lit {
			d.Help = append(d.Help, "for a function that returns a value of its own, remove the `from` clause of the literal, and return a value that the caller owns")
		}
	case !lends && wanted && lit:
		d.Notes = append(d.Notes, kinds)
		if literal >= 0 && asked >= 0 && asked < len(c.info.Funcs[literal].Params) {
			p := c.info.Funcs[literal].Params[asked]
			if o := c.info.Objects[p]; o.Name != "" && o.Name != "_" {
				d.Fixes = append(d.Fixes, c.clauseEdit(literal, p, T.Lends(b)&types.LendsSelf != 0, "end the signature of the literal with the clause, and return what borrows from `"+o.Name+"`")...)
				break
			}
		}
		d.Help = append(d.Help, "end the signature of the literal with a `from` clause that names its "+c.ordinalOf(asked)+", and return what borrows from that")
	case !lends && wanted:
		d.Notes = append(d.Notes, kinds)
		d.Help = append(d.Help, "write a function whose signature ends with a `from` clause that names its "+c.ordinalOf(asked)+", and that returns what borrows from there")
	case from != asked:
		d.Notes = append(d.Notes, "what this function returns borrows from its "+c.ordinalOf(from)+", and what is returned by a function of the type that is expected borrows from its "+c.ordinalOf(asked)+". A call keeps the argument lent that the clause names, and leaves the others free, so neither function stands for the other")
		d.Help = append(d.Help, "to use this function here, let the type that is expected name its "+c.ordinalOf(from)+" after `from`")
	default:
		d.Notes = append(d.Notes, "`from p` says for a view `p` that the result borrows what `p` does, and `from &p` that it may refer to what `p` itself holds: the variable that is passed then stays lent for as long as the result is used. Neither function stands for the other")
		d.Help = append(d.Help, pick(T.Lends(a)&types.LendsSelf != 0, "leave out the `&` in the clause of this function where what it returns refers to nothing that `p` itself holds; otherwise put it in the clause of the type that is expected", "let the clause of this function lend the parameter itself, as `from &p` does, or leave out the `&` in that of the type that is expected"))
	}
	c.clauseOnType(d, named, a, b)
	return false
}

// clauseOnType adds, to a message on a function with a clause that the expected type does not
// have, how the declaration of the type gets it.
func (c *checker) clauseOnType(d *diag.Diagnostic, named types.Type, found types.Type, target types.Type) {
	T := &c.info.Types
	if T.Kind(named) == types.KindOptional {
		named = T.Elem(named)
	}
	from, lends := T.Borrows(found)
	if _, wanted := T.Borrows(target); !lends || wanted || from < 0 {
		return
	}
	mark := pick(T.Lends(found)&types.LendsSelf != 0, "&", "")
	if T.Kind(named) != types.KindNamed || T.Origin(named) != types.Invalid || T.Decl(named) == 0 {
		d.Help = append(d.Help, "or end the function type that is expected with a `from` clause that names its "+c.ordinalOf(from)+": what a call returns is then lent there too")
		return
	}
	decl := T.Decl(named)
	n := c.tree.Node(decl)
	d.Related = append(d.Related, diag.Label{Span: c.span(n.A), Text: "`" + c.typeName(named) + "` is declared here, without a clause"})
	sig, name := c.tree.Node(c.tree.Node(n.B).B), ""
	if c.tree.Node(n.B).Kind == syntax.NodeFuncType {
		at := 0
		for i := 0; i < c.tree.ListLen(sig.A); i++ {
			names := c.tree.Node(c.tree.ListAt(sig.A, i)).A
			if k := c.tree.ListLen(names); k > 0 && from >= at && from < at+k {
				name = c.tree.Name(c.tree.ListAt(names, from-at))
			}
			at += max(c.tree.ListLen(names), 1)
		}
	}
	if name == "" || name == "_" {
		d.Help = append(d.Help, "or end the type `"+c.typeName(named)+"` with a `from` clause that names its "+c.ordinalOf(from)+": what a call returns is then lent there too")
		return
	}
	d.Help = append(d.Help, "or end the type `"+c.typeName(named)+"` with `from "+mark+name+"`: what a call returns is then lent there too")
}

// ordinalOf names a parameter of a function type by where it stands.
func (c *checker) ordinalOf(i int) string {
	if i < 0 {
		return "receiver"
	}
	if i < 3 {
		return []string{"first", "second", "third"}[i] + " parameter"
	}
	return "parameter " + strconv.Itoa(i+1)
}

// passedOn returns the parameters of a function literal that takes what a function type does,
// and the arguments with which it calls such a function. It is for messages, and leaves out
// types with more parameters than are read at a glance.
func (c *checker) passedOn(sig types.Type) (string, string, bool) {
	T := &c.info.Types
	n := T.Count(sig)
	if n > 3 || T.Variadic(sig) {
		return "", "", false
	}
	params, args := "", ""
	for i := 0; i < n; i++ {
		name := string(rune('p' + i))
		mark, amp := "", ""
		switch {
		case T.ParamWhole(sig, i):
			mark, amp = "inout var ", "&"
		case T.ParamMode(sig, i) == types.ModeInout:
			mark, amp = "inout ", "&"
		case T.ParamMode(sig, i) == types.ModeSink:
			mark = "sink "
		}
		if i > 0 {
			params, args = params+", ", args+", "
		}
		params += name + " " + mark + c.typeName(T.At(sig, i))
		args += amp + name
	}
	return params, args, true
}

// clauseSpan returns a `from` clause with the space before it: what a fix removes.
func (c *checker) clauseSpan(clause int32) source.Span {
	span := c.span(clause)
	text := c.tree.File.Text
	for span.Start > 0 && text[span.Start-1] == ' ' {
		span.Start--
	}
	return span
}

// signed names what has a signature, for a message about it: a function by its name, and a
// function type or a function literal, which has none, as what it is.
func (c *checker) signed(f Func) string {
	switch decl := c.tree.Node(f.Decl); {
	case f.Name != "":
		return "`" + f.Name + "`"
	case f.Lit || decl.Kind == syntax.NodeFuncLit:
		return "the function literal"
	}
	return "the function type"
}

// fromClause checks the `from` clause of the signature of function fi, which is not
// stored yet, and returns the parameter that the clause names: its place among the
// parameters, or -1 for the receiver. ok is false where the signature has no clause,
// and where the clause was refused: the function is then checked as one without it.
func (c *checker) fromClause(fi int32, f Func, results []types.Type) (int, bool) {
	T := &c.info.Types
	decl := c.tree.Node(f.Decl)
	sig := c.tree.Node(decl.B)
	if sig.E == 0 {
		return 0, false
	}
	clause := c.tree.Node(sig.E)
	whole := c.clauseSpan(sig.E)
	remove := diag.Fix{Span: whole, Replacement: "", Text: "remove the clause"}
	example := "`func (s Set) All() iter.Seq[int] from s`"
	listed := decl.Kind == syntax.NodeMethodSpec
	name := c.signed(f)
	first := c.tree.ListAt(clause.A, 0)
	if c.tree.ListLen(clause.A) > 1 {
		second := c.tree.ListAt(clause.A, 1)
		c.info.Funcs[fi].Waits = -1
		d := diag.Diagnostic{
			Code:    diag.FromSeveral,
			Message: "the result of " + name + " borrows from more than one parameter",
			Primary: diag.Label{Span: c.span(second), Text: "a second source"},
			Related: []diag.Label{{Span: c.span(first), Text: "the result borrows from `" + c.tree.Name(first) + "`"}},
			Notes:   []string{"`from` names the one parameter that the result borrows from: that argument stays lent for as long as the result is used, and every other parameter is the function's own to read while it runs"},
			Help:    []string{"what the returned function needs of another parameter, it must own: take that parameter with `sink`, or make a value of its own with `clone` before the function literal"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: clause.Span.Start + len("from"), End: clause.Span.End}, Replacement: " " + c.tree.Name(first), Text: "keep `" + c.tree.Name(first) + "` alone"}},
		}
		if len(results) == 1 && T.Under(results[0]) != types.KindFunc {
			d.Help = []string{"to choose between places of two parameters, return what tells them apart, as a `bool`, and let the caller choose", "where every `return` gives a place of the same one, name that one alone"}
			d.Fixes = []diag.Fix{}
		}
		c.report(d)
		return 0, false
	}
	// The parameter that is named.
	want := c.tree.Name(first)
	index, obj := 0, int32(0)
	known, named := []string{}, false
	if f.Recv != 0 {
		if o := c.info.Objects[f.Recv]; o.Name != "" && o.Name != "_" {
			named = true
			if c.canLend(f.Recv) {
				known = append(known, o.Name)
			}
			if o.Name == want {
				index, obj = -1, f.Recv
			}
		}
	}
	for i, p := range f.Params {
		if o := c.info.Objects[p]; o.Name != "" && o.Name != "_" {
			named = true
			if c.canLend(p) || o.Type == types.Invalid || len(results) != 1 || T.Under(results[0]) == types.KindFunc {
				known = append(known, o.Name)
			}
			if o.Name == want && obj == 0 {
				index, obj = i, p
			}
			if listed && o.Name == want && index < 0 {
				c.info.Funcs[fi].Waits = -1
				c.report(diag.Diagnostic{
					Code:    diag.Redeclared,
					Message: "`" + want + "` names two things in the signature of " + name,
					Primary: diag.Label{Span: c.span(o.Ident), Text: "a parameter is named `" + want + "` here"},
					Related: []diag.Label{{Span: c.span(first), Text: "in the clause it is the value that the method is called on"}},
					Notes:   []string{"a method of an interface has no name for the value that it is called on, and a `from` clause calls that value `" + receiverName + "`"},
					Help:    []string{"give the parameter another name"},
				})
				return 0, false
			}
		}
	}
	if obj == 0 || want == "_" {
		c.info.Funcs[fi].Waits = -1
		d := diag.Diagnostic{
			Code:    diag.FromNamesNothing,
			Message: "`from` names `" + want + "`, which is no parameter of " + name,
			Primary: diag.Label{Span: c.span(first), Text: "no parameter " + pick(decl.Kind == syntax.NodeFuncDecl, "and no receiver ", "") + "of " + name + " has this name"},
			Notes:   []string{"`from` names the parameter, or the receiver, that the result of the function borrows from"},
		}
		if listed {
			d.Primary.Text = "no parameter of " + name + " has this name"
			d.Notes = append(d.Notes, "a method of an interface has no name for the value that it is called on, and the clause calls that value `"+receiverName+"`")
		}
		result := false
		for _, r := range f.Results {
			if c.info.Objects[r].Name == want {
				d.Primary.Text = "`" + want + "` is a result of " + name + ", not a parameter"
				result = true
			}
		}
		unnamed := listed && len(f.Params) > 0
		for _, p := range f.Params {
			unnamed = unnamed && c.info.Objects[p].Name == ""
		}
		switch {
		case unnamed && want != "_" && c.tree.ListLen(sig.A) == 1:
			// `Pick([]Row) Row from rows`, in an interface.
			at := c.span(c.tree.ListAt(sig.A, 0)).Start
			d.Primary.Text = "the parameter of " + name + " is written without a name"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: want + " ", Text: "give the parameter this name"}}
		case unnamed && want != "_":
			d.Help = []string{"write each parameter of " + name + " with a name, and name after `from` the one that the result borrows from"}
		case len(known) == 0 && f.Recv != 0 && decl.D != 0 && c.tree.Node(decl.D).A == 0:
			d.Help = []string{"give the receiver a name, as in `(s " + c.text(c.tree.Node(decl.D).B) + ")`, and name it after `from`"}
		case len(known) == 0 && !named && want != "_" && c.tree.ListLen(sig.A) == 1:
			// The one parameter is written as a type alone, as in `func([]byte) Row from b`.
			at := c.span(c.tree.ListAt(sig.A, 0)).Start
			d.Primary.Text = "the parameter of " + name + " is written without a name"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: want + " ", Text: "give the parameter this name"}}
		case len(known) == 0:
			d.Help = []string{name + " has no parameter with a name: a result can borrow only from what the function is lent"}
			if !named && c.tree.ListLen(sig.A) > 0 {
				d.Help = []string{name + " has no parameter with a name: write each with one, and name after `from` the one that the result borrows from"}
			}
			if named {
				d.Help = []string{name + " has no parameter that a place could be lent of: each is copied, or given to the function"}
			}
			d.Fixes = []diag.Fix{remove}
		default:
			best, bestDistance := "", 0
			for _, k := range known {
				if dist := distance(want, k); best == "" || dist < bestDistance {
					best, bestDistance = k, dist
				}
			}
			switch {
			case result && len(known) == 1:
				// No edit is offered: a clause beside a result that has a name is
				// one that this version of cb does not compile yet.
				d.Help = []string{"name the parameter that the result borrows from, as in `from " + best + "`"}
			case result:
			case len(known) == 1 || bestDistance <= min(len(want)/3+1, 3):
				d.Fixes = []diag.Fix{{Span: c.span(first), Replacement: best, Text: "name `" + best + "`"}}
			}
			if len(known) > 1 {
				d.Help = []string{name + " has `" + strings.Join(known[:len(known)-1], "`, `") + "` and `" + known[len(known)-1] + "`"}
			}
		}
		c.report(d)
		return 0, false
	}
	c.info.Ref[first] = obj
	c.info.TypeOf[first] = c.info.Objects[obj].Type
	// The result: one value without a name.
	how := c.lending(sig, results)
	switch {
	case c.tree.ListLen(sig.B) == 0:
		d := diag.Diagnostic{
			Code:    diag.FromNothingToBorrow,
			Message: name + " returns nothing that could borrow from `" + want + "`",
			Primary: diag.Label{Span: clause.Span, Text: "`from` speaks of the result, and " + name + " has none"},
			Notes:   []string{"`from` says that what a function returns borrows from one of its parameters; a parameter that the function only reads or changes needs no clause"},
			Fixes:   []diag.Fix{remove},
		}
		if sig.C != 0 {
			d.Primary.Text = "`from` speaks of the result, and " + name + " returns nothing or an error"
			d.Notes = append(d.Notes, "an error is the caller's own, and borrows nothing")
		}
		c.report(d)
		return 0, false
	case len(results) != 1 || c.tree.ListLen(c.tree.Node(c.tree.ListAt(sig.B, 0)).A) > 0:
		c.info.Funcs[fi].Waits = obj
		c.notYet(clause.Span, "`from` clauses on several results, or on a result with a name,", c.oneResult(sig, results, want))
		return 0, false
	case results[0] == types.Invalid:
		return 0, false
	case (sig.C != 0 || f.Fails) && T.Under(results[0]) == types.KindFunc && how&^types.LendsSelf == 0:
		c.info.Funcs[fi].Waits = obj
		c.notYet(clause.Span, "`from` clauses on a function value that is returned by a function which can fail", []string{"this version of cb accepts the clause on a function that returns a function value and cannot fail, as in " + example})
		return 0, false
	case (sig.C != 0 || f.Fails) && how&types.LendsMaybe != 0:
		c.info.Funcs[fi].Waits = obj
		c.notYet(clause.Span, "`from` clauses on an optional that is returned by a function which can fail", []string{"let an error stand for the value that is missing, and declare the result without the `?`"})
		return 0, false
	case how&types.LendsMaybe != 0 && how&types.LendsWhole == 0 && T.Under(T.Elem(T.Underlying(results[0]))) == types.KindFunc:
		c.info.Funcs[fi].Waits = obj
		c.notYet(clause.Span, "`from` clauses on an optional of a function value", []string{"this version of cb accepts the clause on a result that is a function value, as in " + example})
		return 0, false
	}
	// lends is set for a result that is a place of the parameter, and no function value.
	lends := how&^types.LendsSelf != 0 || T.Under(results[0]) != types.KindFunc
	o := c.info.Objects[obj]
	if o.Type == types.Invalid {
		return 0, false
	}
	// The declaration of the parameter, and where a mode is written in it.
	declared, modeAt, typeAt := c.span(o.Ident), source.Span{}, 0
	if index < 0 && listed {
		declared = c.span(decl.A)
	} else if index < 0 {
		recv := c.tree.Node(decl.D)
		declared, typeAt = c.span(decl.D), c.span(recv.B).Start
		modeAt = c.wordBefore(c.span(recv.A).End, typeAt)
	} else if group, ok := c.paramGroup[o.Ident]; ok {
		g := c.tree.Node(group)
		declared, typeAt = c.span(group), c.span(g.B).Start
		if o.Mode != types.ModeDefault {
			modeAt = c.modeSpan(group)
		}
	}
	what := c.what(obj)
	isFunc := T.Under(o.Type) == types.KindFunc
	if on := c.clauseOnView(sig); on && !(isFunc && T.HoldsBorrow(results[0])) && (!T.HoldsBorrow(o.Type) && (o.Mode != types.ModeDefault || !c.plainValue(o.Type)) || o.Mode == types.ModeSink) {
		at := c.span(first)
		mark := source.Span{Start: at.Start - 1, End: at.Start}
		if text := c.tree.File.Text; at.Start < len(text) && text[at.Start] == '&' {
			mark = source.Span{Start: at.Start, End: at.Start + 1}
		}
		d := diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`&` in a `from` clause names a variable that holds a view, and `" + want + "` holds " + c.a(o.Type),
			Primary: diag.Label{Span: mark, Text: "`from " + want + "` lends all of it already"},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is declared here"}},
			Notes:   []string{"`from p` names what `p` borrows where `p` is a view, and `from &p` also what the view holds itself. A value that is no view is lent as a whole by its name alone"},
			Fixes:   []diag.Fix{{Span: mark, Replacement: "", Text: "remove the `&`"}},
		}
		if o.Mode == types.ModeSink {
			d.Message = "`&" + want + "` in the `from` clause names a variable of " + name + ", which is gone when the function returns"
			d.Primary.Text = "`" + want + "` is declared `sink`: it belongs to " + name
			d.Notes = []string{"a result borrows from what the caller still owns"}
			d.Help = []string{"to lend the caller what `" + want + "` holds itself, take it in the default mode, or with `inout`"}
			d.Fixes[0].Text = "for a result that refers to what `" + want + "` borrows, remove the `&`"
			if !T.HoldsBorrow(o.Type) {
				d.Help, d.Fixes = []string{"take `" + want + "` in the default mode, or with `inout`, and name it without the `&`: `from " + want + "`"}, []diag.Fix{}
			}
		}
		if listed && index < 0 {
			d.Message = "`&` in a `from` clause names a variable that holds a view, and `" + want + "` is none"
			d.Related = []diag.Label{}
			d.Notes = []string{"`from &p` is written for a view `p`: the result may then refer to what the view holds itself, beside what it borrows. An interface value never holds a view, and `from " + want + "` lends all that the value holds"}
			d.Help, d.Fixes = []string{}, []diag.Fix{{Span: mark, Replacement: "", Text: "remove the `&`"}}
		}
		c.report(d)
		return 0, false
	}
	if isFunc && T.HoldsBorrow(results[0]) {
		code := diag.FromLentFunction
		if o.Mode == types.ModeSink {
			code = diag.FromGiven
		}
		c.report(diag.Diagnostic{
			Code:    code,
			Message: "the result of " + name + " cannot refer to `" + want + "`, a function",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is " + pick(o.Mode == types.ModeSink, "given to "+name+", and is gone when it returns", "lent to "+name+" to be called, and to nothing else")},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is declared here"}},
			Notes:   []string{"a view that is returned refers to what the caller keeps in a variable: a value, or a part of one"},
			Help:    []string{"take the struct that holds the function as a parameter in the default mode, and let the view refer to its field"},
		})
		return 0, false
	}
	mayBeFunc := isFunc || (T.Under(o.Type) == types.KindOptional && T.Under(T.Elem(T.Underlying(o.Type))) == types.KindFunc)
	// A type parameter may stand for a function type. A result that is a place of such a
	// parameter calls nothing: it is the place that holds the function.
	open := !lends && T.IsParam(o.Type) && T.Core(o.Type) == types.Invalid && !T.IsCopy(o.Type)
	if o.Mode == types.ModeSink && T.HoldsBorrow(o.Type) && (T.HoldsBorrow(results[0]) || !lends) {
		// The function takes over what the view owns, if anything, and what it returns goes on
		// to borrow what the view borrowed.
		return index, true
	}
	switch {
	case lends && o.Mode == types.ModeSink && T.HoldsBorrow(o.Type):
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from `" + want + "`, which the function is given",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is declared `sink`: it belongs to " + name},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a function that takes a view over can hand out another view of what that one borrows; a place is lent only by a parameter that the caller still holds"},
			Help:    []string{"take `" + want + "` in the default mode, or with `inout`: `from " + want + "` then lends what the view borrows", "or return a view that has `" + c.typeName(results[0]) + "` for a field"},
		})
		return 0, false
	case o.Mode == types.ModeSink && listed && index < 0:
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from the value that it is called on, which it takes over",
			Primary: diag.Label{Span: c.span(first), Text: "this value is gone when the method returns"},
			Related: []diag.Label{{Span: c.wordOf(decl), Text: name + " is listed as `sink` here"}},
			Notes:   []string{"a result borrows from what the caller still owns; a method that is listed as `sink` is given the value, and nothing keeps it when the method is over"},
			Help:    []string{"to lend the caller a part of the value, list the method without `sink`, or as `inout` where the caller is to write through the result", "to give the caller a value of its own, remove the clause"},
		})
		return 0, false
	case lends && o.Mode == types.ModeSink:
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from `" + want + "`, which the function is given",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is declared `sink`: it belongs to " + name},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a result borrows from what the caller still owns; a value that the function was given is its own, and is gone when the function returns"},
			Help:    []string{"to lend the caller a part of `" + want + "`, take it in the default mode, or with `inout` where the caller is to write through the result", "to give the caller a part of `" + want + "`, remove the clause"},
		})
		return 0, false
	case lends && o.Mode == types.ModeDefault && c.plainValue(o.Type):
		c.report(diag.Diagnostic{
			Code:    diag.FromCopied,
			Message: "the result of " + name + " has nothing to borrow from `" + want + "`, which is copied",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` has the type `" + c.typeName(o.Type) + "`, which has no parts"},
			Related: []diag.Label{{Span: declared, Text: "the function gets a copy of its own here"}},
			Notes:   []string{"a number, a boolean, a string, a value of an enum and a raw pointer have no part that could be lent: the function returns a copy, and the caller's variable stays free"},
			Fixes:   c.clauseInstead(f, obj, c.span(first), remove, results[0]),
		})
		return 0, false
	case o.Mode == types.ModeSink && isFunc && index < 0:
		// An adapter that is a method: the function value it takes over is its
		// receiver, which a call does not follow yet.
		c.notYet(clause.Span, "`from` clauses that name a receiver which is given with `sink`", []string{"write the adapter as a function that takes the function value as a parameter, as in `func " + f.Name + "(" + want + " sink " + c.typeName(o.Type) + ") ... from " + want + "`"})
		return 0, false
	case o.Mode == types.ModeSink && !isFunc:
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from `" + want + "`, which the function is given",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is declared `sink`: it belongs to " + name},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a result borrows from what the caller still owns; a value that the function was given is its own, and the function value it returns may take the value along and own it"},
			Help:    []string{"`sink` with `from` is for a parameter that is itself a function value, as the sequence of an adapter is: the result then borrows from what that function value borrowed from"},
			Fixes:   []diag.Fix{remove},
		})
		return 0, false
	case o.Mode != types.ModeSink && (mayBeFunc || open):
		d := diag.Diagnostic{
			Code:    diag.FromLentFunction,
			Message: "the result of " + name + " cannot borrow `" + want + "`, a function value that is lent",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is lent to " + name + " to be called, and to nothing else"},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is lent here, as " + c.a(o.Type)}},
			Notes:   []string{"a function value that is lent is called by the one function it is lent to, while that function runs; a result that borrowed it would be a second way to call it, at a time when the caller may be calling it too"},
		}
		switch {
		case open:
			d.Message = "the result of " + name + " cannot borrow `" + want + "`, whose type may be a function type"
			d.Primary.Text = "`" + c.typeName(o.Type) + "` may stand for a function type, and a function value that is lent is only called"
			d.Related[0].Text = "the " + what + " is lent here"
			d.Help = []string{"give the type of `" + want + "` a shape that is no function, as in `[]" + c.typeName(o.Type) + "`, or take it with `sink` and let the result own it"}
		case index < 0:
			d.Help = []string{"write a function that takes the function value over with `sink`, as in `func " + f.Name + "(" + want + " sink " + c.typeName(o.Type) + ") ... from " + want + "`: its result then borrows from what that one borrowed from"}
		case modeAt.End > modeAt.Start:
			d.Fixes = []diag.Fix{{Span: modeAt, Replacement: "sink ", Text: "take `" + want + "` over: the result then borrows from what `" + want + "` borrowed from"}}
		case typeAt > 0:
			d.Fixes = []diag.Fix{{Span: source.Span{Start: typeAt, End: typeAt}, Replacement: "sink ", Text: "take `" + want + "` over: the result then borrows from what `" + want + "` borrowed from"}}
		}
		c.report(d)
		return 0, false
	case !lends && o.Mode == types.ModeDefault && T.IsCopy(o.Type) && !T.HoldsBorrow(o.Type):
		d := diag.Diagnostic{
			Code:    diag.FromCopied,
			Message: "the result of " + name + " has nothing to borrow from `" + want + "`, which is copied",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` has the type `" + c.typeName(o.Type) + "`, a copy type"},
			Related: []diag.Label{{Span: declared, Text: "the function gets a copy of its own here"}},
			Notes:   []string{"a value of a copy type is copied into the function, and the function value that is returned holds a copy too: nothing of the caller is borrowed, and the caller's variable stays free"},
			Fixes:   []diag.Fix{remove},
		}
		if T.Under(o.Type) == types.KindString {
			d.Notes = []string{"a string is a copy type: the function gets the string itself, and the function value that is returned keeps it; nothing of the caller is borrowed, and the caller's variable stays free"}
		}
		d.Notes = append(d.Notes, "this version of cb lets a result borrow a value of a copy type only where the parameter is `inout`, which lends the caller's variable itself")
		c.report(d)
		return 0, false
	}
	return index, true
}

// oneResult returns the help for a clause on several results, or on one with a name: how a
// function with one result says the same.
func (c *checker) oneResult(sig syntax.Node, results []types.Type, want string) []string {
	T := &c.info.Types
	if len(results) == 0 || results[0] == types.Invalid {
		return []string{"this version of cb accepts the clause on a function with one result that has no name"}
	}
	one := c.typeName(results[0])
	switch {
	case len(results) == 1:
		return []string{"this version of cb accepts the clause on a result without a name: `" + one + " from " + want + "`"}
	case len(results) == 2 && T.Under(results[0]) != types.KindOptional && sig.C == 0 && results[1] != types.Invalid && T.IsBoolean(results[1]):
		return []string{"to say whether there is one, declare one result that may be absent, and return `none` where there is nothing to lend: `" + one + "? from " + want + "`"}
	case len(results) == 2 && T.Under(results[0]) != types.KindOptional && sig.C == 0 && T.IsDynamic(results[1]) && c.typeName(results[1]) == "error":
		return []string{"a function that can fail says so with `!`, and returns the error in place of the result: `" + one + " ! error from " + want + "`"}
	}
	return []string{"this version of cb accepts the clause on a function with one result", "to lend several places at once, take a function that is given them, as in `use func(" + one + ", " + c.typeName(results[1]) + ")`, and call that"}
}

// canLend reports whether a parameter, or a receiver, is one that a function can lend its
// caller a place of.
func (c *checker) canLend(obj int32) bool {
	o := c.info.Objects[obj]
	return o.Name != "" && o.Name != "_" && o.Type != types.Invalid && o.Mode != types.ModeSink && (o.Mode != types.ModeDefault || !c.plainValue(o.Type))
}

// clauseInstead returns the edits for a clause that names a parameter which nothing can be
// lent of: the one other parameter that could be meant, or no clause at all, where the result
// is one that can be copied.
func (c *checker) clauseInstead(f Func, named int32, at source.Span, remove diag.Fix, result types.Type) []diag.Fix {
	all, found := []int32{}, int32(0)
	if f.Recv != 0 {
		all = append(all, f.Recv)
	}
	all = append(all, f.Params...)
	for _, p := range all {
		if p == named || !c.canLend(p) {
			continue
		}
		if found != 0 {
			return []diag.Fix{remove}
		}
		found = p
	}
	if found == 0 && c.info.Types.HoldsBorrow(result) {
		return []diag.Fix{} // a view that is returned borrows from something
	}
	if found == 0 {
		return []diag.Fix{remove}
	}
	name := c.info.Objects[found].Name
	fixes := []diag.Fix{{Span: at, Replacement: name, Text: "to lend the caller a place of `" + name + "`, name that"}}
	if c.info.Types.IsCopy(result) && !c.info.Types.HoldsBorrow(result) {
		fixes = append(fixes, remove)
	}
	return fixes
}

// plainValue reports whether a value of a type has no part that could be lent: a number, a
// boolean, a string, a member of a closed enum or a raw pointer.
func (c *checker) plainValue(t types.Type) bool {
	T := &c.info.Types
	return T.IsNumeric(t) || T.IsBoolean(t) || T.IsString(t) || T.IsRaw(t) || c.isEnum(t)
}

// wordOf returns where the mode of a method that an interface lists is written, or the name of
// one that is listed without a mode.
func (c *checker) wordOf(spec syntax.Node) source.Span {
	if at, name := spec.Span, c.span(spec.A); name.Start > at.Start {
		return source.Span{Start: at.Start, End: at.Start + len(strings.TrimSpace(c.tree.File.Text[at.Start:name.Start]))}
	}
	return c.span(spec.A)
}

// wordBefore returns where a mode is written between two offsets of a receiver, with
// the space after it, or an empty span when none is.
func (c *checker) wordBefore(from int, to int) source.Span {
	if from <= 0 || to <= from {
		return source.Span{}
	}
	text := c.tree.File.Text[from:to]
	for _, word := range []string{"inout var", "inout", "sink"} {
		if at := strings.Index(text, word); at >= 0 {
			return source.Span{Start: from + at, End: to}
		}
	}
	return source.Span{}
}

// declaredWithFrom returns where a function is declared with its `from` clause, for a
// message about a use that the clause rules out.
func (c *checker) declaredWithFrom(fi int32) []diag.Label {
	f := c.info.Funcs[fi]
	decl := c.declOf(fi)
	if f.Decl != 0 && c.tree.Node(f.Decl).Kind == syntax.NodeMethodSpec {
		decl = f.Decl
	}
	if decl == 0 {
		return []diag.Label{}
	}
	sig := c.tree.Node(c.tree.Node(decl).B)
	if sig.E == 0 {
		return []diag.Label{}
	}
	source := c.tree.Name(c.tree.ListAt(c.tree.Node(sig.E).A, 0))
	if c.listedOn(fi) {
		return []diag.Label{{Span: c.span(sig.E), Text: "what " + f.shown() + " returns borrows from the value that it is called on"}}
	}
	return []diag.Label{{Span: c.span(sig.E), Text: "what " + f.shown() + " returns borrows from `" + source + "`"}}
}

// listedOn reports whether a function is a method that an interface lists, and whose result
// borrows from the value that it is called on: that value has no declaration and no name.
func (c *checker) listedOn(fi int32) bool {
	f := c.info.Funcs[fi]
	return f.Abstract && !f.Value && f.Recv != 0 && c.info.Source(f) == f.Recv
}

// declOf returns the declaration of a function that is written with `func` and a name, or
// 0 for every other function. An instance has the declaration of its template, which is
// left out of the tree that the other passes read (see leaveOut), and has its parts all
// the same.
func (c *checker) declOf(fi int32) int32 {
	f := c.info.Funcs[fi]
	if of := f.Of; of != 0 {
		f = c.info.Funcs[of-1]
	}
	if f.Decl == 0 || f.Lit || (f.generic == 0 && c.tree.Node(f.Decl).Kind != syntax.NodeFuncDecl) {
		return 0
	}
	return f.Decl
}

// fromValue reports a method that is used as a value, where what it returns borrows from its
// receiver. The function value would hold the receiver, and no function type can say that a
// result borrows from what the value itself holds.
func (c *checker) fromValue(node int32, fi int32) {
	name := "`" + c.text(node) + "`"
	f := c.info.Funcs[fi]
	d := diag.Diagnostic{
		Code:    diag.FromNotAValue,
		Message: name + " returns what borrows from its receiver, and cannot be used as a value",
		Primary: diag.Label{Span: c.span(node), Text: name + " is not called here"},
		Related: c.declaredWithFrom(fi),
		Notes:   []string{"as a value the method would hold its receiver, and what it returns borrows from that. The type of a function value names a parameter after `from`, and never something that the value holds itself"},
	}
	if len(f.Params) == 0 {
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(node).End, End: c.span(node).End}, Replacement: "()", Text: pick(c.info.Lends(f) || c.info.Types.HoldsBorrow(c.info.Objects[f.Results[0]].Type), "call the method", "call the method: its result is the function value")}}
	} else {
		d.Help = []string{"call the method where its result is needed: `" + c.text(node) + "(...)`"}
	}
	if o := c.info.Objects[f.Recv]; f.Recv != 0 && o.Type != types.Invalid && !f.Abstract {
		// A literal that is passed what the method is called on.
		T := &c.info.Types
		on := pick(o.Name == "" || o.Name == "_", "x", o.Name)
		takes := on + " " + pick(o.Mode == types.ModeInout, "inout "+pick(o.Whole, "var ", ""), "") + c.typeName(c.info.TypeOf[c.tree.Node(c.strip(node)).A])
		results := strings.TrimPrefix(T.Listed("", T.Func([]types.Type{}, []types.Mode{}, []bool{}, false, T.Results(f.Sig))), "() ")
		clause := " from " + pick(T.Lends(f.Sig)&types.LendsSelf != 0, "&", "") + on
		if strings.HasPrefix(results, "func(") || strings.HasPrefix(results, "mutating func(") {
			results = "(" + results + ")"
		}
		literal := "func(" + takes + ") " + results + clause + " { return " + on + "." + f.Name + "() }"
		if len(f.Params) == 0 && c.info.TypeOf[c.tree.Node(c.strip(node)).A] != types.Invalid {
			d.Help = append(d.Help, "for a value that can be called again, pass what the result borrows from each time: `"+literal+"`")
		} else {
			d.Help = append(d.Help, "for a value that can be called again, write a function literal that takes what the method is called on as a parameter too, names it after `from`, and calls the method")
		}
	}
	c.report(d)
}

// ---- Function values that borrow

// lender is one value that a function value borrows from: what was passed for the
// parameter that a `from` clause names.
type lender struct {
	// root is the variable that the argument is a place of: the variable itself, a
	// field of it, an element, a window. 0 for a value that no place holds.
	root int32
	// arg is the argument as it is written at the call, and call the call. Both are 0
	// for the `sink` parameter of an adapter, inside the adapter: what it was given
	// with is not known there.
	arg  int32
	call int32
	// fn is the function that was called, plus one.
	fn int32
	// write is set where the argument is lent for writing.
	write bool
	// temp is set for a value that no place holds: it lives to the end of the
	// statement that makes it, or of the loop that ranges over the result.
	temp bool
	// gathered is set where the parameter is the `...` one: its values are put in a
	// slice that is made for the call.
	gathered bool
	// behind is set where the parameter is a view and the clause does not name the view
	// itself: the function value borrows what the view does, wherever the view is. The
	// ownership checker knows what that is, and this one does not.
	behind bool
	// as is the type that the argument is converted to for the call, where that makes
	// a value of its own: an interface value or an optional. Such a value is one that
	// no place holds, whatever the argument is.
	as types.Type
}

// carriedNote says where a function value that borrows may stand.
const carriedNote = "a function value that borrows is ranged over, called, passed for a function parameter or a receiver in the default mode, lent to one that is `inout` without `var`, held in a new local variable, or given to a function whose `from` clause takes it over. It is never stored in a field, an element, a package variable, an interface value or an optional, and never given away otherwise: it must not outlive what it borrows from"

// placeRoot returns the variable that the place written at node is rooted at. ok is
// false for everything that is no place of a variable: the result of a call, a
// literal, a constant.
func (c *checker) placeRoot(node int32) (int32, bool) {
	for {
		node = c.bare(node)
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice:
			if obj := c.lentAt(node); obj != 0 {
				return obj, true // what a field of a view borrows
			}
			node = n.A
		case syntax.NodeUnary:
			if op := c.tree.File.Slice(source.Span{Start: n.Span.Start, End: n.Span.Start + 1}); op != "*" && op != "&" {
				return 0, false
			}
			node = n.A
		case syntax.NodeIdent:
			obj := c.info.Ref[node]
			if obj == 0 || c.info.Objects[obj].Kind != ObjVar {
				return 0, false
			}
			return obj, true
		default:
			if obj := c.lentAt(node); obj != 0 {
				return obj, !c.info.Objects[obj].rootless
			}
			return 0, false
		}
	}
}

// theWindow returns the window that an argument written at node is, with `&` or without:
// a part of a slice, what a call lends of one, a variable that was declared from one, or a
// borrow of such a variable. 0 for the place of a slice. made is the expression that makes
// the window, or the window again where no single expression does.
func (c *checker) theWindow(node int32) (window, made int32) {
	return c.windowFrom(node, map[int32]bool{})
}

// windowFrom is theWindow for a borrow that others led to: seen has the variables on the way,
// each of which is asked once.
func (c *checker) windowFrom(node int32, seen map[int32]bool) (window, made int32) {
	node = c.bare(node)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary {
		node = c.bare(n.A)
	}
	switch c.tree.Node(node).Kind {
	case syntax.NodeSlice:
		return node, node
	case syntax.NodeIdent:
		obj := c.info.Ref[node]
		o := c.info.Objects[obj]
		own := o.Window && !o.Stands
		if !own && !o.Borrow || seen[obj] {
			return 0, 0
		}
		seen[obj] = true
		if o.From != 0 {
			if w, made := c.windowFrom(o.From, seen); w != 0 {
				return node, made
			}
		}
		for _, b := range c.binds {
			if b.borrow != obj || b.at == 0 {
				continue
			}
			if w, made := c.windowFrom(b.at, seen); w != 0 {
				return node, made
			}
		}
		if own {
			return node, node
		}
	default:
		if obj := c.lentAt(node); obj != 0 && c.info.Objects[obj].Window {
			return node, node
		}
	}
	return 0, 0
}

// windowHeld returns the window whose place a function value holds, for one of its lenders:
// `s[1:]` in `set(&s[1:])`, where the parameter is lent for writing. A window has a start and
// a length of its own, in the function that makes it. A slice that is lent for reading is held
// by its elements alone. 0 where the value holds no window.
func (c *checker) windowHeld(from lender) int32 {
	if !from.write || from.temp || from.arg == 0 {
		return 0
	}
	at, _ := c.theWindow(from.arg)
	return at
}

// lends says what the result of a call of function fi borrows from, where the function
// is declared with `from`: the argument of the parameter that the clause names, or,
// for an adapter, what that argument borrowed from. spread is set for a call that
// passes the results of another call on.
func (c *checker) lends(node int32, fi int32, args []operand, result *operand, spread bool) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	src := c.info.Source(f)
	if src == 0 || result.mode != modeValue || T.HoldsBorrow(result.typ) && !c.info.Lends(f) {
		return
	}
	n := c.tree.Node(node)
	o := c.info.Objects[src]
	found := lender{call: node, fn: fi + 1, write: o.Mode == types.ModeInout && !T.HoldsBorrow(o.Type), behind: T.HoldsBorrow(o.Type) && T.Lends(f.Sig)&types.LendsSelf == 0}
	switch {
	case src == f.Recv:
		if sel := c.tree.Node(c.strip(n.A)); sel.Kind == syntax.NodeSelector {
			found.arg = sel.A
		}
	default:
		index := 0
		for i, p := range f.Params {
			if p == src {
				index = i
			}
		}
		// The values for a `...` parameter are put in a slice that is made for the call, also
		// where there are none. A slice that is spread over it is passed as it is.
		found.gathered = T.Variadic(f.Sig) && index == len(f.Params)-1 && n.Flag&syntax.FlagVariadic == 0
		if index >= len(args) && !found.gathered {
			return
		}
		if o.Mode == types.ModeSink && !found.behind {
			// An adapter: the result has the loans of what was given, and is an
			// owner where an owner was given.
			if !spread && index < len(args) {
				result.lenders = args[index].lenders
			}
			return
		}
		if !spread && !found.gathered && index < c.tree.ListLen(n.B) {
			// A value of a declared type that is passed for the type it is declared
			// as is the same value: nothing is made for the call.
			if at := args[index]; at.mode != modeInvalid && (at.typ == o.Type || T.Underlying(at.typ) == T.Underlying(o.Type)) {
				found.arg = c.tree.ListAt(n.B, index)
				// A value that is made an interface value or an optional for the
				// call is a new value, which no variable holds: it may hold the
				// address of a place that ends with the function that converts.
				written := c.info.TypeOf[c.strip(found.arg)]
				if kind := T.Under(o.Type); written != types.Invalid && written != o.Type && (kind == types.KindInterface || kind == types.KindOptional) {
					found.temp, found.as = true, o.Type
				}
			}
		}
	}
	if found.as != types.Invalid {
		// Converted: see above.
	} else if found.arg != 0 {
		root, ok := c.placeRoot(found.arg)
		found.root, found.temp = root, !ok
	} else {
		found.arg, found.temp = node, true
		if src == f.Recv {
			found.arg = c.strip(n.A)
		} else if c.tree.ListLen(n.B) > 0 {
			found.arg = c.tree.ListAt(n.B, min(len(args), c.tree.ListLen(n.B))-1)
		}
	}
	result.lenders = []lender{found}
}

// borrowedFrom says in words that a function value borrows, and from what: "borrows
// from `s`". The parameter of an adapter, inside the adapter, may borrow: what it was
// given with is known to the caller alone.
func (c *checker) borrowedFrom(lenders []lender) string {
	names := []string{}
	for _, from := range lenders {
		switch {
		case from.call == 0:
			return "may borrow from values of the caller"
		case from.behind:
			names = append(names, "what `"+c.text(from.arg)+"` refers to")
		case from.temp:
			names = append(names, "a value that no variable holds")
		default:
			names = append(names, "`"+c.text(from.arg)+"`")
		}
	}
	return "borrows from " + list(names)
}

// lentBy returns the labels that say why the function value at node borrows: the
// clause of the function that made it, and the variable that holds it.
func (c *checker) lentBy(node int32, lenders []lender) []diag.Label {
	labels := []diag.Label{}
	if inner := c.bare(node); c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 {
		o := c.info.Objects[c.info.Ref[inner]]
		switch {
		case o.Ident == 0:
		case o.Param:
			labels = append(labels, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the parameter that the `from` clause names: it is given with whatever it borrows from"})
		case len(lenders) > 0 && lenders[0].call != 0:
			labels = append(labels, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` holds the result of `" + c.text(lenders[0].call) + "`"})
		}
	}
	for _, from := range lenders {
		if from.fn != 0 {
			labels = append(labels, c.declaredWithFrom(from.fn-1)...)
			break
		}
	}
	return labels
}

// covered reports whether the function that is being checked may return a function
// value that borrows from lenders: its own `from` clause names the parameter that
// every one of them is a place of, as it is written, or through a local borrow and what
// another call lends. A window of that parameter is none: it is gone when the function
// returns.
func (c *checker) covered(lenders []lender) bool {
	if c.fn < 0 {
		return false
	}
	src := c.info.Source(c.info.Funcs[c.fn])
	if src == 0 {
		return false
	}
	for _, from := range lenders {
		if from.behind {
			continue // the ownership checker holds it to the clause
		}
		if from.temp || c.windowHeld(from) != 0 {
			return false
		}
		if _, ok := c.startsAt(from.root, src); !ok {
			return false
		}
	}
	return true
}

// A valueLent is a function value that borrows, which a function with a clause returns.
type valueLent struct {
	node int32
	x    operand
	fn   int32
}

// valuesReturned asks once more, when every function has been checked, whether each of them
// borrows from the parameter that the clause names: see placesReturned.
func (c *checker) valuesReturned() {
	for _, r := range c.valuesLent {
		outer, fn := c.returning, c.fn
		c.fn = r.fn
		if !c.covered(r.x.lenders) {
			c.from(r.node)
			c.returning = c.strip(r.node)
			c.carriedKept(r.node, r.x)
		}
		c.returning, c.fn = outer, fn
	}
}

// carriedAt checks the use of a function value that borrows, written at node: a use
// that could let it outlive what it borrows from is reported, and x is made invalid.
// Every use that is not known to be safe is refused.
func (c *checker) carriedAt(node int32, x *operand, use uint8) {
	switch use {
	case useCalled, useLent, useGiven, useDropped:
		return
	case useHeld:
		for _, from := range x.lenders {
			if from.temp && !from.behind {
				c.temporaryHeld(node, from)
				x.mode = modeInvalid
				return
			}
		}
		return
	case useReturned:
		if c.covered(x.lenders) {
			c.valuesLent = append(c.valuesLent, valueLent{node: node, x: *x, fn: c.fn})
			return
		}
	}
	if c.selecting != 0 && c.selecting == c.strip(node) {
		// A selector that is not called. Where it names no method, the selector says
		// so itself.
		name := c.tree.Name(c.tree.Node(c.selectedAt).B)
		if sel := c.info.Types.LookupFrom(x.typ, name, c.at); sel.Kind != types.MethodSel {
			return
		}
	}
	if !(c.assignedHeld && c.assigning != 0 && c.assigning == c.strip(node)) {
		c.carriedKept(node, *x)
	}
	x.mode = modeInvalid
}

// lentToMethod checks the function value x, written at node, that a method is called
// on. It was read as lent for the call, which holds where the receiver of the method
// is in the default mode: the method calls it and keeps nothing of it. A receiver
// that is declared `inout` or `sink` may replace the value or take it over, so the
// value is then used as one that is stored, and what that breaks is reported. It
// reports whether the call may go on.
//
// mode is that of the receiver and fi the method: one that is declared, or one that an
// interface or a constraint lists, which a value of a type parameter is called with.
func (c *checker) lentToMethod(node int32, x *operand, mode types.Mode, whole bool, fi int32) bool {
	if mode == types.ModeDefault || (mode == types.ModeInout && !whole && c.info.Types.CalledUnder(x.typ)) {
		// An `inout` receiver of a function type without `var` is lent the value to
		// call it, and never replaces it.
		if mode == types.ModeInout && fi >= 0 && int(fi) < len(c.info.Funcs) {
			c.noteCalled(c.info.Funcs[fi].Recv, len(x.lenders) > 0, node, node)
		}
		return true
	}
	if len(x.lenders) > 0 {
		c.carriedToMethod(node, *x, mode, whole, fi)
		x.mode = modeInvalid
		return false
	}
	if c.info.Types.Under(x.typ) != types.KindFunc || x.mode != modeVar || x.root == 0 || x.reach != reachWhole {
		return true
	}
	switch o := c.info.Objects[x.root]; {
	case o.Lit != 0:
		c.escapeBy(o.Lit-1, node, false)
	case o.Bound != 0:
		c.unbind(x.root, node)
	}
	return true
}

// carriedToMethod reports a function value that borrows, written at node, as what a
// method with an `inout` or a `sink` receiver is called on.
func (c *checker) carriedToMethod(node int32, x operand, recv types.Mode, whole bool, fi int32) {
	f := c.info.Funcs[fi]
	text := "`" + c.text(node) + "`"
	what := c.borrowedFrom(x.lenders)
	mode, does := "`inout`", "may put another function value in its place"
	help := "a function with a parameter in the default mode may call what it is passed, also where the type is a `mutating func`: write `" + f.Name + "` as such a function, and pass " + text + " to it"
	if whole {
		mode = "`inout var`"
		help = "a method that calls its receiver and never replaces it needs no `var`: with the receiver declared `inout`, `" + f.Name + "` is called on " + text
	}
	if recv == types.ModeSink {
		mode, does = "`sink`", "takes it over, and may keep it for longer than what it borrows from is there"
		help = "a function takes such a value over only where its `from` clause names the parameter, and then returns what borrows as the value did; a function with a parameter in the default mode is lent it. Write `" + f.Name + "` as one of the two, and pass " + text + " to it"
	}
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: text + " " + what + ", and `" + f.Name + "` cannot be called on it: the method takes its receiver with " + mode,
		Primary: diag.Label{Span: c.span(node), Text: "this function value " + what},
		Related: c.lentBy(node, x.lenders),
		Notes:   []string{carriedNote},
		Help:    []string{help},
	}
	switch decl := f.Decl; {
	case c.declOf(fi) != 0 && c.tree.Node(c.declOf(fi)).D != 0:
		d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(c.tree.Node(c.declOf(fi)).D).B), Text: "`" + f.Name + "` takes its receiver with " + mode + ": it " + does})
	case decl != 0 && c.tree.Node(decl).Kind == syntax.NodeMethodSpec:
		// A method that an interface or a constraint lists.
		d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: "`" + f.Name + "` is listed as " + mode + ": the method " + does})
	}
	c.report(d)
}

// temporaryHeld reports a function value that borrows from a value that no place
// holds, and is the value of a new variable: the value is dropped at the end of the
// statement, and the variable would go on.
func (c *checker) temporaryHeld(node int32, from lender) {
	text := "`" + c.text(node) + "`"
	d := diag.Diagnostic{
		Code:    diag.BorrowOutlives,
		Message: text + " borrows from a value that no variable holds, and cannot be held in a variable",
		Primary: diag.Label{Span: c.span(from.arg), Text: "this value has no name: it is dropped when the statement ends"},
		Related: c.lentBy(node, []lender{from}),
		Notes:   []string{"a function value that borrows is used only while what it borrows from is there. A value that no variable holds lives to the end of the statement that makes it; where the result is ranged over, to the end of the loop"},
	}
	if from.as != types.Invalid {
		as := "`" + c.info.Types.String(from.as) + "`"
		d.Primary.Text = "`" + c.text(from.arg) + "` is made " + c.a(from.as) + " for the call: that value has no name, and is dropped when the statement ends"
		d.Help = []string{"hold the value in a variable of the type " + as + " first, and pass that variable"}
		c.report(d)
		return
	}
	if from.gathered {
		d.Primary.Text = "what is passed for a `...` parameter is a slice made for the call: it has no name, and is dropped when the statement ends"
		d.Help = []string{"put the values in a slice that has a name, and spread that over the parameter: the result then borrows from that slice"}
		c.report(d)
		return
	}
	if from.arg != 0 && c.strip(from.arg) != c.strip(node) {
		then := "pass that"
		if from.fn > 0 {
			if f := c.info.Funcs[from.fn-1]; f.Recv != 0 && c.info.Source(f) == f.Recv {
				then = "call the method on that"
			}
		}
		d.Help = []string{"give the value a name first, and " + then + ": `items := " + c.text(from.arg) + "`"}
	}
	c.report(d)
}

// carriedKept reports a function value that borrows where it is stored, given away,
// assigned, or returned from a function whose signature does not say that its result
// borrows.
func (c *checker) carriedKept(node int32, x operand) {
	T := &c.info.Types
	if c.returning != 0 && c.returning == c.strip(node) && len(x.lenders) == 1 && x.lenders[0].root != 0 && c.clauseTold(x.lenders[0].root, "returned") {
		return
	}
	text := "`" + c.text(node) + "`"
	what := c.borrowedFrom(x.lenders)
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: text + " " + what + ", and cannot be stored or given away",
		Primary: diag.Label{Span: c.span(node), Text: "this function value " + what},
		Related: c.lentBy(node, x.lenders),
		Notes:   []string{carriedNote},
		Help:    []string{"to keep the items, gather them into a slice of their own while what they are read from is there: `for v := range " + c.text(node) + " { items = append(items, v) }`"},
	}
	if x.typ == types.Invalid || !c.rangeable(T.Underlying(x.typ)) {
		// No sequence: a function value of another shape, which is called.
		d.Help = []string{"to keep what it computes, call it while what it borrows from is there, and keep the values that the calls return"}
	} else if over, view := c.enclose(node), c.viewYielded(x.typ); view != types.Invalid {
		// Its items are views, which are not kept after their turn either.
		d.Help = []string{"to keep the items, gather values that own their data while what they are read from is there: give `" + c.typeName(view) + "` a method that returns one, `Own` by convention, and write `for v := range " + over + " { items = append(items, v.Own()) }`"}
	} else if over != c.text(node) {
		d.Help = []string{"to keep the items, gather them into a slice of their own while what they are read from is there: `for v := range " + over + " { items = append(items, v) }`"}
	}
	inside := len(x.lenders) == 1 && x.lenders[0].call == 0
	if inside {
		// The parameter of an adapter, inside it.
		name := c.info.Objects[x.lenders[0].root].Name
		d.Help = []string{"`" + name + "` is ranged over, called, lent, or captured by the function literal that this function returns"}
	}
	switch {
	case c.borrowing != 0 && c.borrowing == c.strip(node):
		// `u := &next`: a second name for the value.
		d.Message = text + " " + what + ", and cannot be borrowed by a local variable"
		d.Notes = append(d.Notes, "a local borrow would be a second name for the function value, and this version of cb follows what such a value borrows from through the one variable that holds it")
		d.Help = []string{"use " + text + " itself where the borrow would be used: it is called, ranged over and lent under its own name"}
	case c.selecting != 0 && c.selecting == c.strip(node):
		// `h := next.Twice`: a method value, which would hold the function value.
		sel := "`" + c.text(c.selectedAt) + "`"
		d.Message = text + " " + what + ", and " + sel + " cannot be used as a value: a method is only called on it"
		d.Notes = append(d.Notes, "a method value holds what it was selected from, so "+sel+" would be a second holder of what "+text+" borrows; this version of cb follows what such a value borrows from through the one variable that holds it")
		d.Help = []string{"call the method where it is written, as in " + "`" + c.text(c.selectedAt) + "(...)`" + "; to call it elsewhere, pass " + text + " itself and call the method there"}
		name := c.tree.Name(c.tree.Node(c.selectedAt).B)
		if m := T.LookupFrom(x.typ, name, c.at).Method; m.Mode == types.ModeSink || m.Mode == types.ModeInout && m.Whole {
			// A method that is not called on such a value either.
			d.Message = text + " " + what + ", and " + sel + " cannot be used as a value"
			d.Help = []string{"`" + name + "` takes its receiver with " + pick(m.Mode == types.ModeSink, "`sink`", "`inout var`") + ", so it is not called on a function value that borrows either: a method with a receiver in the default mode, or one that is declared `inout` without `var`, is called on it"}
		}
	case c.varArg != 0 && c.varArg == c.strip(node):
		// `reset(&seq)`: lent to a parameter that takes the variable itself.
		p := c.info.Objects[c.varParam]
		d.Message = text + " " + what + ", and cannot be lent as the variable that holds it"
		d.Help = []string{}
		if c.info.Types.CalledUnder(p.Type) {
			d.Related = append(d.Related, diag.Label{Span: c.span(p.Ident), Text: "`" + p.Name + "` is declared `inout var`: the function may put another function value in its place"})
			d.Help = []string{"a function that calls the value and never replaces it needs no `var`: with the parameter declared `inout`, " + text + " is lent to it"}
		} else if p.Ident != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(p.Ident), Text: "`" + p.Name + "` is declared `inout` with a type parameter: that is the caller's variable, which the function may give another value"})
		}
	case c.deferredCall != 0 && c.deferredCall == c.strip(node):
		// `defer s.All()`: the call would be made when the function returns, and
		// what it returns dropped.
		d.Code = diag.UnusedValue
		d.Message = "the result of " + text + " would not be used: the call only makes a function value, and a deferred call drops what it returns"
		d.Primary.Text = "this makes a function value " + pick(inside, "and drops it", "that "+what+", and drops it")
		d.Notes = []string{}
		d.Help = []string{"remove the statement; to run the function value when the function returns, defer a function literal that ranges over it"}
	case c.assigning != 0 && c.assigning == c.strip(node):
		d.Message = text + " " + what + ", and cannot be assigned to a variable that exists"
		d.Notes = append(d.Notes, "a variable holds such a value from its declaration on, as in `seq := "+c.text(node)+"`, and is not assigned again: this version of cb follows one source for each variable")
		if !inside {
			d.Help = []string{"where the source differs from one way to another, write the loop in a function of its own and call that on each way, with the function value as its argument"}
		}
	case c.returning != 0 && c.returning == c.strip(node) && c.fn >= 0:
		// In the body of a loop over a function the `return` leaves the function
		// around the loop: its clause is the one that counts.
		fi := c.returnsFrom()
		if fi < 0 {
			fi = c.fn
		}
		f := c.info.Funcs[fi]
		src := c.info.Source(f)
		if c.inLoopBody() && src != 0 {
			within := true
			for _, from := range x.lenders {
				within = within && !from.temp && from.root == src && c.windowHeld(from) == 0
			}
			if within {
				c.notYet(c.span(node), "function values that borrow, returned from inside a loop over a function,", []string{"leave the loop first, as with `break`, and return the function value after the loop: a `return` outside such a loop returns what borrows from `" + c.info.Objects[src].Name + "`"})
				return
			}
		}
		d.Message = text + " " + what + ", and cannot be returned"
		switch {
		case c.windowReturned(&d, node, x, f):
		case src != 0:
			// The clause names another parameter, or a local stands between.
			name := "`" + c.info.Objects[src].Name + "`"
			d.Message = text + " " + what + ", and " + f.shown() + " may return only what borrows from " + name
			d.Related = append(d.Related, c.declaredWithFrom(fi)...)
			d.Notes = []string{"the `from` clause of a function names the one parameter that its result may borrow from, and the callers keep that argument lent while they use the result. What is returned may therefore borrow from places of " + name + " and from nothing else: every other parameter is lent only while the function runs, and a local variable is gone when it returns"}
			d.Help = []string{"what is returned may own a value where it cannot borrow one: return a function literal that reads a variable of this function, as one declared by `mine := clone(...)` before the literal"}
			if len(x.lenders) == 1 && x.lenders[0].as != types.Invalid {
				// The argument was converted for the call that made the value.
				from := x.lenders[0]
				as := "`" + c.info.Types.String(from.as) + "`"
				d.Related = append(d.Related, diag.Label{Span: c.span(from.arg), Text: "`" + c.text(from.arg) + "` is made " + c.a(from.as) + " for the call, and that value is gone when " + f.shown() + " returns"})
				d.Help = []string{"declare the parameter with the type " + as + ", so that the callers of " + f.shown() + " hold the value that is borrowed from"}
			}
			if len(x.lenders) == 1 && x.lenders[0].root != 0 {
				// A place of something else, reached through a borrow or a call.
				root := x.lenders[0].root
				if other, _ := c.startsAt(root, src); other != 0 && other != root && c.info.Objects[other].Ident != 0 {
					o := c.info.Objects[other]
					of := "`" + c.text(x.lenders[0].arg) + "` is a place of `" + o.Name + "`, "
					if o.Param && o.Mode != types.ModeSink {
						of += "which is not what the clause names"
					} else {
						of += "which belongs to " + f.shown() + " and is gone when the function returns"
					}
					d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: of})
				} else if o := c.info.Objects[root]; other == root && o.Ident != 0 && o.Func != -1 && c.behindRaw(x.lenders[0].arg) == 0 && (!o.Param || o.Mode == types.ModeSink) {
					d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` belongs to " + f.shown() + " and is gone when the function returns"})
				}
			}
		default:
			d.Notes = []string{"a function value that borrows must not outlive what it borrows from, so a function returns one only where its signature says so, with a `from` clause that names the parameter: its callers then keep the argument lent for as long as they use the result"}
			d.Help = []string{}
			root := int32(0)
			itself := false
			for i, from := range x.lenders {
				if i > 0 && from.root != root {
					root = 0
					break
				}
				root = from.root
				itself = itself || !from.behind
			}
			if fixes := c.clauseFix(fi, root, itself); root != 0 && len(fixes) > 0 {
				d.Fixes = fixes
			} else if root != 0 && c.info.Objects[root].Param && c.info.Objects[root].Mode == types.ModeDefault && T.IsCopy(c.info.Objects[root].Type) && !T.HoldsBorrow(c.info.Objects[root].Type) {
				d.Help = []string{"`" + c.info.Objects[root].Name + "` is copied when it is passed, so a `from` clause cannot name it: take it with `inout`, or return a function literal that holds a copy of its own"}
			} else {
				d.Help = []string{"where the function value reads a parameter of this function, end the signature with `from` and the name of that parameter; what it reads of a local variable, it cannot take along"}
			}
		}
		c.throughRaw(&d, x, src)
	}
	c.report(d)
}

// windowReturned gives the message d on a function value that function f returns its words
// where the value holds the place of a window that f makes of what it was lent, and reports
// whether it does.
func (c *checker) windowReturned(d *diag.Diagnostic, node int32, x operand, f Func) bool {
	if len(x.lenders) != 1 || x.lenders[0].call == 0 || c.windowHeld(x.lenders[0]) == 0 {
		return false
	}
	from := x.lenders[0]
	root := int32(0)
	for _, at := range c.reached(from.root) {
		if o := c.info.Objects[at]; at != 0 && (o.Param || !o.Borrow && !o.Window) {
			root = at
			break
		}
	}
	if o := c.info.Objects[root]; !o.Param || o.Mode == types.ModeSink {
		return false // a slice of the function itself, which is gone as a whole
	}
	at, made := c.theWindow(from.arg)
	window := "`" + c.text(at) + "`"
	callee := c.strip(c.tree.Node(from.call).A)
	if n := c.tree.Node(callee); n.Kind == syntax.NodeSelector {
		callee = n.B
	}
	d.Message = "`" + c.text(node) + "` borrows the window " + window + ", which is gone when `" + f.Name + "` returns"
	d.Primary.Text = "this function value refers to the window " + window
	d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: window + " is a window: `" + f.Name + "` holds its start and its length until it returns"})
	d.Notes = []string{"a function value that borrows a slice for writing refers to the place that has the slice, and not to the elements alone. The elements are the caller's, and stay; the window is a value of `" + f.Name + "`, and does not"}
	d.Help = []string{"return a function literal that makes the window each time it runs: it takes `" + c.text(made) + "` there, calls `" + c.text(callee) + "` with it, and uses the result"}
	return true
}

// viewYielded returns the view that a sequence gives its loops, or types.Invalid where its items
// are no views.
func (c *checker) viewYielded(seq types.Type) types.Type {
	T := &c.info.Types
	yield := T.Promising(T.Underlying(T.At(T.Underlying(seq), 0)))
	for i := range T.Count(yield) {
		if t := T.At(yield, i); t != types.Invalid && T.IsView(t) {
			return t
		}
	}
	return types.Invalid
}

// throughRaw gives the message d on a function value that is returned its words
// where the value borrows from a place behind a raw pointer: nothing says which
// variable such a place belongs to, so no `from` clause covers it. src is the
// parameter that the clause of the function names, or 0.
func (c *checker) throughRaw(d *diag.Diagnostic, x operand, src int32) {
	for _, from := range x.lenders {
		if from.arg == 0 {
			continue
		}
		ptr := c.behindRaw(from.arg)
		if ptr == 0 {
			continue
		}
		place, pointer := "`"+c.text(from.arg)+"`", "the raw pointer"
		if c.tree.Node(c.bare(ptr)).Kind == syntax.NodeIdent {
			pointer = "the raw pointer `" + c.text(ptr) + "`"
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(ptr), Text: "a raw pointer: what it refers to is not followed"})
		d.Fixes = []diag.Fix{}
		if src == 0 {
			d.Notes = append(d.Notes, "what a raw pointer refers to is not followed, so nothing says which variable "+place+" is a place of")
			d.Help = []string{"where " + place + " is a place of a parameter of this function, end the signature with `from` and the name of that parameter, and return a function literal that captures " + pointer + " and reaches through it inside `unsafe`; otherwise gather what is needed into a value of its own, and return that"}
			return
		}
		name := "`" + c.info.Objects[src].Name + "`"
		d.Notes = append(d.Notes, "what a raw pointer refers to is not followed: nothing says that "+place+" is a place of "+name+", so what borrows from it is not known to borrow from "+name)
		d.Help = []string{"return a function literal that captures " + pointer + " and reaches through it inside `unsafe`, where it ranges over or calls what this `return` has: a raw pointer is a copy that owns nothing, and the `from` clause keeps " + name + " lent for as long as the callers use the result. That the pointer refers into " + name + " is then yours to hold"}
		return
	}
}

// carriedAs reports a new variable that is declared with a type of its own from a
// function value that borrows: the value would be converted, and held by something
// that is not followed.
func (c *checker) carriedAs(node int32, x operand, declared types.Type, name string) {
	what := c.borrowedFrom(x.lenders)
	c.report(diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: "`" + c.text(node) + "` " + what + ", and cannot be held as " + c.a(declared),
		Primary: diag.Label{Span: c.span(node), Text: "this is " + c.a(x.typ) + " that " + what},
		Related: c.lentBy(node, x.lenders),
		Notes:   []string{carriedNote, "the variable that holds such a value has exactly its type"},
		Help:    []string{"declare the variable without a type: `" + name + " := " + c.text(node) + "`"},
	})
}

// carriedAssigned reports an assignment to a variable that holds a function value
// which borrows.
func (c *checker) carriedAssigned(node int32, obj int32) {
	o := c.info.Objects[obj]
	c.assignedHeld = true
	name := "`" + o.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: name + " holds a function value that " + c.borrowedFrom(o.Lenders) + ", and cannot be assigned again",
		Primary: diag.Label{Span: c.span(node), Text: name + " is assigned here"},
		Related: c.lentBy(node, o.Lenders),
		Notes:   []string{"a variable holds such a value from its declaration on, and is not assigned again: this version of cb follows one source for each variable, and a later one will accept an assignment where every way to it has the same source"},
		Help:    []string{"declare a new variable for the other value; where the source differs from one way to another, write the loop in a function of its own and call that on each way, with the function value as its argument"},
	}
	c.report(d)
}

// carriedCaptured reports a function literal that escapes and captures a variable
// which holds a function value that borrows.
func (c *checker) carriedCaptured(cap Capture, f Func, at int32, why diag.Label) {
	o := c.info.Objects[cap.Obj]
	name := "`" + o.Name + "`"
	related := []diag.Label{why}
	related = append(related, c.lentBy(cap.Node, o.Lenders)...)
	d := diag.Diagnostic{
		Code:    diag.CaptureEscapes,
		Message: "a function literal that escapes cannot capture " + name + ", which holds a function value that " + c.borrowedFrom(o.Lenders),
		Primary: diag.Label{Span: c.span(cap.Node), Text: name + " must not outlive what it borrows from"},
		Related: related,
		Notes:   []string{"a function value that is stored, returned or given away may be called after the function that made it has returned, so it owns everything it captured; a function value that borrows cannot be owned by it"},
	}
	switch {
	case o.Param:
		d.Help = []string{"only the function literal that this function returns takes " + name + " with it"}
	case len(o.Lenders) > 0 && o.Lenders[0].call != 0:
		d.Help = []string{"make the call in the literal, where " + name + " is used: `" + c.text(o.Lenders[0].call) + "`; a literal that a function with `from` returns may borrow the parameter of the clause there"}
	}
	c.report(d)
}

// keptBesides reports a second use of a function literal that a function with `from`
// returns: it borrows the parameter of the clause, so it is called, lent and returned,
// and nothing else, whichever use comes first.
func (c *checker) keptBesides(fi int32, at int32) {
	f := c.info.Funcs[fi]
	name := ""
	if f.Outer >= 0 {
		if src := c.info.Source(c.info.Funcs[f.Outer]); src != 0 {
			name = "`" + c.info.Objects[src].Name + "`"
		}
	}
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: "`" + c.text(at) + "` holds a function literal that borrows from " + name + ", and cannot be stored or given away",
		Primary: diag.Label{Span: c.span(at), Text: "this is more than a call or a `return` of the function value"},
		Notes:   []string{"the function literal is returned by a function with a `from` clause, so it borrows the parameter that the clause names and owns the rest. Inside the function it is called, lent and returned, and nothing else: a copy that is kept somewhere would outlive the argument"},
	}
	if f.EscapesAt != 0 && f.EscapesAt != at {
		d.Related = []diag.Label{{Span: c.span(f.EscapesAt), Text: "it is returned here, as a function value that borrows from " + name}}
	}
	c.report(d)
}

// takesClause reports whether function fi has a signature that a `from` clause can be added
// to: it has none, also none that was refused, and it is declared, or is a literal where
// nothing asks for a type.
func (c *checker) takesClause(fi int32) bool {
	f := c.info.Funcs[fi]
	if _, has := c.info.Types.Borrows(f.Sig); has || f.Waits != 0 {
		return false
	}
	return c.declOf(fi) != 0 || f.Lit && !f.Loop && f.Wanted == types.Invalid
}

// clauseFits reports whether function fi could have a `from` clause for the function value
// that it returns: it takes one, and has one result without a name.
func (c *checker) clauseFits(fi int32) bool {
	T := &c.info.Types
	if fi < 0 || !c.takesClause(fi) {
		return false
	}
	f := c.info.Funcs[fi]
	if f.Fails || len(f.Results) != 1 {
		return false
	}
	r := c.info.Objects[f.Results[0]]
	return r.Type != types.Invalid && T.Under(r.Type) == types.KindFunc && T.Kind(r.Type) != types.KindParam && (r.Name == "" || r.Name == "_")
}

// clauseMarked returns the fix that puts the `&` in the clause of function fi, which names
// its parameter obj, a view: what is returned may then refer to the view itself.
func (c *checker) clauseMarked(fi int32, obj int32) []diag.Fix {
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[fi].Decl).B)
	if c.declOf(fi) == 0 && !c.info.Funcs[fi].Lit || sig.E == 0 {
		return []diag.Fix{}
	}
	at, name := c.span(c.tree.ListAt(c.tree.Node(sig.E).A, 0)).Start, "`"+c.info.Objects[obj].Name+"`"
	return []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "lend " + name + " itself as well: the caller then keeps it where it is for as long as it uses the result"}}
}

// clauseFix returns the fix that ends the signature of function fi with a `from`
// clause for its parameter obj, where such a clause would be accepted. itself is set where
// the parameter is a view and what is returned refers to the view, and not only to what that
// borrows.
func (c *checker) clauseFix(fi int32, obj int32, itself bool) []diag.Fix {
	T := &c.info.Types
	none := []diag.Fix{}
	if obj == 0 || !c.clauseFits(fi) {
		return none
	}
	f := c.info.Funcs[fi]
	listed := obj == f.Recv
	for _, p := range f.Params {
		listed = listed || p == obj
	}
	o := c.info.Objects[obj]
	if !listed || o.Name == "" || o.Name == "_" || o.Mode == types.ModeSink || o.Type == types.Invalid {
		return none
	}
	if T.Under(o.Type) == types.KindFunc || T.Kind(o.Type) == types.KindParam || (o.Mode == types.ModeDefault && T.IsCopy(o.Type) && !T.HoldsBorrow(o.Type)) {
		return none
	}
	return c.clauseEdit(fi, obj, itself && T.HoldsBorrow(o.Type), "say in the signature that what "+f.shown()+" returns borrows from `"+o.Name+"`")
}

// clauseEdit returns the fix that ends the signature of function fi with a `from` clause
// for its parameter obj, with the text that says what it is for. With itself the clause lends
// the parameter as well, and not only what a view in it borrows: `from &p`.
func (c *checker) clauseEdit(fi int32, obj int32, itself bool, text string) []diag.Fix {
	return []diag.Fix{c.clauseAdded(c.info.Funcs[fi].Decl, pick(itself, "&", "")+c.info.Objects[obj].Name, text)}
}

// clauseAdded returns the change that ends the signature of a declaration, of a literal or of
// a method that an interface lists with a `from` clause for name.
func (c *checker) clauseAdded(decl int32, name string, text string) diag.Fix {
	sig := c.tree.Node(c.tree.Node(decl).B)
	end := sig.Span.End
	if c.tree.ListLen(sig.B) == 1 {
		// A clause after a function type that is written out would belong to that
		// type: parentheses end the type first.
		at := c.tree.Node(c.tree.ListAt(sig.B, 0)).B
		if typ := c.tree.Node(at); typ.Kind == syntax.NodeFuncType && typ.Span.End == end {
			return diag.Fix{Span: typ.Span, Replacement: "(" + c.tree.Text(at) + ") from " + name, Text: text}
		}
	}
	return diag.Fix{Span: source.Span{Start: end, End: end}, Replacement: " from " + name, Text: text}
}

// clauseFor returns the fix of clauseFix for a function literal that function fi
// returns, where the literal captures places of exactly one parameter that is lent.
func (c *checker) clauseFor(fi int32, captures []Capture) []diag.Fix {
	T := &c.info.Types
	found := int32(0)
	for _, cap := range captures {
		o := c.info.Objects[cap.Obj]
		if !o.Param || o.Mode == types.ModeSink || o.Func != fi {
			continue
		}
		if o.Mode == types.ModeDefault && cap.Type != types.Invalid && T.IsCopy(cap.Type) && !T.HoldsBorrow(cap.Type) {
			continue
		}
		if found != 0 && found != cap.Obj {
			return []diag.Fix{}
		}
		found = cap.Obj
	}
	// A view that is copied goes with the literal. One that is moved, or that stands for the
	// variable of the caller, stays where it is.
	o := c.info.Objects[found]
	return c.clauseFix(fi, found, found != 0 && (o.Mode == types.ModeInout || !T.IsCopy(o.Type)))
}
