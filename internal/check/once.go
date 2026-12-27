package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds `once func(...)`: the type of a parameter which promises that the
// function given for it is called at most once.
//
// A function literal that is given for such a parameter may give away what it captured.
// Each place that its body gives away is taken over where the literal is written, so the
// function around it has given the place away there. In the function that has the parameter
// a call uses it up, and so does giving it to another function whose parameter promises the
// same: the passes on MIR report a second use, as they do for every value that has moved.
// Nothing else can be done with such a parameter, which is seen to here.

// funcMark returns the word in front of a function type, `mutating` or `once`.
func (c *checker) funcMark(node int32) string {
	if c.tree.Node(node).Flag&syntax.FlagOnce != 0 {
		return "once"
	}
	return "mutating"
}

// markOfResult returns the type of a result without a name of the function that is checked,
// where that type is a function type with the word name in front, and 0 where there is none:
// `(once func() int)` reads like a result with the name `once`.
func (c *checker) markOfResult(name string) int32 {
	if name != "mutating" && name != "once" || c.fn < 0 || c.info.Funcs[c.fn].Decl == 0 {
		return 0
	}
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[c.fn].Decl).B)
	for i := 0; sig.Kind == syntax.NodeSignature && i < c.tree.ListLen(sig.B); i++ {
		r := c.tree.Node(c.tree.ListAt(sig.B, i))
		at := c.strip(r.B)
		if n := c.tree.Node(at); c.tree.ListLen(r.A) == 0 && n.Kind == syntax.NodeFuncType && n.Flag&(syntax.FlagMutating|syntax.FlagOnce) != 0 && c.funcMark(at) == name {
			return at
		}
	}
	return 0
}

// unmarked returns the text of a function type without the word before its `func`, and any
// other text as it is.
func unmarked(text string) string {
	if word, plain := syntax.MarkOf(text); (word == "once" || word == "mutating") && strings.HasPrefix(plain, "func") {
		return plain
	}
	return text
}

// markMeant reports a list of parameters or results such as `(a, once func() int)`. In Go `once`
// is a name there, and its type is that of `a` too. Here the word belongs to the type, so the
// list is one of types, and nothing declares a type with the name of another entry. It returns
// the function type, for the signature to go on as it was meant, with a name for each entry, and
// zero where there is nothing to report. what is "parameter" or "result".
func (c *checker) markMeant(list int32, what string) int32 {
	count := c.tree.ListLen(list)
	if count < 2 {
		return 0
	}
	last := c.tree.Node(c.tree.ListAt(list, count-1))
	of := c.tree.Node(last.B)
	if c.tree.ListLen(last.A) > 0 || last.Flag != 0 || of.Kind != syntax.NodeFuncType || of.Flag&(syntax.FlagMutating|syntax.FlagOnce) == 0 {
		return 0
	}
	unknown, names := int32(0), []string{}
	for i := 0; i+1 < count; i++ {
		p := c.tree.Node(c.tree.ListAt(list, i))
		if c.tree.ListLen(p.A) > 0 || p.Flag != 0 || c.tree.Node(p.B).Kind != syntax.NodeIdent {
			return 0
		}
		names = append(names, c.tree.Name(p.B))
		if unknown == 0 && c.namesNothing(names[i]) {
			unknown = p.B
		}
	}
	if unknown == 0 {
		return 0
	}
	if _, kind, found := c.similar(c.tree.Name(unknown), false); found && kind == "type" {
		return 0 // a type whose name is misspelled
	}
	word, plain := c.funcMark(last.B), unmarked(c.text(last.B))
	written, other := "", newName(names)
	for _, name := range names {
		written += name + " " + plain + ", "
	}
	d := diag.Diagnostic{
		Code:    diag.Undefined,
		Message: "undefined type `" + c.tree.Name(unknown) + "`",
		Primary: diag.Label{Span: c.span(unknown), Text: "this is read as a type, and nothing with this name is declared"},
		Related: []diag.Label{{Span: of.Span, Text: "this is a type: `" + word + "` belongs to it"}},
		Notes:   []string{"in front of `func`, `" + word + "` is a word of the language and no name, so no entry of this list has a name with a type behind it: it is a list of types"},
		Help:    []string{"for names, give each its type, and the last " + what + " another name, as in `(" + written + other + " " + plain + ")`"},
	}
	if word == "once" && what == "parameter" {
		d.Help = append(d.Help, "with the word, as in `"+other+" once "+plain+"`, it is a function that is called at most once")
	}
	c.report(d)
	return last.B
}

// namesNothing reports whether a name that stands where a type does is declared nowhere.
func (c *checker) namesNothing(name string) bool {
	_, known := later(name)
	return !known && name != "init" && name != "nil" && c.lookup(name) == 0 && !c.byDot(name)
}

// newName returns a name for a function that a list does not have yet.
func newName(names []string) string {
	for _, name := range []string{"f", "g", "h", "do", "run"} {
		taken := false
		for _, other := range names {
			taken = taken || other == name
		}
		if !taken {
			return name
		}
	}
	return "callback"
}

// promisedOnce says of a function literal, before its body is looked at, whether whoever gets
// it calls it at most once, and whether the body may give away what it captured. The two differ
// where nothing says what type the literal has to be, as in `f := func() { ... }`: what the body
// does decides then, and a literal that gives something away is a `once func`. wanted is the type
// that is asked for, where one is.
func (c *checker) promisedOnce(node int32, use uint8, wanted types.Type) (promised bool, mayGive bool) {
	T := &c.info.Types
	if c.onceArg == node {
		return true, true
	}
	if wanted != types.Invalid && !c.givenAsItIs(node) {
		if T.Under(wanted) == types.KindOptional {
			wanted = T.Elem(T.Underlying(wanted))
		}
		return T.IsOnce(wanted), T.IsOnce(wanted) || T.Under(wanted) == types.KindInterface
	}
	// One that is deferred has a rule of its own: see mayGive.
	return false, (c.litArg != node || c.givenAsItIs(node)) && use != useLent && c.deferring != node
}

// givenAsItIs reports whether the argument at node is given to a `sink` parameter whose type is a type
// parameter, as `x sink T` is: T is the type of the function then, also that of a `once func`.
func (c *checker) givenAsItIs(node int32) bool {
	p := c.info.Objects[c.argFor]
	return c.litArg == node && c.argFor != 0 && p.Mode == types.ModeSink && c.info.Types.Kind(p.Type) == types.KindParam
}

// mayGive reports whether the body that is being checked may give away a variable of a
// function around it: each literal between the two is called at most once. A deferred literal
// is, and takes the variable over when the function returns, so it gives away no result: the
// function returns what that holds then.
func (c *checker) mayGive(obj int32) bool {
	home := c.info.Objects[obj].Func
	for fi := c.fn; fi >= 0 && fi != home; fi = c.info.Funcs[fi].Outer {
		f := c.info.Funcs[fi]
		if !f.Once && (!f.Deferred || c.info.Objects[obj].Result && f.Outer == home) {
			return false
		}
	}
	return true
}

// undecided reports whether the body that is being checked may give away a variable of a function
// around it only since nothing says yet whether a literal between the two is called at most once.
// Where a part of the variable is only read, that is no reason to give it away.
func (c *checker) undecided(obj int32) bool {
	home := c.info.Objects[obj].Func
	for fi := c.fn; fi >= 0 && fi != home; fi = c.info.Funcs[fi].Outer {
		if c.info.Funcs[fi].Undecided {
			return true
		}
	}
	return false
}

// mayCall reports whether the body that is being checked may use up a `once func` of a
// function around it. A deferred literal may as well: it runs once.
func (c *checker) mayCall(obj int32) bool {
	home := c.info.Objects[obj].Func
	for fi := c.fn; fi >= 0 && fi != home; fi = c.info.Funcs[fi].Outer {
		if f := c.info.Funcs[fi]; !f.Once && !f.Deferred {
			return false
		}
	}
	return true
}

// runsOnce reports whether a function is a literal that is called at most once.
func (c *checker) runsOnce(fi int32) bool {
	return fi >= 0 && (c.info.Funcs[fi].Once || c.info.Funcs[fi].Deferred)
}

// deferredInLoopBody reports whether the body that is being checked is, or lies in, a literal
// that is deferred in the body of a loop over a function, which gives a variable from outside
// of the loop away.
func (c *checker) deferredInLoopBody(obj int32) bool {
	home := c.info.Objects[obj].Func
	for fi := c.fn; fi >= 0 && fi != home; fi = c.info.Funcs[fi].Outer {
		if outer := c.info.Funcs[fi].Outer; c.info.Funcs[fi].Deferred && outer >= 0 && outer != home && c.info.Funcs[outer].Loop {
			return true
		}
	}
	return false
}

// gave records that the body that is being checked gives a place away. When the place
// belongs to a function around it, every literal between the two takes it over.
func (c *checker) gave(x operand) {
	if of := c.sending; of.value != 0 && of.in == c.fn && of.lost.node == 0 && c.strip(x.node) != of.value && c.writtenIn(x.node, of.value) {
		c.sending.lost = x // for the value of a send in a case: see takenOut
	}
	if !c.captured(x.root) {
		return
	}
	home := c.info.Objects[x.root].Func
	for fi := c.fn; fi >= 0 && fi != home; fi = c.info.Funcs[fi].Outer {
		f := c.info.Funcs[fi]
		f.Gives = append(f.Gives, x.node)
		c.info.Funcs[fi] = f
	}
}

// capturedFor returns the place that a literal captures for a place that its body gives
// away: that place, or the one that it is reached from, which goes with it.
func (c *checker) capturedFor(node int32, fi int32) int32 {
	for at := c.bare(node); at != 0; {
		if c.capturePath(at, fi) != 0 {
			return at
		}
		switch n := c.tree.Node(at); n.Kind {
		case syntax.NodeSelector, syntax.NodeUnary, syntax.NodeIndex, syntax.NodeTypeAssert:
			at = c.bare(n.A)
		default:
			at = 0
		}
	}
	return c.rootIdent(node)
}

// placeKey returns what names a place that a literal captures, however the place is
// written: the variable, and the fields that lead from it to the place.
func (c *checker) placeKey(node int32) string {
	node = c.bare(node)
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeSelector || c.info.Sel[node] == 0 {
		return strconv.Itoa(int(c.info.Ref[node]))
	}
	key := c.placeKey(n.A)
	for _, field := range c.info.Selections[c.info.Sel[node]].Path {
		key += "." + strconv.Itoa(int(field))
	}
	return key
}

// lentOnce reports whether a variable is a parameter in the default mode that is declared
// `once func`: the function does not own what it holds, and has the one call of it.
func (c *checker) lentOnce(obj int32) bool {
	o := c.info.Objects[obj]
	return obj != 0 && o.Kind == ObjVar && o.Param && o.Mode == types.ModeDefault && c.info.Types.IsOnce(o.Type)
}

// usesUp checks a function value that is called, or given to a function that calls it at
// most once, where its type is a `once func`. That moves it out of where it is, as giving it
// away does. A parameter that is only lent stays, and its one call is gone: a literal around
// it that may run more than once cannot do that. doing says what happens to it. Every other
// function is as it was.
func (c *checker) usesUp(node int32, x operand, doing string) bool {
	if !c.info.Types.IsOnce(x.typ) {
		return true
	}
	x.node = c.strip(node)
	if !c.lentOnce(x.root) {
		return c.consume(&x, doing)
	}
	if !c.captured(x.root) || c.mayCall(x.root) {
		c.gave(x)
		return true
	}
	o := c.info.Objects[x.root]
	name := c.asWritten(x.root)
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + name + "` cannot be " + doing + " in this function literal: it is called at most once, and the literal may run more than once",
		Primary: diag.Label{Span: c.span(node), Text: "a second run of the literal would call `" + name + "` again"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + name + "` is " + c.a(o.Type)}},
		Notes:   []string{"a call of a `once func` uses it up, since the function may have given away what it captured"},
		Help:    []string{"call `" + name + "` in the body of the function that has it as a parameter"},
	}
	d.Help = append(d.Help, "to call it later, or more than once, take it with `sink` and without the word, as in `"+name+" sink "+c.typeName(c.withoutOnce(o.Type))+"`: what is given for it then gives away nothing that it captured")
	if c.inLoopBody() {
		d.Message = "`" + name + "` cannot be " + doing + " in the body of this loop: it is called at most once, and the body runs for every turn"
		d.Primary.Text = "the next turn would call `" + name + "` again"
		d.Help = []string{"call `" + name + "` before the loop or after it"}
	}
	d.Help = append(d.Help, c.onceWanted()...)
	c.report(d)
	// The literal cannot own the parameter either, which is no second mistake.
	c.refused[strconv.Itoa(int(x.root))+" "+c.text(c.bare(x.node))] = true
	return false
}

// takesTurns reports a deferred call in a loop that is lent a function literal which gives away
// what it captured. The literal is lent until the function returns, and what it took over waits
// for it in one place of the function, where the next turn would put another value. first is
// where the functions begin that were written in the call.
func (c *checker) takesTurns(call int32, first int32) {
	loop := false
	for _, t := range c.targets {
		loop = loop || t.loop
	}
	n := c.tree.Node(call)
	if !loop || n.Kind != syntax.NodeCall {
		return
	}
	for i := 0; i < c.tree.ListLen(n.B); i++ {
		lit := c.strip(c.tree.ListAt(n.B, i))
		for fi := first; int(fi) < len(c.info.Funcs); fi++ {
			f := c.info.Funcs[fi]
			if f.Decl != lit || !f.Lit || f.Escapes || len(f.Gives) == 0 {
				continue
			}
			node := c.capturedFor(f.Gives[0], fi)
			name := "`" + c.text(node) + "`"
			d := diag.Diagnostic{
				Code:    diag.BorrowOutlives,
				Message: "a deferred call in a loop cannot be lent a function literal that gives away " + name,
				Primary: diag.Label{Span: c.span(f.Gives[0]), Text: "the literal gives " + name + " away when the deferred call runs, which is when the function returns"},
				Notes:   []string{"a function literal that is lent to a deferred call stays in the function until that returns, with what it took over. There is one place for it, and the next turn of the loop would put another value there"},
				Help:    []string{"do in the loop what does not have to wait, or give " + name + " to a deferred function literal as an argument, and call the function in that one, as in `defer func(" + c.lastName(node) + " sink " + c.typeName(c.info.TypeOf[node]) + ") { ... }(" + c.text(node) + ")`: each deferred call then owns what it was given"},
			}
			if f.GivenFor != 0 {
				if p := c.info.Objects[f.GivenFor]; p.Ident != 0 && p.Func >= 0 && c.info.Funcs[p.Func].Pkg == c.at && p.Name != "" && p.Name != "_" {
					d.Help = append(d.Help, "or declare the parameter `"+p.Name+" sink "+c.typeName(p.Type)+"`: the deferred call of every turn then owns the literal")
				}
			}
			c.report(d)
			return
		}
	}
}

// onceWanted returns the help for a function literal that may give away nothing of what it
// captured, where the parameter that it is given for could promise to call it once.
func (c *checker) onceWanted() []string {
	fi := c.fn
	for fi >= 0 && c.info.Funcs[fi].Once {
		fi = c.info.Funcs[fi].Outer
	}
	if fi < 0 || !c.info.Funcs[fi].Lit || c.info.Funcs[fi].Loop || c.info.Funcs[fi].GivenFor == 0 {
		return []string{}
	}
	help := c.onceParam(c.info.Funcs[fi].GivenFor)
	if help == "" {
		return []string{}
	}
	return []string{help + ": a literal that is given for it may give away what it captured"}
}

// onceParam returns the help for a function that is given for a parameter of a function type, where
// that could promise to call it once, and "" where the program declares no such parameter.
func (c *checker) onceParam(param int32) string {
	p := c.info.Objects[param]
	if p.Ident == 0 || p.Name == "" || p.Name == "_" || p.Func < 0 || c.info.Funcs[p.Func].Pkg != c.at || c.info.Types.Under(p.Type) != types.KindFunc {
		return ""
	}
	to := c.info.Funcs[p.Func].Name
	if to == "" {
		return ""
	}
	form := c.typeName(c.info.Types.Once(c.info.Types.Underlying(p.Type)))
	if f := c.info.Funcs[p.Func]; f.Of != 0 {
		for i, at := range f.Params {
			if at == param && c.info.Types.Kind(c.info.Objects[c.info.Funcs[f.Of-1].Params[i]].Type) == types.KindParam {
				return "the type of `" + p.Name + "` is the type argument: with `" + form + "` there, the call takes a function that is called at most once"
			}
		}
	}
	return "if `" + to + "` calls `" + p.Name + "` at most once, declare the parameter `" + p.Name + " " + sinkWord(p) + form + "`"
}

// onceInstead returns the help for a function literal that a variable is declared with, which
// could give away what it captured where the type of the variable did not say otherwise.
func (c *checker) onceInstead() []string {
	fi := c.fn
	for fi >= 0 && c.info.Funcs[fi].Once {
		fi = c.info.Funcs[fi].Outer
	}
	if fi < 0 || !c.info.Funcs[fi].Held {
		return []string{}
	}
	T := &c.info.Types
	want := c.info.Funcs[fi].Wanted
	maybe := want != types.Invalid && T.Under(want) == types.KindOptional
	if maybe {
		want = T.Elem(T.Underlying(want))
	}
	if want == types.Invalid || T.Under(want) != types.KindFunc {
		return []string{}
	}
	once := T.Once(T.Underlying(want))
	if maybe {
		once = T.Optional(once)
	}
	return []string{"declare the variable with the type `" + c.typeName(once) + "`: the literal may give away what it captured then, and is called at most once"}
}

// sinkWord returns the mode of a parameter that takes its argument over, as it is written.
func sinkWord(p Object) string {
	if p.Mode == types.ModeSink {
		return "sink "
	}
	return ""
}

// onceApart adds, to a message on a function of the wrong type, what is the matter when the
// type found and the type wanted are written alike apart from the word `once` in them. It
// reports whether that is so.
func (c *checker) onceApart(d *diag.Diagnostic, found string, wanted string) bool {
	if !onlyOnce(found, wanted) {
		return false
	}
	if first := func(s string) bool { return strings.HasPrefix(strings.TrimLeft(s, "("), "once func") }; first(found) && !first(wanted) {
		d.Notes = append(d.Notes, "a `once func` may give away what it captured, so a second call would find nothing; a function of a type without the word may be called any number of times")
		d.Help = append(d.Help, "a place for a function that is called at most once has the type `"+found+"`")
		return true
	}
	d.Notes = append(d.Notes, "`once` is a part of the type: a function that takes a `once func` calls it at most once, so it can be given a literal that gives away what it captured. One that takes a function without the word may call it any number of times")
	if strings.Count(wanted, "once func") > strings.Count(found, "once func") {
		d.Help = append(d.Help, "if the function calls what it is given at most once, write the word where the type of its parameter is declared, as in `f once func()`")
	} else {
		d.Help = append(d.Help, "give a function literal that has the type asked for, and that hands on what it is given: any function can be given for a `once func`")
	}
	return true
}

// onlyOnce reports whether two types are written alike apart from the words in front of `func`
// in them, and one has `once` more often than the other.
func onlyOnce(a string, b string) bool {
	plain := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "mutating ", ""), "once ", "")
	}
	return plain(a) == plain(b) && strings.Count(a, "once func") != strings.Count(b, "once func")
}

// onceListed adds, to the message on a method with another signature than the one an interface
// lists, what is the matter where the two differ in the word `once`.
func (c *checker) onceListed(l *lack, name string, have types.Type, asked types.Type) {
	a, b := c.info.Types.Listed(name, have), c.info.Types.Listed(name, asked)
	if !onlyOnce(a, b) {
		return
	}
	if strings.Count(b, "once func") > strings.Count(a, "once func") {
		l.notes = append(l.notes, "the interface promises that `"+name+"` calls what it is given at most once, and this method does not")
		l.help = append(l.help, "if the method calls it at most once, write the word there as well, as in `f once func()`")
		return
	}
	l.notes = append(l.notes, "the method takes a `once func`, which it calls at most once, and the interface lists one that takes any function: who calls the method through the interface would not know that a call may use up what the function captured")
	l.help = append(l.help, "leave `once` out of the method, or write it in the interface as well")
}

// onceKept reports a use of a parameter declared `once func` that is neither a call nor an
// argument for a parameter which promises the same.
func (c *checker) onceKept(node int32, obj int32) {
	o := c.info.Objects[obj]
	name := "`" + o.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: name + " can only be called, or given for a parameter that is declared `once func`",
		Primary: diag.Label{Span: c.span(node), Text: "neither happens to it here"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is " + c.a(o.Type)}},
		Notes:   []string{"a `once func` is called at most once, so the function that is given for it may give away what it captured. A second name for it, or a place that keeps it, could call it again"},
		Help:    []string{"to keep the function, or to call it more than once, take it with `sink` and without the word, as in `" + o.Name + " sink " + c.typeName(c.withoutOnce(o.Type)) + "`: what is given for it then gives away nothing that it captured"},
	}
	if p := c.info.Objects[c.argFor]; c.litArg == node && c.argFor != 0 && p.Func >= 0 {
		to, by := "`"+c.info.Funcs[p.Func].Name+"`", "argument"
		if p.Name != "" && p.Name != "_" {
			by = "`" + p.Name + "`"
		}
		d.Help = []string{}
		if c.info.Funcs[p.Func].Name == "" {
			to = "the function that is called"
		}
		d.Message = name + " cannot be given to " + to + ", which does not promise to call it at most once"
		d.Primary.Text = "this is " + c.a(o.Type)
		d.Notes = []string{"a `once func` is called at most once, so the function that is given for it may give away what it captured: a second call would find nothing"}
		if p.Ident != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(p.Ident), Text: by + " is " + c.a(c.namedAsWritten(p.Type, p.Ident, types.Invalid))})
		}
		if form := c.info.Types.Underlying(p.Type); p.Ident != 0 && c.info.Funcs[p.Func].Pkg == c.at && c.info.Types.Kind(p.Type) == types.KindFunc && by != "argument" {
			d.Help = []string{"if " + to + " calls " + by + " at most once, declare the parameter `" + p.Name + " " + sinkWord(p) + c.typeName(c.info.Types.Once(form)) + "`"}
		}
	} else if c.litArg == node && c.argThrough != 0 {
		to := "`" + c.text(c.argThrough) + "`"
		d.Message = name + " cannot be given to " + to + ", which does not promise to call it at most once"
		d.Primary.Text = "this is " + c.a(o.Type)
		d.Related = append(d.Related, diag.Label{Span: c.span(c.argThrough), Text: to + " is " + c.a(c.info.TypeOf[c.argThrough])})
		d.Notes = []string{"a `once func` is called at most once, so the function that is given for it may give away what it captured: a second call would find nothing"}
	}
	c.report(d)
}

// holdsOnce reports whether a type is a `once func`, or an optional of one.
func (c *checker) holdsOnce(t types.Type) bool {
	T := &c.info.Types
	return T.IsOnce(t) || T.Under(t) == types.KindOptional && T.IsOnce(T.Elem(T.Underlying(t)))
}

// onceTaken returns the helps for a `once func` that is called, or given away, where it lies in
// a value that has to stay whole: a place that may hold none gives it up.
func (c *checker) onceTaken(x operand, first string, at string) []string {
	T := &c.info.Types
	maybe := "(" + c.typeName(x.typ) + ")?"
	help := []string{}
	if o := c.info.Objects[x.root]; x.root != 0 && o.Borrow && o.From != 0 && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent {
		// It is a second name for a place, which the function is taken out of.
		of := c.borrowedAt(o.From)
		from, held := c.text(of), c.info.TypeOf[of]
		if held != types.Invalid && T.Under(held) == types.KindOptional {
			return []string{"take the function out of `" + from + "`, which holds none afterwards, in place of borrowing it: `if " + o.Name + " := take(&" + from + ") { ... }`"}
		}
		if held != types.Invalid && T.IsInterface(held) {
			return []string{"leave out the `&`: the function is then taken out of `" + from + "`, and `" + o.Name + "` owns it"}
		}
		if c.tree.Node(of).Kind == syntax.NodeIdent && held != types.Invalid && T.IsOnce(held) {
			return []string{"call `" + from + "` itself: `" + o.Name + "` is another name for it, and a borrow gives nothing away"}
		}
		if held != types.Invalid && !T.IsOnce(held) {
			return help
		}
		return []string{"to take the function out and leave none behind, let `" + from + "` be an optional, `" + maybe + "`, and take it in place of borrowing it: `if " + o.Name + " := take(&" + from + ") { ... }`"}
	}
	if n := c.tree.Node(c.bare(x.node)); n.Kind == syntax.NodeIndex && c.info.TypeOf[n.A] != types.Invalid && T.Under(c.info.TypeOf[n.A]) == types.KindSlice {
		slice := c.text(c.strip(n.A))
		if x.root != 0 && c.tree.Node(c.strip(n.A)).Kind != syntax.NodeSlice {
			help = append(help, "to take the last function out of the slice, write `pop(&"+slice+")`, which yields it as an optional")
		}
		help = append(help, "to take one out at any index and leave none behind, "+first+"let the elements be optionals, `[]"+maybe+"`, and write `take(&"+at+")`")
		return help
	}
	if o := c.info.Objects[x.root]; x.root != 0 && o.Param && o.Mode == types.ModeInout && x.reach == reachField && o.Func >= 0 && !c.info.Funcs[o.Func].Lit {
		help = append(help, "to take the caller's value over, with the function in it, declare the "+c.what(x.root)+" `sink`")
	}
	help = append(help, "to take the function out and leave none behind, "+first+"let the place be an optional, `"+maybe+"`, and write `take(&"+at+")`")
	return help
}

// onceLent reports a parameter that is lent a `once func` for writing: a call would leave
// nothing in the place of the caller.
func (c *checker) onceLent(group int32, t types.Type) {
	g := c.tree.Node(group)
	name := "f"
	if c.tree.ListLen(g.A) > 0 {
		name = c.tree.Name(c.tree.ListAt(g.A, 0))
	}
	form := c.typeName(t)
	c.report(diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "a `once func` cannot be lent for writing: a call would use up what the caller still has",
		Primary: diag.Label{Span: c.modeSpan(group), Text: "with `inout` the variable of the caller holds the function again when this one returns"},
		Related: []diag.Label{{Span: c.span(g.B), Text: "this is " + c.a(t)}},
		Notes:   []string{"a `once func` is called at most once, and the call uses it up, since the function may have given away what it captured"},
		Help: []string{
			"to call the function, declare the parameter `" + name + " " + form + "`, and `" + name + " sink " + form + "` to keep it",
			"to take the function out and leave none behind, let the variable be an optional, `" + name + " inout (" + form + ")?`, and write `take(&" + name + ")`",
		},
	})
}

// withoutOnce returns the plain function type of a `once func`, for a message that says what
// to write where the word cannot stand.
func (c *checker) withoutOnce(t types.Type) types.Type {
	T := &c.info.Types
	return T.Unmarked(T.Promising(T.Underlying(t)))
}
