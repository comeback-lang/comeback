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
// `(mutating func() int)` reads like a result with the name `mutating`.
func (c *checker) markOfResult(name string) int32 {
	if name != "mutating" || c.fn < 0 || c.info.Funcs[c.fn].Decl == 0 {
		return 0
	}
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[c.fn].Decl).B)
	for i := 0; sig.Kind == syntax.NodeSignature && i < c.tree.ListLen(sig.B); i++ {
		r := c.tree.Node(c.tree.ListAt(sig.B, i))
		at := c.strip(r.B)
		if n := c.tree.Node(at); c.tree.ListLen(r.A) == 0 && n.Kind == syntax.NodeFuncType && n.Flag&syntax.FlagMutating != 0 {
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

// namedOnce reports whether one of the variables of a list has the name `once`.
func (c *checker) namedOnce(list []int32) bool {
	for _, obj := range list {
		if c.info.Objects[obj].Name == "once" {
			return true
		}
	}
	return false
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

// usesUp checks a function value that is called, or given to a function that calls it at
// most once, where its type is a `once func`: a literal around it that may run more than
// once cannot do that. doing says what happens to it. Every other function is as it was.
func (c *checker) usesUp(node int32, x operand, doing string) bool {
	if x.root == 0 || !c.info.Types.IsOnce(x.typ) {
		return true
	}
	x.node = c.strip(node)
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
	p := c.info.Objects[c.info.Funcs[fi].GivenFor]
	if p.Ident == 0 || p.Name == "" || p.Name == "_" || p.Func < 0 || c.info.Funcs[p.Func].Pkg != c.at || c.info.Types.Under(p.Type) != types.KindFunc {
		return []string{}
	}
	to := c.info.Funcs[p.Func].Name
	if to == "" {
		return []string{}
	}
	form := c.typeName(c.info.Types.Once(c.info.Types.Underlying(p.Type)))
	return []string{"if `" + to + "` calls `" + p.Name + "` at most once, declare the parameter `" + p.Name + " " + sinkWord(p) + form + "`: a literal that is given for it may give away what it captured"}
}

// onceInstead returns the help for a function literal that a variable is declared with, which
// could give away what it captured where a function that calls it once is given the literal
// itself.
func (c *checker) onceInstead() []string {
	fi := c.fn
	for fi >= 0 && c.info.Funcs[fi].Once {
		fi = c.info.Funcs[fi].Outer
	}
	if fi < 0 || !c.info.Funcs[fi].Held {
		return []string{}
	}
	return []string{"a literal that is written as the argument for a parameter declared `once func` may give away what it captured"}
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

// onceElsewhere reports a type `once func(...)` that is not the type of a parameter. where is
// the entry of a list of parameters or of results that has the type, or 0.
func (c *checker) onceElsewhere(node int32, where int32) {
	n := c.tree.Node(node)
	word := n.Span
	word.End = word.Start + len("once")
	d := diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: "`once func` is supported only as the type of a parameter",
		Primary: diag.Label{Span: word, Text: "not supported by this version of cb here"},
		Notes:   []string{"`once` is a promise of the function that has the parameter: it calls the function it is given at most once. The parameter is written in the default mode or with `sink`, without `...`"},
		Help:    []string{"for a function that is kept and called any number of times, write `mutating func` where it may change what it captured, and `func` where it does not"},
	}
	if w := c.tree.Node(where); where != 0 && w.Flag&syntax.FlagVariadic != 0 {
		// The functions of such a parameter are only read, so none is a `mutating func`.
		d.Help = []string{"for functions that are called any number of times and change nothing they captured, write `func`"}
	} else if text := c.tree.File.Text; where != 0 && c.tree.ListLen(w.A) == 0 && word.Start > 0 && text[word.Start-1] == '(' {
		// `func f() (once func() int)`: in Go a result with the name `once`.
		plain := unmarked(c.text(node))
		d.Notes = append(d.Notes, "in front of `func`, `once` is a word of the language, so `once "+plain+"` is a type here, and the result has no name")
		d.Help = append(d.Help, "for a result with a name, take another one, as in `f "+plain+"`")
	}
	c.report(d)
}

// onceBound reports a type parameter that would stand for a `once func`, and reports whether
// there is one. A value of a type parameter can be kept in a field or a slice, and what is kept
// can be called again: nothing would count the calls. blame has, for each type parameter, the
// node that says what it stands for. asked has the type that the node is needed as, where that
// is known, and is empty where the caller knows none: a function type in which the word stands
// is then met by a literal that has it too, and one with the type parameter in its place by a
// literal that has the plain type. A package that comes with cb may keep one: it counts itself.
func (c *checker) onceBound(d genericDecl, blame []int32, bound []types.Type, asked []types.Type) bool {
	for k, t := range bound {
		if !c.info.Types.IsOnce(t) || c.partOfCb(blame[k]) {
			continue
		}
		name, plain := "`"+c.typeName(d.params[k])+"`", c.typeName(c.withoutOnce(t))
		help := "write `" + plain + "` in its place, and hand that on: every function can be given for a `once func`"
		if k < len(asked) {
			if form := c.takesOnly(asked[k], d.params, bound); form != "" {
				help = "give a function literal of the type `" + form + "`, and call the function in it: every function can be given for a `once func`"
			}
		}
		c.report(diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: name + " cannot stand for `" + c.typeName(t) + "`, which is supported only as the type of a parameter",
			Primary: diag.Label{Span: c.span(blame[k]), Text: "with this, " + name + " would be `" + c.typeName(t) + "`"},
			Related: []diag.Label{{Span: c.span(d.idents[k]), Text: name + " is declared here"}},
			Notes:   []string{"a value of a type parameter can be kept, and a function that is kept can be called again; a `once func` is called at most once"},
			Help:    []string{help},
		})
		return true
	}
	return false
}

// takesOnly returns the function type t as it is written, without its results, for a literal that
// is given for it, or "" where t is no function type. params are replaced in it by what they are
// bound to, and a `once func` among that by its plain type.
func (c *checker) takesOnly(t types.Type, params []types.Type, bound []types.Type) string {
	T := &c.info.Types
	for {
		if T.IsParam(t) && T.Core(t) != types.Invalid {
			t = T.Core(t)
		} else if T.Under(t) == types.KindOptional {
			t = T.Elem(T.Underlying(t))
		} else {
			break
		}
	}
	if T.Under(t) != types.KindFunc {
		return ""
	}
	to := []types.Type{}
	for _, b := range bound {
		if T.IsOnce(b) {
			b = c.withoutOnce(b)
		}
		to = append(to, b)
	}
	t = T.Promising(T.Underlying(t))
	in, modes, wholes := []types.Type{}, []types.Mode{}, []bool{}
	for i := range T.Count(t) {
		in = append(in, T.Subst(T.At(t, i), params, to))
		modes = append(modes, T.ParamMode(t, i))
		wholes = append(wholes, T.ParamWhole(t, i))
	}
	return c.typeName(T.Func(in, modes, wholes, T.Variadic(t), T.Tuple([]types.Type{})))
}

// withoutOnce returns the plain function type of a `once func`, for a message that says what
// to write where the word cannot stand.
func (c *checker) withoutOnce(t types.Type) types.Type {
	T := &c.info.Types
	return T.Unmarked(T.Promising(T.Underlying(t)))
}
