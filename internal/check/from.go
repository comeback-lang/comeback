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

// A Named is what the `from` clause of a function names: a parameter, or the receiver, or a
// part of one (see types.Source).
type Named struct {
	Obj  int32
	Self bool
	Path []int32
	Only []int32
}

// SourceText writes what a clause names as a program does, without the `&` of one that names a
// view by its variable: "r", or "r.buf".
func (info *Info) SourceText(s Named) string {
	o := info.Objects[s.Obj]
	return o.Name + info.Types.PathText(o.Type, s.Path)
}

// Sources returns what the results of a function borrow from, as its `from` clause says, in the
// order of the parameters, or nothing for a function without the clause. The type of the
// function is where that is kept, so an instance of a function with type parameters answers
// for its own parameters.
func (info *Info) Sources(f Func) []Named {
	list := []Named{}
	for _, s := range info.Types.Sources(f.Sig) {
		switch {
		case s.At < 0:
			list = append(list, Named{Obj: f.Recv, Self: s.Self, Path: s.Path, Only: s.Only})
		case s.At < len(f.Params):
			list = append(list, Named{Obj: f.Params[s.At], Self: s.Self, Path: s.Path, Only: s.Only})
		}
	}
	return list
}

// Returning returns a function as its result i is seen: with the clause of that result alone,
// where each has its own.
func (info *Info) Returning(f Func, i int) Func {
	f.Sig = info.Types.ClauseOf(f.Sig, i)
	return f
}

// Source returns the first of them, or 0 for a function without the clause.
func (info *Info) Source(f Func) int32 {
	if list := info.Sources(f); len(list) > 0 {
		return list[0].Obj
	}
	return 0
}

// SourceVars returns the parameters, and the receiver, that the clause of a function names, each
// once, also where it names several fields of one.
func (info *Info) SourceVars(f Func) []int32 {
	list := []int32{}
	for _, s := range info.Sources(f) {
		if len(list) == 0 || list[len(list)-1] != s.Obj {
			list = append(list, s.Obj)
		}
	}
	return list
}

// Names reports whether the clause of a function names a parameter, or a part of it.
func (info *Info) Names(f Func, obj int32) bool {
	for _, s := range info.Sources(f) {
		if s.Obj == obj {
			return true
		}
	}
	return false
}

// NamesSelf reports whether the clause of a function names the variable obj, which holds a
// view, and not only what the view borrows: `from &p`.
func (info *Info) NamesSelf(f Func, obj int32) bool {
	for _, s := range info.Sources(f) {
		if s.Obj == obj && s.Self {
			return true
		}
	}
	return false
}

// lentOf names what the clause of a function names, for a message on what it returns: "`a`", or
// "`a` or `b`".
func (c *checker) lentOf(f Func) string {
	names := []string{}
	for _, s := range c.info.Sources(f) {
		names = append(names, "`"+c.info.SourceText(s)+"`")
	}
	return choice(names)
}

// clauseOf writes the clause that a function has as a program does: "from a", or
// "from (a, &b)".
func (c *checker) clauseOf(f Func) string {
	names := []string{}
	for _, s := range c.info.Sources(f) {
		names = append(names, pick(s.Self, "&", "")+c.info.SourceText(s))
	}
	return "from " + inList(names)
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

// lentValue returns the type of what a function of a type with a `from` clause lends as result
// i: the result, without the error and without the optional that may hold nothing.
func (info *Info) lentValue(sig types.Type, i int) types.Type {
	T := &info.Types
	held := T.DeclaredResults(sig)[i]
	if T.Lends(sig, i)&types.LendsMaybe != 0 && T.Under(held) == types.KindOptional {
		held = T.Elem(T.Underlying(held))
	}
	return held
}

// apartAt returns the first result that two function types with the same results lend in
// different ways, and how the two differ there.
func (c *checker) apartAt(a types.Type, b types.Type) (int, types.Lending) {
	T := &c.info.Types
	for i := range T.DeclaredResults(a) {
		if how := T.Lends(a, i) ^ T.Lends(b, i); how != 0 {
			return i, how
		}
	}
	return 0, 0
}

// eachApart returns the first result of which two function types say different things, where one of
// the two has a clause for each result, or -1.
func (c *checker) eachApart(a types.Type, b types.Type) int {
	T := &c.info.Types
	if !T.ClauseEach(a) && !T.ClauseEach(b) {
		return -1
	}
	for i := range T.DeclaredResults(a) {
		if !types.EqualSources(T.SourcesAt(a, i), T.SourcesAt(b, i)) {
			return i
		}
	}
	return -1
}

// placeApart returns what tells two function types apart of which one lends result i of
// several as a place, and the other returns a value there, and what to do about it. mine and
// other name the two in the text.
func (c *checker) placeApart(a types.Type, b types.Type, i int, mine string, other string) (string, string) {
	T := &c.info.Types
	held := c.info.lentValue(a, i)
	text := "`" + c.typeName(held) + "`"
	if T.IsCopy(held) {
		return "of several results, one that is declared with a type parameter is lent as a place, for every type, and one that is declared as " + text + " is a value, since " + c.a(held) + " is copied: the two are written alike, and are two types",
			pick(T.Lends(a, i)&types.LendsPlace != 0, "a function that is declared for "+text+" itself, without a type parameter, returns a value there", "a function that declares its "+ordinalResult(i)+" with a type parameter lends a place there")
	}
	lender := b
	if T.Lends(a, i)&types.LendsPlace != 0 {
		mine, other, lender = other, mine, a
	}
	return other + " lends the caller its " + ordinalResult(i) + ", the " + text + ", as a place of what the clause names, and " + mine + " gives the caller one to own: among several results of a function without a clause, only the views borrow",
		"where the caller is to own the " + text + ", the clause belongs behind the view there, and not behind the results: `" + c.clauseAtViews(lender) + "`"
}

// clauseAtViews writes the results of a function type whose clause speaks of all of them, with the
// clause behind each view, and none behind a value that the caller then comes to own.
func (c *checker) clauseAtViews(sig types.Type) string {
	T := &c.info.Types
	text, parts := c.typeName(sig), []string{}
	clause := ""
	if at := strings.LastIndex(text, " from "); at >= 0 {
		clause = text[at:]
	}
	for _, r := range T.DeclaredResults(sig) {
		parts = append(parts, c.typeName(r)+pick(T.HoldsBorrow(r), clause, ""))
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// ordinalResult names a result by its place in the signature.
func ordinalResult(i int) string {
	if i < 3 {
		return []string{"first", "second", "third"}[i] + " result"
	}
	return "result " + strconv.Itoa(i+1)
}

// onlyClause reports whether two function types are the same in everything but what their
// `from` clauses say.
func (c *checker) onlyClause(a types.Type, b types.Type) bool {
	T := &c.info.Types
	return T.Kind(a) == types.KindFunc && T.Kind(b) == types.KindFunc && !T.SameLending(a, b) && T.Promising(T.Owning(T.Promising(a))) == T.Promising(T.Owning(T.Promising(b)))
}

// clauseAsked returns the parameter of a function literal without a clause that the type
// which is asked for there names in its own, or -1 where that names several, or 0. The
// signature of f is known.
func (c *checker) clauseAsked(f Func) int32 {
	T := &c.info.Types
	if !f.Lit || f.Loop || f.Wanted == types.Invalid || f.Sig == types.Invalid {
		return 0
	}
	want := T.Underlying(f.Wanted)
	if !c.onlyClause(f.Sig, want) {
		return 0
	}
	switch list := T.Sources(want); {
	case len(list) > 1:
		return -1
	case len(list) == 1 && list[0].At >= 0 && list[0].At < len(f.Params):
		return f.Params[list[0].At]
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
	if literal >= 0 && c.info.Funcs[literal].Waits != 0 && c.hasClause(c.tree.Node(c.tree.Node(c.info.Funcs[literal].Decl).B)) {
		return true
	}
	mine, other := T.Sources(a), T.Sources(b)
	lends, wanted := len(mine) > 0, len(other) > 0
	name, lit := c.text(node), c.tree.Node(c.strip(node)).Kind == syntax.NodeFuncLit
	either := a
	if wanted {
		either = b
	}
	held, one := c.info.lentValue(either, 0), len(T.DeclaredResults(a)) == 1
	kinds := "a function with a `from` clause lends its caller a place of what it was passed, and the caller frees nothing. Without the clause a call gives a value that the caller owns"
	if T.Under(held) == types.KindFunc && T.Lends(either, 0) == 0 && !T.SelfNamed(either) || T.HoldsBorrow(held) {
		kinds = "what a function with a `from` clause returns borrows from what it was passed, which stays lent for as long as the caller uses the result. Without the clause what is returned borrows from nothing"
	}
	kinds += ". The two are called in different ways, so neither stands for the other"
	if i := c.eachApart(a, b); i >= 0 {
		// The clauses stand behind the results, in one of the two types or in both.
		nth := "result " + strconv.Itoa(i+1)
		borrows := func(sig types.Type) string {
			if own := T.ClauseOf(sig, i); T.Borrows(own) {
				return "borrows from its " + c.ordinalsOf(own)
			}
			return "is a value of the caller's own"
		}
		d.Notes = append(d.Notes, nth+" of this function "+borrows(a)+", and "+nth+" of a function of the type that is expected "+borrows(b)+". A call keeps lent, for as long as a result is used, what the clause of that result names: so neither function stands for the other")
		d.Help = append(d.Help, "let the two say the same of "+nth+", with a clause behind it or without one")
		return false
	}
	switch {
	case lends && !wanted:
		d.Notes = append(d.Notes, kinds)
		params, args, ok := c.passedOn(a)
		plain := one && T.Lends(a, 0)&types.LendsMaybe == 0 && T.Kind(T.At(T.Results(a), 0)) != types.KindResult && T.Under(held) != types.KindFunc && !T.HoldsBorrow(held)
		if ok && !lit && plain && (T.IsCopy(held) || c.cloneable(held)) {
			call := name + "(" + args + ")"
			if !T.IsCopy(held) {
				call = "clone(" + call + ")"
			}
			d.Help = append(d.Help, "to give the caller a copy of what is lent, pass a function that makes one: `func("+params+") "+c.typeName(held)+" { return "+call+" }`")
		} else if !lit && !one {
			d.Help = append(d.Help, "to give the caller values to own, pass a function literal that calls `"+name+"`, and returns a `clone` of what is lent")
		} else if lit {
			d.Help = append(d.Help, "for a function that returns a value of its own, remove the `from` clause of the literal, and return a value that the caller owns")
		}
	case !lends && wanted && lit:
		d.Notes = append(d.Notes, kinds)
		if literal >= 0 {
			names, called := []string{}, []string{}
			for _, s := range other {
				if params := c.info.Funcs[literal].Params; s.At >= 0 && s.At < len(params) {
					if o := c.info.Objects[params[s.At]]; o.Name != "" && o.Name != "_" {
						name := o.Name + T.PathText(o.Type, s.Path)
						names = append(names, pick(s.Self, "&", "")+name)
						called = append(called, "`"+name+"`")
					}
				}
			}
			if len(names) == len(other) {
				d.Fixes = append(d.Fixes, c.clauseAdded(c.info.Funcs[literal].Decl, inList(names), "end the signature of the literal with the clause, and return what borrows from "+choice(called)))
				break
			}
		}
		d.Help = append(d.Help, "end the signature of the literal with a `from` clause that names its "+c.ordinalsOf(b)+", and return what borrows from there")
	case !lends && wanted:
		d.Notes = append(d.Notes, kinds)
		d.Help = append(d.Help, "write a function whose signature ends with a `from` clause that names its "+c.ordinalsOf(b)+", and that returns what borrows from there")
	case c.ordinalsOf(a) != c.ordinalsOf(b):
		d.Notes = append(d.Notes, "what this function returns borrows from its "+c.ordinalsOf(a)+", and what is returned by a function of the type that is expected borrows from its "+c.ordinalsOf(b)+". A call keeps lent what the clause names, and leaves the other arguments free, so neither function stands for the other")
		d.Help = append(d.Help, "to use this function here, let the type that is expected name its "+c.ordinalsOf(a)+" after `from`")
	case T.SameSources(a, b):
		if i, how := c.apartAt(a, b); how&types.LendsPlace != 0 {
			note, help := c.placeApart(a, b, i, "this function", "a function of the type that is expected")
			d.Notes = append(d.Notes, note)
			d.Help = append(d.Help, help)
		}
	default:
		d.Notes = append(d.Notes, "`from p` says for a view `p` that the result borrows what `p` does, and `from &p` that it may refer to what `p` itself holds: the variable that is passed then stays lent for as long as the result is used. Neither function stands for the other")
		d.Help = append(d.Help, pick(T.SelfNamed(a), "leave out the `&` in the clause of this function where what it returns refers to nothing that `p` itself holds; otherwise put it in the clause of the type that is expected", "let the clause of this function lend the parameter itself, as `from &p` does, or leave out the `&` in that of the type that is expected"))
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
	sources := T.Sources(found)
	if len(sources) == 0 || T.Borrows(target) || sources[0].At < 0 {
		return
	}
	which := c.ordinalsOf(found)
	if T.Kind(named) != types.KindNamed || T.Origin(named) != types.Invalid || T.Decl(named) == 0 {
		d.Help = append(d.Help, "or end the function type that is expected with a `from` clause that names its "+which+": what a call returns is then lent there too")
		return
	}
	decl := T.Decl(named)
	n := c.tree.Node(decl)
	d.Related = append(d.Related, diag.Label{Span: c.span(n.A), Text: "`" + c.typeName(named) + "` is declared here, without a clause"})
	sig, written := c.tree.Node(c.tree.Node(n.B).B), []string{}
	if c.tree.Node(n.B).Kind == syntax.NodeFuncType {
		at := 0
		for i := 0; i < c.tree.ListLen(sig.A); i++ {
			names := c.tree.Node(c.tree.ListAt(sig.A, i)).A
			for _, s := range sources {
				if k := c.tree.ListLen(names); k > 0 && s.At >= at && s.At < at+k {
					if name := c.tree.Name(c.tree.ListAt(names, s.At-at)); name != "_" {
						written = append(written, pick(s.Self, "&", "")+name+T.PathText(T.At(found, s.At), s.Path))
					}
				}
			}
			at += max(c.tree.ListLen(names), 1)
		}
	}
	if len(written) < len(sources) {
		d.Help = append(d.Help, "or end the type `"+c.typeName(named)+"` with a `from` clause that names its "+which+": what a call returns is then lent there too")
		return
	}
	d.Help = append(d.Help, "or end the type `"+c.typeName(named)+"` with `from "+inList(written)+"`: what a call returns is then lent there too")
}

// inList writes names as they stand behind `from`.
func inList(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return "(" + strings.Join(names, ", ") + ")"
}

// ordinalsOf names what the clause of a function type names by where it stands: "second
// parameter", "first and second parameters", or "first parameter's field `buf`".
func (c *checker) ordinalsOf(sig types.Type) string {
	T := &c.info.Types
	names, short := []string{}, true
	for _, s := range T.Sources(sig) {
		text := c.ordinalOf(s.At)
		if len(s.Path) > 0 && s.At >= 0 {
			text += "'s field `" + strings.TrimPrefix(T.PathText(T.At(sig, s.At), s.Path), ".") + "`"
		}
		names = append(names, text)
		short = short && s.At >= 0 && s.At < 3 && len(s.Path) == 0
	}
	if len(names) > 1 && short {
		for i, name := range names {
			names[i] = strings.TrimSuffix(name, " parameter")
		}
		return list(names) + " parameters"
	}
	return list(names)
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

// A clauseName is a name of a `from` clause that is being checked: the parameter, or the
// receiver, that it names, and where that stands among the parameters, or -1.
type clauseName struct {
	node  int32
	obj   int32
	index int
	self  bool       // `&p`: the variable that holds a view, and not only what the view borrows
	path  []int32    // the fields that lead to a part of the parameter, as in `p.buf`
	typ   types.Type // the type of the part, or of the parameter
}

// clauseBase returns the name of the parameter in what a clause names: `r` of `r.buf`.
func (c *checker) clauseBase(name int32) int32 {
	for c.tree.Node(name).Kind == syntax.NodeSelector {
		name = c.tree.Node(name).A
	}
	return name
}

// clauseText writes what a clause names as a program does: `r`, `r.buf` or `&v`.
func (c *checker) clauseText(name int32) string {
	text := c.tree.Name(c.clauseBase(name))
	fields := ""
	for at := name; c.tree.Node(at).Kind == syntax.NodeSelector; at = c.tree.Node(at).A {
		fields = "." + c.tree.Name(c.tree.Node(at).B) + fields
	}
	return pick(c.tree.Node(name).Flag&syntax.FlagView != 0, "&", "") + text + fields
}

// fromClause checks the `from` clause of the signature of function fi, which is not
// stored yet, and returns what the clause names: its place among the parameters, or -1 for
// the receiver (see types.Source). ok is false where the signature has no clause,
// and where the clause was refused: the function is then checked as one without it.
func (c *checker) fromClause(fi int32, f Func, results []types.Type) ([]types.Source, bool) {
	sig := c.tree.Node(c.tree.Node(f.Decl).B)
	if sig.E != 0 {
		return c.clauseSources(fi, f, results, sig.E, -1)
	}
	if !c.hasClause(sig) {
		return []types.Source{}, false
	}
	if c.eachNamed(fi, sig, results) {
		return []types.Source{}, false
	}
	sources, good := []types.Source{}, true
	for i, clause := range c.clausesEach(sig) {
		if clause == 0 {
			good = c.ownBesideClause(fi, f, results, i) && good
			continue
		}
		list, ok := c.clauseSources(fi, f, results, clause, i)
		for _, s := range list {
			s.Only = []int32{int32(i)}
			sources = append(sources, s)
		}
		good = good && ok
	}
	if !good {
		// What the body returns is not held against a signature that was refused.
		c.info.Funcs[fi].Waits = -1
		return []types.Source{}, false
	}
	return sources, true
}

// hasClause reports whether a signature has a `from` clause: one behind its results, or one
// behind a result.
func (c *checker) hasClause(sig syntax.Node) bool {
	if sig.E != 0 {
		return true
	}
	for i := 0; i < c.tree.ListLen(sig.B); i++ {
		if c.tree.Node(c.tree.ListAt(sig.B, i)).C != 0 {
			return true
		}
	}
	return false
}

// clausesEach returns the clause of each result of a signature, or 0 for one without a clause of
// its own.
func (c *checker) clausesEach(sig syntax.Node) []int32 {
	out := []int32{}
	for i := 0; i < c.tree.ListLen(sig.B); i++ {
		group := c.tree.Node(c.tree.ListAt(sig.B, i))
		out = append(out, group.C)
		for k := 1; k < c.tree.ListLen(group.A); k++ {
			out = append(out, group.C)
		}
	}
	return out
}

// clauseOver returns the clause that speaks of result i of a signature: its own, or the one that
// stands behind the results. It is 0 for a result that no clause speaks of.
func (c *checker) clauseOver(sig syntax.Node, i int) int32 {
	if sig.E != 0 {
		return sig.E
	}
	if list := c.clausesEach(sig); i >= 0 && i < len(list) {
		return list[i]
	}
	return 0
}

// ownClauses reports whether results of a signature have clauses of their own, and result i has none.
func (c *checker) ownClauses(sig syntax.Node, i int) bool {
	return sig.E == 0 && c.hasClause(sig) && c.clauseOver(sig, i) == 0
}

// clausesBehind returns the edit that writes a clause behind each result of a signature, and takes
// away one that stands behind all of them. from has what each clause names, and nothing for a
// result that gets none. The results have no names.
func (c *checker) clausesBehind(sig syntax.Node, from []string, text string) diag.Fix {
	written := c.tree.File.Text
	start, at, out := 0, 0, ""
	for i, names := range from {
		if names == "" {
			continue
		}
		end := c.span(c.tree.Node(c.tree.ListAt(sig.B, i)).B).End
		if at == 0 {
			start = end
		} else {
			out += written[at:end]
		}
		out += " from " + names
		at = end
	}
	if sig.E != 0 {
		whole := c.clauseSpan(sig.E)
		out += written[at:whole.Start]
		at = whole.End
	}
	return diag.Fix{Span: source.Span{Start: start, End: at}, Replacement: out, Text: text}
}

// resultsWith writes the results of a signature with a clause behind each, as clausesBehind does.
func (c *checker) resultsWith(sig syntax.Node, from []string) string {
	parts := []string{}
	for i, names := range from {
		parts = append(parts, c.tree.Text(c.tree.Node(c.tree.ListAt(sig.B, i)).B)+pick(names != "", " from "+names, ""))
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// ownAmong returns what the clauses behind the results of function f would name, where its one
// clause speaks of all of them and result nth is to be a value of the caller's own. It returns
// nothing where no result would be left that borrows, or where the results have names.
func (c *checker) ownAmong(f Func, nth int) []string {
	T := &c.info.Types
	sig := c.tree.Node(c.tree.Node(f.Decl).B)
	from, some := []string{}, false
	if sig.E == 0 || len(f.Results) < 2 || c.tree.ListLen(sig.B) != len(f.Results) {
		return from
	}
	for i, r := range f.Results {
		o := c.info.Objects[r]
		if o.Name != "" {
			return []string{}
		}
		lent := i != nth && o.Type != types.Invalid && (T.HoldsBorrow(o.Type) || !T.IsCopy(o.Type))
		from = append(from, pick(lent, c.clauseList(sig.E, -1), ""))
		some = some || lent
	}
	if !some {
		return []string{}
	}
	return from
}

// ownedReturn adds to a message about a value that the caller would come to own how the signature
// of function fn says so: result nth is returned, and a clause speaks of it. whole is set where
// what is returned could be given away as it is written.
func (c *checker) ownedReturn(d diag.Diagnostic, fn int32, nth int, whole bool) diag.Diagnostic {
	T := &c.info.Types
	f := c.returnsAs(fn)
	sig := c.tree.Node(c.tree.Node(f.Decl).B)
	once := whole && c.returnsOnce(fn) && c.declOf(fn) != 0
	held := c.info.Objects[f.Results[nth]].Type
	switch from := c.ownAmong(f, nth); {
	case len(from) > 0 && once:
		d.Fixes = append(d.Fixes, c.clausesBehind(sig, from, "to give the caller "+c.a(held)+" to own, write the clause behind "+c.othersLent(from)))
	case len(from) > 0:
		d.Help = append(d.Help, "to give the caller "+c.a(held)+" to own, write the clause behind "+c.othersLent(from)+", and none behind this one: `"+c.resultsWith(sig, from)+"`")
	case sig.E == 0 && !T.HoldsBorrow(held) && once:
		d.Fixes = append(d.Fixes, diag.Fix{Span: c.clauseSpan(c.clauseOver(sig, nth)), Replacement: "", Text: "to give the caller " + c.a(held) + " to own, remove the clause of that result"})
	case sig.E == 0:
		d.Help = append(d.Help, "to give the caller "+c.a(held)+" to own, remove the clause of that result")
	default:
		d.Help = append(d.Help, "to return values that the caller owns, remove the `from` clause")
	}
	return d
}

// othersLent names the results of clausesBehind that get a clause, for a message about another one.
func (c *checker) othersLent(from []string) string {
	count := 0
	for _, names := range from {
		if names != "" {
			count++
		}
	}
	return pick(count == 1, "the result that borrows", "each result that borrows")
}

// eachNamed reports a clause behind a result that has a name.
func (c *checker) eachNamed(fi int32, sig syntax.Node, results []types.Type) bool {
	for i := 0; i < c.tree.ListLen(sig.B); i++ {
		group := c.tree.Node(c.tree.ListAt(sig.B, i))
		if c.tree.ListLen(group.A) == 0 {
			continue
		}
		for _, clause := range c.clausesEach(sig) {
			if clause != 0 {
				c.info.Funcs[fi].Waits = -1
				c.notYet(c.span(clause), "`from` clauses on a result with a name", []string{"this version of cb accepts the clause on results that have no name: remove the names of the results"})
				return true
			}
		}
	}
	return false
}

// ownBesideClause looks at result i of a signature in which other results have clauses, and this
// one has none: it is a value of the caller's own, which a view cannot be.
func (c *checker) ownBesideClause(fi int32, f Func, results []types.Type, i int) bool {
	if i >= len(results) || results[i] == types.Invalid || !c.holdsView(results[i]) {
		return true
	}
	c.info.Funcs[fi].Waits = -1
	at := c.span(c.resultNode(fi, i))
	d := diag.Diagnostic{
		Code:    diag.ViewSource,
		Message: "the signature of " + c.signed(f) + " does not say what its result " + strconv.Itoa(i+1) + " borrows from",
		Primary: diag.Label{Span: at, Text: c.a(results[i]) + " refers to values that live elsewhere"},
		Notes:   []string{"where a clause stands behind a result, each result says for itself what it borrows from, and one without a clause is a value that the caller comes to own"},
	}
	could := c.viewSources(f, results)
	for _, p := range could.could {
		if o := c.info.Objects[p]; o.Name != "" && o.Name != "_" {
			d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: at.End, End: at.End}, Replacement: " from " + o.Name, Text: "when it refers to `" + o.Name + "`, say so"})
		}
	}
	c.report(d)
	return false
}

// clauseSources checks one `from` clause: that of result nth, or with -1 the one behind the
// results, which is about all of them.
func (c *checker) clauseSources(fi int32, f Func, results []types.Type, clause int32, nth int) ([]types.Source, bool) {
	names := []clauseName{}
	list := c.tree.Node(clause).A
	for i := 0; i < c.tree.ListLen(list); i++ {
		name, ok := c.clauseNamed(fi, f, results, names, clause, i)
		if !ok {
			return []types.Source{}, false
		}
		names = append(names, name)
	}
	one, placed, ok := c.clauseResults(fi, f, results, names, clause, nth)
	if !ok {
		return []types.Source{}, false
	}
	if len(results) == 1 && c.stringWithout(fi, f, results[0], names, clause) {
		return []types.Source{}, false
	}
	sources := []types.Source{}
	for i, name := range names {
		if !c.clauseSource(f, results, names, clause, i, one, placed) {
			return []types.Source{}, false
		}
		sources = append(sources, types.Source{At: name.index, Self: name.self, Path: name.path})
	}
	return sources, true
}

// clauseList writes the names of a `from` clause as a program does: `s`, or `(a, &b)`. The name
// at is left out, or none where at is negative.
func (c *checker) clauseList(clause int32, at int) string {
	names := []string{}
	list := c.tree.Node(clause).A
	for i := 0; i < c.tree.ListLen(list); i++ {
		if i != at {
			names = append(names, c.clauseText(c.tree.ListAt(list, i)))
		}
	}
	return inList(names)
}

// clauseWithout returns the edit that takes a name out of a clause, and the clause with it
// where that is the only one.
func (c *checker) clauseWithout(clause int32, at int) diag.Fix {
	whole := c.clauseSpan(clause)
	list := c.tree.Node(clause).A
	if c.tree.ListLen(list) == 1 {
		return diag.Fix{Span: whole, Replacement: "", Text: "remove the clause"}
	}
	return diag.Fix{Span: whole, Replacement: " from " + c.clauseList(clause, at), Text: "leave out `" + strings.TrimPrefix(c.clauseText(c.tree.ListAt(list, at)), "&") + "`"}
}

// clauseNamed finds the parameter that name at of a clause names. before has the names that stand
// in front of it.
func (c *checker) clauseNamed(fi int32, f Func, results []types.Type, before []clauseName, clause int32, at int) (clauseName, bool) {
	T := &c.info.Types
	decl := c.tree.Node(f.Decl)
	sig := c.tree.Node(decl.B)
	item := c.tree.ListAt(c.tree.Node(clause).A, at)
	first := c.clauseBase(item)
	remove := c.clauseWithout(clause, at)
	listed := decl.Kind == syntax.NodeMethodSpec
	name := c.signed(f)
	// The parameter that is named.
	want := c.tree.Name(first)
	index, obj := 0, int32(0)
	known, named := []string{}, false
	if f.Recv != 0 {
		if o := c.info.Objects[f.Recv]; o.Name != "" && o.Name != "_" {
			named = true
			if c.canLend(f.Recv) && !namedIn(before, f.Recv) {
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
			if !namedIn(before, p) && (c.canLend(p) || o.Type == types.Invalid || len(results) != 1 || T.Under(results[0]) == types.KindFunc) {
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
				return clauseName{}, false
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
			if len(before) > 0 {
				d.Help = []string{name + " has no other parameter that a result can borrow from"}
			}
			d.Fixes = []diag.Fix{remove}
		default:
			best, bestDistance := "", 0
			for _, k := range known {
				if dist := distance(want, k); best == "" || dist < bestDistance {
					best, bestDistance = k, dist
				}
			}
			// A name of one letter is like every other one of one letter.
			near := bestDistance <= min(len(want)/3+1, 3) && bestDistance < len(want)
			switch {
			case result && len(known) == 1:
				// No edit is offered: a clause beside a result that has a name is
				// one that this version of cb does not compile yet.
				d.Help = []string{"name the parameter that the result borrows from, as in `from " + best + "`"}
			case result:
			case len(known) == 1 || near:
				d.Fixes = []diag.Fix{{Span: c.span(first), Replacement: best, Text: "name `" + best + "`"}}
			case listed && known[0] == receiverName:
				// The name that the receiver has in a type which implements the interface.
				d.Fixes = []diag.Fix{{Span: c.span(first), Replacement: receiverName, Text: "to lend a place of the value that the method is called on, name `" + receiverName + "`"}}
			}
			if len(known) > 1 {
				d.Help = []string{name + " has `" + strings.Join(known[:len(known)-1], "`, `") + "` and `" + known[len(known)-1] + "`"}
			}
		}
		c.report(d)
		return clauseName{}, false
	}
	c.info.Ref[first] = obj
	c.info.TypeOf[first] = c.info.Objects[obj].Type
	self := c.tree.Node(item).Flag&syntax.FlagView != 0
	path, typ, ok := c.clausePath(f, item, listed && index < 0)
	if !ok {
		c.info.Funcs[fi].Waits = -1
		return clauseName{}, false
	}
	want = strings.TrimPrefix(c.clauseText(item), "&")
	twice := -1
	for i, b := range before {
		if b.obj == obj && (leadsTo(b.path, path) || leadsTo(path, b.path)) {
			twice = i
		}
	}
	if twice >= 0 {
		earlier := before[twice]
		c.info.Funcs[fi].Waits = -1
		if self && !earlier.self || len(path) < len(earlier.path) {
			remove = c.clauseWithout(clause, twice)
			remove.Text = "keep `" + pick(self, "&", "") + want + "`"
		}
		d := diag.Diagnostic{
			Code:    diag.FromSeveral,
			Message: "the `from` clause of " + name + " names `" + want + "` twice",
			Primary: diag.Label{Span: c.span(item), Text: "`" + want + "` is named again"},
			Related: []diag.Label{{Span: c.span(earlier.node), Text: "it is named here first"}},
			Notes:   []string{"each name in the list says that the results may borrow from one more parameter, so none stands there a second time"},
			Fixes:   []diag.Fix{remove},
		}
		if other := strings.TrimPrefix(c.clauseText(earlier.node), "&"); len(path) != len(earlier.path) {
			whole, part := other, want
			if len(path) < len(earlier.path) {
				whole, part = want, other
			}
			d.Message = "the `from` clause of " + name + " names `" + whole + "` and `" + part + "`, which is a part of it"
			d.Primary.Text = "`" + part + "` is named with `" + whole + "` already"
			d.Related[0].Text = "`" + whole + "` is named here"
			if whole == want {
				d.Primary.Text, d.Related[0].Text = "this names `"+part+"` as well", "`"+part+"` is named here"
			}
			d.Notes = []string{"`from " + whole + "` lends all of `" + whole + "`, with each field in it. A clause that names fields lends those alone, and the caller may use the others meanwhile"}
		} else if self != earlier.self {
			d.Notes = []string{"`from &" + want + "` lends the view `" + want + "` itself and what it borrows, and `from " + want + "` only what it borrows: the first says both"}
		}
		c.report(d)
		return clauseName{}, false
	}
	return clauseName{node: item, obj: obj, index: index, self: self, path: path, typ: typ}, true
}

// leadsTo reports whether a path of fields goes on from another, or is the same.
func leadsTo(path []int32, from []int32) bool {
	if len(path) < len(from) {
		return false
	}
	for i, field := range from {
		if path[i] != field {
			return false
		}
	}
	return true
}

// clausePath follows the fields that a name of a `from` clause is written with, from the
// parameter, whose type is known. It returns them as they lie in the structs, those of an
// embedded struct on the way too, and the type of the last. receiver is set for the value that a
// method of an interface is called on.
func (c *checker) clausePath(f Func, item int32, receiver bool) ([]int32, types.Type, bool) {
	T := &c.info.Types
	chain := []int32{}
	base := item
	for c.tree.Node(base).Kind == syntax.NodeSelector {
		chain = append(chain, base)
		base = c.tree.Node(base).A
	}
	path, typ := []int32{}, c.info.TypeOf[base]
	if len(chain) == 0 {
		return path, typ, true
	}
	if typ == types.Invalid {
		return path, typ, false
	}
	// lend is the change that names the part which is reached before the one that cannot be.
	lend := func(node int32) []diag.Fix {
		return []diag.Fix{{Span: c.span(item), Replacement: c.clauseText(node), Text: "name `" + c.clauseText(node) + "`: the result may then refer to anything in it"}}
	}
	if receiver {
		c.report(diag.Diagnostic{
			Code:    diag.FromNamesNothing,
			Message: "`from` names a field of `" + receiverName + "`, and an interface knows of none",
			Primary: diag.Label{Span: c.span(c.tree.Node(chain[len(chain)-1]).B), Text: "the type of the value that " + c.signed(f) + " is called on is not known here"},
			Notes:   []string{"`" + receiverName + "` stands for a value of any type that has the method, and each has fields of its own"},
			Fixes:   lend(base),
		})
		return path, typ, false
	}
	if T.HoldsBorrow(typ) {
		c.notYet(c.span(item), "`from` clauses that name a field of a view", []string{"name the view: `from " + c.tree.Name(base) + "`. The result then borrows what any field of the view does"})
		return path, typ, false
	}
	for i := len(chain) - 1; i >= 0; i-- {
		node := chain[i]
		before, field := c.tree.Node(node).A, c.tree.Node(node).B
		name := c.tree.Name(field)
		c.complete(typ)
		what, why := "", ""
		switch T.Under(typ) {
		case types.KindPointer, types.KindRaw:
			what, why = "a pointer", "what a pointer leads to lies elsewhere"
		case types.KindShared:
			what, why = "a shared value", "what is shared lies elsewhere"
		case types.KindOptional:
			what, why = "an optional", "an optional may hold nothing"
		case types.KindResult:
			what, why = "a value or an error", "there is a value only where nothing failed"
		}
		if what != "" {
			c.report(diag.Diagnostic{
				Code:    diag.FromNamesNothing,
				Message: "`from` names `" + c.clauseText(node) + "`, which is no field of a struct: `" + c.clauseText(before) + "` is " + what,
				Primary: diag.Label{Span: c.span(before), Text: "this is " + c.a(typ)},
				Notes:   []string{"what the clause names is lent where it lies in the parameter. The fields that lead there are fields of structs, one in the other: " + why},
				Fixes:   lend(before),
			})
			return path, typ, false
		}
		sel := c.through(T.LookupFrom(typ, name, c.at), typ)
		if far := T.Lookup(typ, name); sel.Kind == types.NotFound && far.Kind == types.FieldSel {
			c.hiddenMember(field, name, typ, far.Pkg, pick(c.embeddedAt(typ, far.Path), "embedded field", "field"), c.fieldDecl(typ, far, name))
			return path, typ, false
		}
		switch {
		case sel.Kind == types.FieldSel:
		case sel.Kind == types.Ambiguous:
			c.ambiguousName(node, typ, name)
			return path, typ, false
		case sel.Kind == types.NotFound:
			c.noSuchName(node, typ, name, "")
			return path, typ, false
		default:
			c.report(diag.Diagnostic{
				Code:    diag.FromNamesNothing,
				Message: "`from` names `" + c.clauseText(node) + "`, which is a method",
				Primary: diag.Label{Span: c.span(field), Text: "`" + name + "` is a method of `" + c.typeName(typ) + "`"},
				Notes:   []string{"`from` names what the caller keeps lent: a parameter, the receiver, or a field of one"},
				Fixes:   lend(before),
			})
			return path, typ, false
		}
		path = append(path, sel.Path...)
		typ = sel.Type
		c.info.TypeOf[field], c.info.TypeOf[node] = typ, typ
	}
	return path, typ, typ != types.Invalid
}

// namedIn reports whether a parameter is one that a clause names.
func namedIn(names []clauseName, obj int32) bool {
	for _, n := range names {
		if n.obj == obj {
			return true
		}
	}
	return false
}

// clauseResults looks at the results of a function with a clause. It returns the first of them
// that borrows, and whether one is a place of what the clause names, and not only a view or a
// function value.
func (c *checker) clauseResults(fi int32, f Func, results []types.Type, names []clauseName, from int32, nth int) (int, bool, bool) {
	T := &c.info.Types
	sig := c.tree.Node(c.tree.Node(f.Decl).B)
	clause := c.tree.Node(from)
	remove := diag.Fix{Span: c.clauseSpan(from), Replacement: "", Text: "remove the clause"}
	example := "`func (s Set) All() iter.Seq[int] from s`"
	name, want := c.signed(f), choice(c.quoted(names))
	self, waits := false, int32(-1)
	for _, n := range names {
		self = self || n.self
	}
	if len(names) == 1 {
		waits = names[0].obj
	}
	// one is the first result that borrows, how says in what way it does, and several says that
	// the function returns more than this one.
	one, how, several := 0, types.Lending(0), len(results) > 1
	if !several && len(results) == 1 && results[0] != types.Invalid {
		how = c.lendingOne(results[0], false, self)
	}
	named := false
	for i := 0; i < c.tree.ListLen(sig.B); i++ {
		named = named || c.tree.ListLen(c.tree.Node(c.tree.ListAt(sig.B, i)).A) > 0
	}
	if several && !named {
		at, ok := c.severalLent(fi, results, names, remove, from, nth)
		if !ok {
			return 0, false, false
		}
		one, how = at, c.lendingOne(results[at], true, self)
	}
	switch {
	case c.tree.ListLen(sig.B) == 0 && sig.C == 0 && c.returnsValue(c.tree.Node(c.info.Funcs[fi].Decl).C):
		// The result was forgotten: the `return` tells of it.
		return 0, false, false
	case c.tree.ListLen(sig.B) == 0:
		d := diag.Diagnostic{
			Code:    diag.FromNothingToBorrow,
			Message: name + " returns nothing that could borrow from " + want,
			Primary: diag.Label{Span: clause.Span, Text: "`from` speaks of the result, and " + name + " has none"},
			Notes:   []string{"`from` says that what a function returns borrows from its parameters; a parameter that the function only reads or changes needs no clause"},
			Fixes:   []diag.Fix{remove},
		}
		if sig.C != 0 {
			d.Primary.Text = "`from` speaks of the result, and " + name + " returns nothing or an error"
			d.Notes = append(d.Notes, "an error is the caller's own, and borrows nothing")
		}
		c.report(d)
		return 0, false, false
	case named:
		c.info.Funcs[fi].Waits = waits
		c.notYet(clause.Span, "`from` clauses on a result with a name", c.withoutNames(results, c.clauseList(from, -1)))
		return 0, false, false
	case results[one] == types.Invalid:
		return 0, false, false
	case several:
		// Each of them was looked at above.
	case (sig.C != 0 || f.Fails) && T.Under(results[0]) == types.KindFunc && how == 0:
		c.info.Funcs[fi].Waits = waits
		c.notYet(clause.Span, "`from` clauses on a function value that is returned by a function which can fail", []string{"this version of cb accepts the clause on a function that returns a function value and cannot fail, as in " + example})
		return 0, false, false
	case (sig.C != 0 || f.Fails) && how&types.LendsMaybe != 0:
		c.info.Funcs[fi].Waits = waits
		c.notYet(clause.Span, "`from` clauses on an optional that is returned by a function which can fail", []string{"let an error stand for the value that is missing, and declare the result without the `?`"})
		return 0, false, false
	case how&types.LendsMaybe != 0 && how&types.LendsWhole == 0 && T.Under(T.Elem(T.Underlying(results[0]))) == types.KindFunc:
		c.info.Funcs[fi].Waits = waits
		c.notYet(clause.Span, "`from` clauses on an optional of a function value", []string{"this version of cb accepts the clause on a result that is a function value, as in " + example})
		return 0, false, false
	}
	if several {
		placed := false
		for i, r := range results {
			placed = placed || (nth < 0 || nth == i) && c.lendingOne(r, true, self) != 0
		}
		return one, placed, true
	}
	return one, (how != 0 || T.Under(results[one]) != types.KindFunc) && !T.HoldsBorrow(results[one]), true
}

// selfNamed reports whether the first name of a clause that holds a view, or views, is written
// with `&`.
func (c *checker) selfNamed(names []clauseName) bool {
	for _, n := range names {
		if o := c.info.Objects[n.obj]; o.Type != types.Invalid && c.info.Types.HoldsBorrow(o.Type) {
			return n.self
		}
	}
	return false
}

// quoted returns the names of a clause for a message.
func (c *checker) quoted(names []clauseName) []string {
	list := []string{}
	for _, n := range names {
		list = append(list, "`"+strings.TrimPrefix(c.clauseText(n.node), "&")+"`")
	}
	return list
}

// clauseSource looks at the parameter that name at of a clause names: whether the results can borrow
// from it. one is the first result that borrows, and placed is what clauseResults says of them.
func (c *checker) clauseSource(f Func, results []types.Type, names []clauseName, from int32, at int, one int, placed bool) bool {
	T := &c.info.Types
	decl := c.tree.Node(f.Decl)
	clause := c.tree.Node(from)
	remove := c.clauseWithout(from, at)
	listed := decl.Kind == syntax.NodeMethodSpec
	name := c.signed(f)
	first, obj, index, self, part := names[at].node, names[at].obj, names[at].index, names[at].self, names[at].typ
	// want is what the clause names, and owner the parameter that it lies in.
	want, owner := strings.TrimPrefix(c.clauseText(first), "&"), c.info.Objects[obj].Name
	if listed && index < 0 {
		want, owner = receiverName, receiverName
	}
	// lends is set for a result that is a place of the parameter, and no function value.
	lends := c.lendingOne(results[one], len(results) > 1, self) != 0 || T.Under(results[one]) != types.KindFunc
	o := c.info.Objects[obj]
	if o.Type == types.Invalid {
		return false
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
	if self && !(isFunc && T.HoldsBorrow(results[one])) && (!T.HoldsBorrow(o.Type) && (o.Mode != types.ModeDefault || !c.plainValue(o.Type)) || o.Mode == types.ModeSink) {
		at := c.span(first)
		mark := source.Span{Start: at.Start - 1, End: at.Start}
		if text := c.tree.File.Text; at.Start < len(text) && text[at.Start] == '&' {
			mark = source.Span{Start: at.Start, End: at.Start + 1}
		}
		d := diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`&` in a `from` clause names a variable that holds a view, and `" + want + "` holds " + c.a(part),
			Primary: diag.Label{Span: mark, Text: "`from " + want + "` lends all of it already"},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is declared here"}},
			Notes:   []string{"`from p` names what `p` borrows where `p` is a view, and `from &p` also what the view holds itself. A value that is no view is lent as a whole by its name alone"},
			Fixes:   []diag.Fix{{Span: mark, Replacement: "", Text: "remove the `&`"}},
		}
		if o.Mode == types.ModeSink {
			d.Message = "`&" + want + "` in the `from` clause names a variable of " + name + ", which is gone when the function returns"
			d.Primary.Text = "`" + owner + "` is declared `sink`: it belongs to " + name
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
		return false
	}
	if isFunc && T.HoldsBorrow(results[one]) {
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
		return false
	}
	if T.HoldsBorrow(o.Type) && self != c.selfNamed(names) {
		for _, r := range results {
			if !c.info.WindowOfViews(r) {
				continue
			}
			c.report(diag.Diagnostic{
				Code:    diag.FromSeveral,
				Message: "the `from` clause of " + name + " names one value with `&` and another without, so it does not say which of two things `" + c.typeName(r) + "` is",
				Primary: diag.Label{Span: c.span(first), Text: "`" + pick(self, "&", "") + want + "` is written " + pick(self, "with", "without") + " `&` here"},
				Notes:   []string{"with `from &p` a result of the type `" + c.typeName(r) + "` is a window of what `p` holds, and the caller frees nothing. With `from p` it is a slice that the caller comes to own, whose views borrow what those of `p` do"},
				Help:    []string{"write `&` before each name that holds views, or before none"},
			})
			return false
		}
	}
	if len(names) > 1 && isFunc && o.Mode == types.ModeSink && !placed {
		// `from (seq, xs)`, where `seq` is what an adapter takes over.
		c.report(diag.Diagnostic{
			Code:    diag.FromSeveral,
			Message: "the `from` clause of " + name + " names `" + want + "`, which is given to the function, and stands alone there",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is a function value that " + name + " takes over"},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a list names values that the caller keeps, and lends. Of a function value that is taken over, the clause names what that one borrowed from, and this version of cb follows one such value for a result"},
			Help:    []string{"keep `" + want + "` alone in the clause, and let the function value that is returned own the rest: take each other parameter with `sink`, or make a value of the function's own with `clone` before the literal"},
		})
		return false
	}
	mayBeFunc := isFunc || (T.Under(o.Type) == types.KindOptional && T.Under(T.Elem(T.Underlying(o.Type))) == types.KindFunc)
	// A type parameter may stand for a function type. A result that is a place of such a
	// parameter calls nothing: it is the place that holds the function.
	open := !lends && T.IsParam(o.Type) && T.Core(o.Type) == types.Invalid && !T.IsCopy(o.Type)
	if o.Mode == types.ModeSink && T.HoldsBorrow(o.Type) && !placed {
		// The function takes over what the view owns, if anything, and what it returns goes on
		// to borrow what the view borrowed.
		return true
	}
	switch {
	case lends && o.Mode == types.ModeSink && T.HoldsBorrow(o.Type):
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from `" + want + "`, which the function is given",
			Primary: diag.Label{Span: c.span(first), Text: "`" + owner + "` is declared `sink`: it belongs to " + name},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a function that takes a view over can hand out another view of what that one borrows; a place is lent only by a parameter that the caller still holds"},
			Help:    []string{"take `" + want + "` in the default mode, or with `inout`: `from " + want + "` then lends what the view borrows", "or return a view that has `" + c.typeName(results[one]) + "` for a field"},
		})
		return false
	case o.Mode == types.ModeSink && listed && index < 0:
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from the value that it is called on, which it takes over",
			Primary: diag.Label{Span: c.span(first), Text: "this value is gone when the method returns"},
			Related: []diag.Label{{Span: c.wordOf(decl), Text: name + " is listed as `sink` here"}},
			Notes:   []string{"a result borrows from what the caller still owns; a method that is listed as `sink` is given the value, and nothing keeps it when the method is over"},
			Help:    []string{"to lend the caller a part of the value, list the method without `sink`, or as `inout` where the caller is to write through the result", "to give the caller a value of its own, remove the clause"},
		})
		return false
	case lends && o.Mode == types.ModeSink:
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from `" + want + "`, which the function is given",
			Primary: diag.Label{Span: c.span(first), Text: "`" + owner + "` is declared `sink`: it belongs to " + name},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a result borrows from what the caller still owns; a value that the function was given is its own, and is gone when the function returns"},
			Help:    []string{"to lend the caller a part of `" + owner + "`, take it in the default mode, or with `inout` where the caller is to write through the result", "to give the caller a part of `" + owner + "`, remove the clause"},
		})
		return false
	case lends && o.Mode == types.ModeDefault && c.plainValue(o.Type):
		c.report(diag.Diagnostic{
			Code:    diag.FromCopied,
			Message: "the result of " + name + " has nothing to borrow from `" + want + "`, which is copied",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` has the type `" + c.typeName(o.Type) + "`, which has no parts"},
			Related: []diag.Label{{Span: declared, Text: "the function gets a copy of its own here"}},
			Notes:   []string{"a number, a boolean, a string, a value of an enum and a raw pointer have no part that could be lent: the function returns a copy, and the caller's variable stays free"},
			Fixes:   c.clauseInstead(f, names, c.span(first), remove, results[one]),
		})
		return false
	case o.Mode == types.ModeSink && isFunc && index < 0:
		// An adapter that is a method: the function value it takes over is its
		// receiver, which a call does not follow yet.
		c.notYet(clause.Span, "`from` clauses that name a receiver which is given with `sink`", []string{"write the adapter as a function that takes the function value as a parameter, as in `func " + f.Name + "(" + want + " sink " + c.typeName(o.Type) + ") ... from " + want + "`"})
		return false
	case o.Mode == types.ModeSink && !isFunc:
		c.report(diag.Diagnostic{
			Code:    diag.FromGiven,
			Message: "the result of " + name + " cannot borrow from `" + want + "`, which the function is given",
			Primary: diag.Label{Span: c.span(first), Text: "`" + owner + "` is declared `sink`: it belongs to " + name},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is given to the function here"}},
			Notes:   []string{"a result borrows from what the caller still owns; a value that the function was given is its own, and the function value it returns may take the value along and own it"},
			Help:    []string{"`sink` with `from` is for a parameter that is itself a function value, as the sequence of an adapter is: the result then borrows from what that function value borrowed from"},
			Fixes:   []diag.Fix{remove},
		})
		return false
	case o.Mode != types.ModeSink && (mayBeFunc || open):
		d := diag.Diagnostic{
			Code:    diag.FromLentFunction,
			Message: "the result of " + name + " cannot borrow `" + want + "`, a function value that is lent",
			Primary: diag.Label{Span: c.span(first), Text: "`" + want + "` is lent to " + name + " to be called, and to nothing else"},
			Related: []diag.Label{{Span: declared, Text: "the " + what + " is lent here, as " + c.a(o.Type)}},
			Notes:   []string{"a function value that is lent is called by the one function it is lent to, while that function runs; a result that borrowed it would be a second way to call it, at a time when the caller may be calling it too"},
		}
		switch {
		case len(names) > 1 && !open:
			// A function that is taken over would stand alone.
			d.Fixes = []diag.Fix{remove}
			d.Help = []string{"a function value that is taken over with `sink` need not be named: what is returned takes it along, and owns it"}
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
		return false
	case !lends && o.Mode == types.ModeDefault && T.IsCopy(o.Type) && !T.HoldsBorrow(o.Type):
		d := diag.Diagnostic{
			Code:    diag.FromCopied,
			Message: "the result of " + name + " has nothing to borrow from `" + want + "`, which is copied",
			Primary: diag.Label{Span: c.span(first), Text: "`" + owner + "` has the type `" + c.typeName(o.Type) + "`, a copy type"},
			Related: []diag.Label{{Span: declared, Text: "the function gets a copy of its own here"}},
			Notes:   []string{"a value of a copy type is copied into the function, and the function value that is returned holds a copy too: nothing of the caller is borrowed, and the caller's variable stays free"},
			Fixes:   []diag.Fix{remove},
		}
		only := "this version of cb lets a result borrow a value of a copy type only where the parameter is `inout`, which lends the caller's variable itself"
		switch T.Under(o.Type) {
		case types.KindString:
			d.Notes = []string{"a string is a copy type: the function gets the string itself, and the function value that is returned keeps it; nothing of the caller is borrowed, and the caller's variable stays free", only}
		case types.KindShared:
			d.Related[0].Text = "the function gets an owner of its own here"
			d.Notes = []string{"the function value that is returned takes that owner along, so what is shared stays for as long as the function value does; nothing of the caller is borrowed, and the caller's variable stays free"}
		default:
			d.Notes = append(d.Notes, only)
		}
		c.report(d)
		return false
	}
	return true
}

// ownBytes says why no string refers to the bytes that it is made from.
const ownBytes = "a string is copied freely, so whoever is given one may keep it for good. One that referred to the bytes of something else would be left with bytes that are changed or gone, so a string always has bytes of its own, and `string(...)` of a slice of bytes copies them"

// stringWithout reports a clause on a result that is a string where what the clause names holds
// bytes, and no string: in Go such a function may make a string of the bytes without a copy.
func (c *checker) stringWithout(fi int32, f Func, result types.Type, names []clauseName, clause int32) bool {
	T := &c.info.Types
	held := result
	if T.Under(held) == types.KindOptional {
		held = T.Elem(T.Underlying(held))
	}
	if T.Under(held) != types.KindString {
		return false
	}
	bytes := ""
	for _, n := range names {
		if n.typ == types.Invalid || n.obj == 0 || c.info.Objects[n.obj].Mode == types.ModeSink || c.plainValue(n.typ) || T.MayHoldString(n.typ) {
			return false
		}
		if bytes == "" && T.HoldsBytes(n.typ) {
			bytes = "`" + strings.TrimPrefix(c.clauseText(n.node), "&") + "`"
		}
	}
	if bytes == "" {
		return false
	}
	first := names[0]
	want := "`" + strings.TrimPrefix(c.clauseText(first.node), "&") + "`"
	d := diag.Diagnostic{
		Code:    diag.FromNothingToBorrow,
		Message: "the result of " + c.signed(f) + " has nothing to borrow from " + choice(c.quoted(names)) + ": a string does not refer to the bytes that it is made from",
		Primary: diag.Label{Span: c.span(first.node), Text: want + " is " + c.a(first.typ) + ", and there is no string in it to lend"},
		Notes:   []string{ownBytes},
		Help:    []string{"to hand the bytes out without a copy, return them as `[]byte`: a window of " + bytes + ", or of a part of it. A function that is to read them as it reads a string takes both with a type parameter: `[S ~string | ~[]byte]`"},
		Fixes:   []diag.Fix{{Span: c.clauseSpan(clause), Replacement: "", Text: "remove the clause: the caller is then given a string of its own"}},
	}
	if node := c.resultNode(fi, 0); node != 0 {
		d.Related = []diag.Label{{Span: c.span(node), Text: "the result is " + c.a(result)}}
	}
	c.report(d)
	return true
}

// severalLent looks at the results of a function that returns several and has a clause. It
// returns the first of them that borrows, or reports the ones that cannot stand there: names is
// what the clause names. nth is the one result that the clause speaks of, or -1.
func (c *checker) severalLent(fi int32, results []types.Type, names []clauseName, remove diag.Fix, clause int32, nth int) (int, bool) {
	T := &c.info.Types
	at, waits, self := c.span(clause), int32(-1), false
	if len(names) == 1 {
		waits = names[0].obj
	}
	for _, n := range names {
		self = self || n.self
	}
	first := -1
	together := []string{"declare one result: a `view struct` may have a field for each value that belongs together"}
	for i, r := range results {
		if nth >= 0 && i != nth {
			continue
		}
		if r == types.Invalid {
			return 0, false // it was reported
		}
		how := c.lendingOne(r, true, self)
		held := r
		if T.Under(r) == types.KindOptional {
			held = T.Elem(T.Underlying(r))
		}
		switch {
		case held == c.info.Error && len(results) > 1:
			// `(row, error) from t`, as in Go.
			c.info.Funcs[fi].Waits = waits
			help := "a function that can fail says so with `!`, and returns the error in place of its result: "
			if i == 1 && len(results) == 2 {
				help += "`" + c.typeName(results[0]) + " ! error from " + c.clauseList(clause, -1) + "`"
			} else {
				help += "declare one, a `view struct` with a field for each of the other values"
			}
			c.notYet(at, "`from` clauses on an error that is one of several results", []string{help})
			return 0, false
		case T.Under(held) == types.KindFunc && how&types.LendsWhole == 0:
			c.info.Funcs[fi].Waits = waits
			c.notYet(at, "`from` clauses on a function value that is one of several results", []string{lentBeside})
			return 0, false
		case how&types.LendsMaybe != 0:
			c.info.Funcs[fi].Waits = waits
			c.notYet(at, "`from` clauses on an optional that is one of several results, and that lends a place,", together)
			return 0, false
		}
		if first < 0 && (how != 0 || T.HoldsBorrow(r)) {
			first = i
		}
	}
	if first < 0 {
		name := c.signed(c.info.Funcs[fi])
		c.info.Funcs[fi].Waits = -1
		d := diag.Diagnostic{
			Code:    diag.FromNothingToBorrow,
			Message: name + " returns nothing that could borrow from " + choice(c.quoted(names)),
			Primary: diag.Label{Span: at, Text: "each of the " + strconv.Itoa(len(results)) + " results is copied"},
			Notes:   []string{"among several results, one whose type is copied is a value of the caller's own, and a view or a value of any other type borrows from what the clause names"},
			Fixes:   []diag.Fix{remove},
		}
		if nth >= 0 {
			held := "`" + c.typeName(results[nth]) + "`"
			d.Message = "result " + strconv.Itoa(nth+1) + " of " + name + ", " + c.a(results[nth]) + ", has nothing to borrow from " + choice(c.quoted(names))
			d.Primary.Text = held + " is copied, so the caller gets a value of its own"
		}
		c.report(d)
		return 0, false
	}
	return first, true
}

// withoutNames returns the help for a clause on a result with a name.
func (c *checker) withoutNames(results []types.Type, want string) []string {
	list := []string{}
	for _, r := range results {
		if r == types.Invalid {
			return []string{"this version of cb accepts the clause on results that have no name"}
		}
		list = append(list, c.typeName(r))
	}
	text := strings.Join(list, ", ")
	if len(list) > 1 {
		text = "(" + text + ")"
	}
	return []string{"this version of cb accepts the clause on results that have no name: `" + text + " from " + want + "`"}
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
func (c *checker) clauseInstead(f Func, names []clauseName, at source.Span, remove diag.Fix, result types.Type) []diag.Fix {
	all, found := []int32{}, int32(0)
	if f.Recv != 0 {
		all = append(all, f.Recv)
	}
	all = append(all, f.Params...)
	for _, p := range all {
		if namedIn(names, p) || !c.canLend(p) || c.noPartOf(p, result) {
			continue
		}
		if found != 0 {
			return []diag.Fix{remove}
		}
		found = p
	}
	if found == 0 && len(names) == 1 && c.info.Types.HoldsBorrow(result) {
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

// noPartOf reports whether a parameter plainly has no place of the type of a result: a slice or an
// array of numbers has its elements, and windows of them.
func (c *checker) noPartOf(obj int32, result types.Type) bool {
	T := &c.info.Types
	t := c.info.Objects[obj].Type
	if k := T.Under(t); k != types.KindSlice && k != types.KindArray || T.Under(result) != types.KindSlice {
		return false
	}
	elem := T.Elem(T.Underlying(t))
	return c.plainValue(elem) && T.Elem(T.Underlying(result)) != elem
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
// message about a use that the clause rules out. nth is the result that the message is about, or
// -1: where each result has a clause of its own, that of the one is shown, or all of them.
func (c *checker) declaredWithFrom(fi int32, nth int) []diag.Label {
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
		labels := []diag.Label{}
		for i, clause := range c.clausesEach(sig) {
			if clause == 0 || nth >= 0 && nth != i {
				continue
			}
			what := "result " + strconv.Itoa(i+1) + " of " + f.shown()
			if c.listedOn(c.info.Returning(f, i)) {
				labels = append(labels, diag.Label{Span: c.span(clause), Text: what + " borrows from the value that it is called on"})
				continue
			}
			labels = append(labels, diag.Label{Span: c.span(clause), Text: what + " borrows from " + list(c.namedBy(clause))})
		}
		return labels
	}
	if c.listedOn(f) {
		return []diag.Label{{Span: c.span(sig.E), Text: "what " + f.shown() + " returns borrows from the value that it is called on"}}
	}
	return []diag.Label{{Span: c.span(sig.E), Text: "what " + f.shown() + " returns borrows from " + list(c.namedBy(sig.E))}}
}

// namedBy returns what a clause names, in quotes.
func (c *checker) namedBy(clause int32) []string {
	names := []string{}
	for i, list := 0, c.tree.Node(clause).A; i < c.tree.ListLen(list); i++ {
		names = append(names, "`"+strings.TrimPrefix(c.clauseText(c.tree.ListAt(list, i)), "&")+"`")
	}
	return names
}

// listedOn reports whether a function is a method that an interface lists, and whose result
// borrows from the value that it is called on, and from nothing else: that value has no
// declaration and no name.
func (c *checker) listedOn(f Func) bool {
	named := c.info.SourceVars(f)
	return f.Abstract && !f.Value && f.Recv != 0 && len(named) == 1 && named[0] == f.Recv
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
		Related: c.declaredWithFrom(fi, -1),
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
		clause := " from " + pick(T.SelfNamed(f.Sig), "&", "") + on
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
	// wrong is set where the argument has a mistake that was told.
	wrong bool
	// only has the results of the call that borrow from the argument, or nothing where each does
	// (see types.Source).
	only []int32
}

// carriedNote says where a function value that borrows may stand.
const carriedNote = "a function value that borrows is ranged over, called, passed for a function parameter or a receiver in the default mode, lent to one that is `inout` without `var`, held in a new local variable, or given to a function whose `from` clause takes it over. It is never stored in a field, an element, a package variable, an interface value or an optional, and never given away otherwise: it must not outlive what it borrows from"

// placeRoot returns the variable that the place written at node is rooted at. ok is
// false for everything that is no place of a variable: the result of a call, a
// literal, a constant.
func (c *checker) placeRoot(node int32) (int32, bool) {
	for {
		node = c.placeIn(node)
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
// is declared with `from`: the arguments of the parameters that the clause names, or,
// for an adapter, what that argument borrowed from. spread is set for a call that
// passes the results of another call on.
func (c *checker) lends(node int32, fi int32, args []operand, result *operand, spread bool) {
	f := c.info.Funcs[fi]
	if result.mode != modeValue || c.info.Types.HoldsBorrow(result.typ) && !c.info.Lends(f) {
		return
	}
	found := []lender{}
	for _, s := range c.info.Sources(f) {
		for _, from := range c.lentThere(node, fi, args, s, spread) {
			if from.wrong && !c.info.Types.HoldsBorrow(result.typ) {
				// The argument was told as a mistake: what the result borrows from is not
				// known, and nothing more is said of it.
				result.mode = modeInvalid
				return
			}
			from.only = s.Only
			found = append(found, from)
		}
	}
	if len(found) > 0 {
		result.lenders = found
	}
}

// lentThere returns what the result of a call borrows from by one name of the clause.
func (c *checker) lentThere(node int32, fi int32, args []operand, named Named, spread bool) []lender {
	T := &c.info.Types
	f, src := c.info.Funcs[fi], named.Obj
	n := c.tree.Node(node)
	o := c.info.Objects[src]
	found := lender{call: node, fn: fi + 1, write: o.Mode == types.ModeInout && !T.HoldsBorrow(o.Type), behind: T.HoldsBorrow(o.Type) && !named.Self}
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
			return []lender{}
		}
		if o.Mode == types.ModeSink && !found.behind {
			// An adapter: the result has the loans of what was given, and is an
			// owner where an owner was given.
			if !spread && index < len(args) {
				return args[index].lenders
			}
			return []lender{}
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
			} else {
				found.wrong = len(c.diags) > 0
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
	return []lender{found}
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
			nth := -1
			if len(from.only) > 0 {
				nth = int(from.only[0])
			}
			labels = append(labels, c.declaredWithFrom(from.fn-1, nth)...)
			break
		}
	}
	return labels
}

// covered reports whether the function that is being checked may return a function
// value that borrows from lenders: every one of them is a place of a parameter that its own
// `from` clause names, as it is written, or through a local borrow and what another call
// lends. A window of such a parameter is none: it is gone when the function returns.
func (c *checker) covered(lenders []lender) bool {
	if c.fn < 0 {
		return false
	}
	named := c.info.SourceVars(c.info.Funcs[c.fn])
	if len(named) == 0 {
		return false
	}
	for _, from := range lenders {
		if from.behind {
			continue // the ownership checker holds it to the clause
		}
		if from.temp || c.windowHeld(from) != 0 {
			return false
		}
		if _, ok := c.startsAt(from.root, named...); !ok {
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
// borrows from what the clause names: see placesReturned.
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
			sel := c.tree.Node(c.strip(c.tree.Node(from.call).A))
			if f := c.info.Funcs[from.fn-1]; f.Recv != 0 && sel.Kind == syntax.NodeSelector && sel.A == from.arg {
				then = "call the method on that"
			}
		}
		d.Help = []string{"give the value a name first, and " + then + ": `items := " + c.text(c.beforeUnnamed(from.arg)) + "`"}
	}
	c.report(d)
}

// carriedTaken reports a function value that borrows where a function literal that is called at
// most once would take it over from a variable of the function around it.
func (c *checker) carriedTaken(x operand) {
	lenders := c.info.Objects[x.root].Lenders
	text := "`" + c.text(x.node) + "`"
	what := c.borrowedFrom(lenders)
	help := "use " + text + " itself in the function literal: it is called, ranged over and lent under its own name"
	if c.info.Types.IsOnce(x.typ) {
		help = "call " + text + " in the function that declares it, where the call uses it up, and use what it returns in the function literal"
	}
	c.report(diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: text + " " + what + ", and a function literal cannot take it over",
		Primary: diag.Label{Span: c.span(x.node), Text: "this function value " + what},
		Related: c.lentBy(x.node, lenders),
		Notes:   []string{"a function literal takes over a variable that it gives away; a function value that borrows stays in the one variable that holds it, through which this version of cb follows what it borrows from"},
		Help:    []string{help},
	})
}

// carriedKept reports a function value that borrows where it is stored, given away,
// assigned, or returned from a function whose signature does not say that its result
// borrows.
func (c *checker) carriedKept(node int32, x operand) {
	T := &c.info.Types
	if c.returning != 0 && c.returning == c.strip(node) && len(x.lenders) > 0 {
		told := true
		for _, from := range x.lenders {
			told = told && from.root != 0 && c.clauseTold(from.root, "returned")
		}
		if told {
			return
		}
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
		named := c.info.SourceVars(f)
		if c.inLoopBody() && len(named) > 0 {
			within := true
			for _, from := range x.lenders {
				within = within && !from.temp && oneOf(named, from.root) && c.windowHeld(from) == 0
			}
			if within {
				c.notYet(c.span(node), "function values that borrow, returned from inside a loop over a function,", []string{"leave the loop first, as with `break`, and return the function value after the loop: a `return` outside such a loop returns what borrows from " + c.lentOf(f)})
				return
			}
		}
		d.Message = text + " " + what + ", and cannot be returned"
		switch {
		case c.windowReturned(&d, node, x, f):
		case len(named) > 0:
			// The clause names another parameter, or a local stands between.
			name := c.lentOf(f)
			d.Message = text + " " + what + ", and " + f.shown() + " may return only what borrows from " + name
			d.Related = append(d.Related, c.declaredWithFrom(fi, c.nth)...)
			d.Notes = []string{"the `from` clause of a function names what its result may borrow from, and the callers keep that lent while they use the result. What is returned may therefore borrow from places of " + name + " and from nothing else: every other parameter is lent only while the function runs, and a local variable is gone when it returns"}
			d.Help = []string{"what is returned may own a value where it cannot borrow one: return a function literal that reads a variable of this function, as one declared by `mine := clone(...)` before the literal"}
			// What the value borrows from and the clause does not name.
			beyond := []lender{}
			for _, from := range x.lenders {
				if !c.covered([]lender{from}) {
					beyond = append(beyond, from)
				}
			}
			if len(beyond) == 1 && beyond[0].as != types.Invalid {
				// The argument was converted for the call that made the value.
				from := beyond[0]
				as := "`" + c.info.Types.String(from.as) + "`"
				d.Related = append(d.Related, diag.Label{Span: c.span(from.arg), Text: "`" + c.text(from.arg) + "` is made " + c.a(from.as) + " for the call, and that value is gone when " + f.shown() + " returns"})
				d.Help = []string{"declare the parameter with the type " + as + ", so that the callers of " + f.shown() + " hold the value that is borrowed from"}
			}
			if len(beyond) == 1 && beyond[0].root != 0 {
				// A place of something else, reached through a borrow or a call.
				root := beyond[0].root
				if other, _ := c.startsAt(root, named...); other != 0 && other != root && c.info.Objects[other].Ident != 0 {
					o := c.info.Objects[other]
					of := "`" + c.text(beyond[0].arg) + "` is a place of `" + o.Name + "`, "
					if o.Param && o.Mode != types.ModeSink {
						of += "which is not what the clause names"
					} else {
						of += "which belongs to " + f.shown() + " and is gone when the function returns"
					}
					d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: of})
				} else if o := c.info.Objects[root]; other == root && o.Ident != 0 && o.Func != -1 && c.behindRaw(beyond[0].arg) == 0 && (!o.Param || o.Mode == types.ModeSink) {
					d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` belongs to " + f.shown() + " and is gone when the function returns"})
				}
			}
			more, instead := c.beyondNamed(beyond, named), c.returnsOnce(fi) && len(beyond) == len(x.lenders)
			for _, obj := range c.beyondNamed(beyond, []int32{}) {
				instead = instead && !oneOf(named, obj)
			}
			keep := "let the result borrow from " + c.lentBesides(beyond, named)
			if instead {
				more = c.beyondNamed(beyond, []int32{})
				keep = "let the result borrow from " + c.lentBesides(beyond, []int32{}) + ", and name that in the clause: " + clauseKeeps(len(more), "the function value")
			} else {
				keep += " as well: " + clauseKeeps(len(named)+len(more), "the function value")
			}
			if fix, ok := c.clauseWider(fi, more, instead, keep); ok {
				d.Fixes = append(d.Fixes, fix)
			}
		default:
			d.Notes = []string{"a function value that borrows must not outlive what it borrows from, so a function returns one only where its signature says so, with a `from` clause that names the parameter: its callers then keep the argument lent for as long as they use the result"}
			d.Help = []string{}
			// Every variable that the value borrows from, and which of them have to be lent as
			// a view, and not only for what the view borrows.
			roots, itself := []int32{}, []int32{}
			for _, from := range x.lenders {
				if !oneOf(roots, from.root) {
					roots = append(roots, from.root)
				}
				if !from.behind {
					itself = append(itself, from.root)
				}
			}
			root := int32(0)
			if len(roots) == 1 {
				root = roots[0]
			}
			if fixes := c.clauseFix(fi, roots, itself); len(fixes) > 0 {
				d.Fixes = fixes
			} else if root != 0 && c.info.Objects[root].Param && c.info.Objects[root].Mode == types.ModeDefault && T.IsCopy(c.info.Objects[root].Type) && !T.HoldsBorrow(c.info.Objects[root].Type) {
				d.Help = []string{"`" + c.info.Objects[root].Name + "` is copied when it is passed, so a `from` clause cannot name it: take it with `inout`, or return a function literal that holds a copy of its own"}
			} else {
				d.Help = []string{"where the function value reads a parameter of this function, end the signature with `from` and the name of that parameter; what it reads of a local variable, it cannot take along"}
			}
		}
		c.throughRaw(&d, x, c.lentOf(f))
	}
	c.report(d)
}

// windowReturned gives the message d on a function value that function f returns its words
// where the value holds the place of a window that f makes of what it was lent, and reports
// whether it does.
func (c *checker) windowReturned(d *diag.Diagnostic, node int32, x operand, f Func) bool {
	from := lender{}
	for _, l := range x.lenders {
		if l.call != 0 && c.windowHeld(l) != 0 {
			from = l
			break
		}
	}
	if from.call == 0 {
		return false
	}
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
// variable such a place belongs to, so no `from` clause covers it. name is what the clause of
// the function names, or empty.
func (c *checker) throughRaw(d *diag.Diagnostic, x operand, name string) {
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
		if name == "" {
			d.Notes = append(d.Notes, "what a raw pointer refers to is not followed, so nothing says which variable "+place+" is a place of")
			d.Help = []string{"where " + place + " is a place of a parameter of this function, end the signature with `from` and the name of that parameter, and return a function literal that captures " + pointer + " and reaches through it inside `unsafe`; otherwise gather what is needed into a value of its own, and return that"}
			return
		}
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
		Message: c.escaping() + " cannot capture " + name + ", which holds a function value that " + c.borrowedFrom(o.Lenders),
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
		name = c.lentOf(c.info.Funcs[f.Outer])
	}
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: "`" + c.text(at) + "` holds a function literal that borrows from " + name + ", and cannot be stored or given away",
		Primary: diag.Label{Span: c.span(at), Text: "this is more than a call or a `return` of the function value"},
		Notes:   []string{"the function literal is returned by a function with a `from` clause, so it borrows what the clause names and owns the rest. Inside the function it is called, lent and returned, and nothing else: a copy that is kept somewhere would outlive the argument"},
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
	if c.info.Types.Borrows(f.Sig) || f.Waits != 0 {
		return false
	}
	return c.declOf(fi) != 0 || f.Lit && !f.Loop && f.Wanted == types.Invalid
}

// clauseInferred reports whether function fi is declared without a clause and returns a view
// that borrows from the one parameter it can borrow from.
func (c *checker) clauseInferred(fi int32) bool {
	decl := c.declOf(fi)
	return decl != 0 && !c.hasClause(c.tree.Node(c.tree.Node(decl).B)) && c.info.Types.Borrows(c.info.Funcs[fi].Sig)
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
	if c.declOf(fi) == 0 && !c.info.Funcs[fi].Lit || c.clauseOver(sig, c.nth) == 0 {
		return []diag.Fix{}
	}
	at, name := 0, "`"+c.info.Objects[obj].Name+"`"
	for i, names := 0, c.tree.Node(c.clauseOver(sig, c.nth)).A; i < c.tree.ListLen(names); i++ {
		if one := c.tree.ListAt(names, i); c.info.Ref[one] == obj {
			at = c.span(one).Start
		}
	}
	return []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "lend " + name + " itself as well: the caller then keeps it where it is for as long as it uses the result"}}
}

// clauseFix returns the fix that ends the signature of function fi with a `from`
// clause for the parameters objs, where such a clause would be accepted. itself has those that
// are views and that what is returned refers to, and not only to what they borrow.
func (c *checker) clauseFix(fi int32, objs []int32, itself []int32) []diag.Fix {
	T := &c.info.Types
	none := []diag.Fix{}
	if len(objs) == 0 || !c.clauseFits(fi) {
		return none
	}
	f := c.info.Funcs[fi]
	names, called := []string{}, []string{}
	for _, p := range c.mayName(fi) {
		if !oneOf(objs, p) {
			continue
		}
		o := c.info.Objects[p]
		if T.Under(o.Type) == types.KindFunc || T.Kind(o.Type) == types.KindParam || (o.Mode == types.ModeDefault && T.IsCopy(o.Type) && !T.HoldsBorrow(o.Type)) {
			return none
		}
		names = append(names, pick(oneOf(itself, p) && T.HoldsBorrow(o.Type), "&", "")+o.Name)
		called = append(called, "`"+o.Name+"`")
	}
	if len(names) < len(objs) {
		return none
	}
	return []diag.Fix{c.clauseAdded(f.Decl, inList(names), "say in the signature that what "+f.shown()+" returns borrows from "+list(called))}
}

// clauseWider returns the change that gives the clause of function fi more names, those of its
// parameters objs, where the clause can have them. instead is set where they stand in place of
// those that it has.
func (c *checker) clauseWider(fi int32, objs []int32, instead bool, text string) (diag.Fix, bool) {
	T := &c.info.Types
	f := c.returnsAs(fi)
	clause := c.clauseOver(c.tree.Node(c.tree.Node(f.Decl).B), c.nth)
	if clause == 0 || len(objs) == 0 || c.declOf(fi) == 0 && (!f.Lit || f.Wanted != types.Invalid) {
		return diag.Fix{}, false
	}
	carries := len(f.Results) == 1 && T.Under(c.info.Objects[f.Results[0]].Type) == types.KindFunc
	names, writes := []string{}, !instead && !carries && c.info.LendsToWrite(f, c.nth)
	if !instead {
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(c.clauseList(clause, -1), "("), ")"))
	}
	for _, obj := range objs {
		o := c.info.Objects[obj]
		if o.Func != fi || !c.canLend(obj) || T.Under(o.Type) == types.KindFunc || T.IsParam(o.Type) && T.Core(o.Type) == types.Invalid || T.HoldsBorrow(o.Type) {
			return diag.Fix{}, false
		}
		for _, src := range c.info.SourceVars(f) {
			if s := c.info.Objects[src]; !instead && T.Under(s.Type) == types.KindFunc {
				return diag.Fix{}, false // a function value stands alone
			}
		}
		if writes && o.Mode != types.ModeInout {
			// What is written through one place could not be through the other.
			text, writes = text+", and only reads through it, since `"+o.Name+"` is lent for reading", false
		}
		names = append(names, o.Name)
	}
	list := strings.Join(names, ", ")
	if len(names) > 1 || !instead {
		list = "(" + list + ")"
	}
	return diag.Fix{Span: c.span(clause), Replacement: "from " + list, Text: text}, true
}

// returnsValue reports whether a `return` below a node, of the function that it stands in, gives a
// value.
func (c *checker) returnsValue(node int32) bool {
	if node == 0 || c.tree.Node(node).Kind == syntax.NodeFuncLit {
		return false
	}
	if n := c.tree.Node(node); n.Kind == syntax.NodeReturn {
		return c.tree.ListLen(n.A) > 0
	}
	for _, child := range c.tree.Children(node) {
		if c.returnsValue(child) {
			return true
		}
	}
	return false
}

// returnsOnce reports whether the body of a function has one `return` statement alone.
func (c *checker) returnsOnce(fi int32) bool {
	return c.returnsIn(c.tree.Node(c.info.Funcs[fi].Decl).C) == 1
}

// returnsIn counts the `return` statements below a node that leave the function it stands in.
func (c *checker) returnsIn(node int32) int {
	if node == 0 || c.tree.Node(node).Kind == syntax.NodeFuncLit {
		return 0
	}
	count := 0
	if c.tree.Node(node).Kind == syntax.NodeReturn {
		count++
	}
	for _, child := range c.tree.Children(node) {
		count += c.returnsIn(child)
	}
	return count
}

// clauseKeeps words what a clause that names more, or something else, means for the callers of
// a function: count is how many values it names.
func clauseKeeps(count int, use string) string {
	switch count {
	case 1:
		return "the caller then keeps it in use for as long as it uses " + use
	case 2:
		return "the caller then keeps both in use for as long as it uses " + use
	}
	return "the caller then keeps all of them in use for as long as it uses " + use
}

// beyondNamed returns the parameters that a value borrows from and a clause does not name, or
// nothing where it borrows from anything else as well.
func (c *checker) beyondNamed(lenders []lender, named []int32) []int32 {
	missing, known := []int32{}, []int32{}
	known = append(known, named...)
	for _, from := range lenders {
		if from.temp || from.as != types.Invalid || from.behind {
			return []int32{}
		}
		other, within := c.startsAt(from.root, known...)
		for !within {
			if other == 0 || !c.info.Objects[other].Param || oneOf(known, other) {
				return []int32{}
			}
			missing = append(missing, other)
			known = append(known, other)
			other, within = c.startsAt(from.root, known...)
		}
	}
	return missing
}

// lentBesides names the parameters of beyondNamed for a message.
func (c *checker) lentBesides(lenders []lender, named []int32) string {
	names := []string{}
	for _, obj := range c.beyondNamed(lenders, named) {
		names = append(names, "`"+c.info.Objects[obj].Name+"`")
	}
	return list(names)
}

// clauseReaching returns the change that lets the clause of function fi name what a literal
// that it returns captures and the clause leaves out, or nothing where that is not all that is
// missing.
func (c *checker) clauseReaching(fi int32, named []Named, captures []Capture) []diag.Fix {
	T := &c.info.Types
	missing, called := []int32{}, []string{}
	instead := c.returnsOnce(fi)
	for _, cap := range captures {
		o := c.info.Objects[cap.Obj]
		instead = instead && c.takenHow(named, cap.Obj) == takesNothing
		if c.takenHow(named, cap.Obj) != takesNothing || !o.Param || o.Func != fi || o.Mode == types.ModeSink || oneOf(missing, cap.Obj) {
			continue
		}
		if o.Mode == types.ModeDefault && cap.Type != types.Invalid && T.IsCopy(cap.Type) {
			continue
		}
		missing = append(missing, cap.Obj)
		called = append(called, "`"+o.Name+"`")
	}
	text := "let the function value borrow from " + list(called)
	if instead {
		text += ", and name that in the clause: " + clauseKeeps(len(missing), "the function value")
	} else {
		text += " as well: " + clauseKeeps(len(missing)+len(named), "the function value")
	}
	fix, ok := c.clauseWider(fi, missing, instead, text)
	if !ok {
		return []diag.Fix{}
	}
	return []diag.Fix{fix}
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
// returns, where the literal captures places of parameters that are lent.
func (c *checker) clauseFor(fi int32, captures []Capture) []diag.Fix {
	T := &c.info.Types
	found, itself := []int32{}, []int32{}
	for _, cap := range captures {
		o := c.info.Objects[cap.Obj]
		if !o.Param || o.Mode == types.ModeSink || o.Func != fi || oneOf(found, cap.Obj) {
			continue
		}
		if o.Mode == types.ModeDefault && cap.Type != types.Invalid && T.IsCopy(cap.Type) && !T.HoldsBorrow(cap.Type) {
			continue
		}
		found = append(found, cap.Obj)
		if o.Mode == types.ModeInout || !T.IsCopy(o.Type) {
			// A view that is copied goes with the literal. One that is moved, or that stands
			// for the variable of the caller, stays where it is.
			itself = append(itself, cap.Obj)
		}
	}
	return c.clauseFix(fi, found, itself)
}
