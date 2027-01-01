package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds function values: function types, function literals and what they
// capture, method values, and calls through a value.
//
// A function literal borrows what it captures in the positions where that is known to
// be safe: called where it is written, passed for a function parameter in the default
// mode, or held in a local variable that is only ever called or lent that way. In
// every other position it escapes, and owns what it captured: copy types by copy, move
// types by move.

// Capture is a place of the function around a literal that the literal uses: a
// variable, or a field of one through structs only.
type Capture struct {
	Obj  int32      // the variable
	Node int32      // the first use of the place in the literal
	Type types.Type // the type of the place
	// Part is set for a value with a cleanup method that a literal which escapes takes
	// whole because it uses a part of it: the first such part.
	Part int32
	// Lent is set for a place of the parameter that the `from` clause of the function
	// around the literal names, in a literal which that function returns: the literal
	// owns everything else it captured, and borrows this.
	Lent bool
	// Given is set for a place that the literal gives away. The literal takes it over where
	// it is written: see Func.Once. Gave is where it does so first.
	Given bool
	Gave  int32
	// Led is set for a variable that the body of a loop over a function gives another place to
	// borrow, or other elements to look at: the name by which it does so first. LedToWrite is set
	// with it where the program may write through the variable in the loop or after it.
	Led        int32
	LedToWrite bool
}

// How the function value that is about to be checked is used.
const (
	useStored uint8 = iota // anything but the three below: it escapes
	useCalled              // called where it is written
	useLent                // passed for a function parameter or a receiver in the default mode
	useHeld                // the value of a new local variable
	// useReturned is the value of a `return` in a function that is declared with
	// `from`: what it borrows from the parameter of the clause, it may keep borrowing.
	useReturned
	// useGiven is the argument for the `sink` parameter that the `from` clause of an
	// adapter names: the function takes it over, with whatever it borrows from.
	useGiven
	// useDropped is the value of an expression statement, and what is given to
	// `_`: it is dropped where it is made.
	useDropped
	// useStarted is the function that a `go` statement starts: a goroutine calls it, and
	// owns it.
	useStarted
)

// toCall reports whether a use is a call, now or by a goroutine.
func toCall(use uint8) bool {
	return use == useCalled || use == useStarted
}

// expect says how the function value at a node is used, for the check of that node.
func (c *checker) expect(node int32, use uint8) {
	c.useNode, c.useKind = c.strip(node), use
}

// usedAs returns how the function value at a node is used.
func (c *checker) usedAs(node int32) uint8 {
	if c.useNode != 0 && c.useNode == c.strip(node) {
		return c.useKind
	}
	return useStored
}

// signatureOf records the function that calls through a value of a function type are
// checked against: the first function, literal or type that was written with it.
func (c *checker) signatureOf(sig types.Type, fi int32) {
	if sig == types.Invalid {
		return
	}
	if _, known := c.funcOf[sig]; !known {
		c.funcOf[sig] = fi
	}
}

// signatureFor returns the function that calls through a value of a function type
// are checked against. A function type that the program writes nowhere, as the type
// `func(int) string` that the type arguments of `Map[int, string]` make of `func(T) U`,
// gets one from the type itself, with parameters and results that have no names.
func (c *checker) signatureFor(sig types.Type) (int32, bool) {
	T := &c.info.Types
	if fi, known := c.funcOf[sig]; known {
		return fi, true
	}
	if sig == types.Invalid || T.Kind(sig) != types.KindFunc {
		return 0, false
	}
	fi := c.shaped(sig)
	c.funcOf[sig] = fi
	return fi, true
}

// shaped makes a function that is declared nowhere of a function type: its parameters
// and results are those of the type, without names, and a parameter that the type
// lends for reading only is one that the function may not call.
func (c *checker) shaped(sig types.Type) int32 {
	T := &c.info.Types
	fi := int32(len(c.info.Funcs))
	obj := c.add(Object{Kind: ObjFunc, Func: fi, Type: sig, state: resolved})
	f := Func{Object: obj, Abstract: true, Value: true, Outer: -1, Pkg: c.at, File: c.file, Sig: sig, Params: []int32{}, Results: []int32{}}
	params := []int32{}
	for i := 0; i < T.Count(sig); i++ {
		params = append(params, c.add(Object{Kind: ObjVar, Type: T.At(sig, i), Func: fi, Param: true, Mode: T.ParamMode(sig, i), Whole: T.ParamWhole(sig, i), NoCall: T.ParamReads(sig, i), state: resolved}))
	}
	f.Params = params
	values := []types.Type{}
	list := T.Results(sig)
	for i := 0; i < T.Count(list); i++ {
		values = append(values, T.At(list, i))
	}
	if len(values) == 1 && T.Kind(values[0]) == types.KindResult {
		whole := values[0]
		f.Fails, f.Err = true, T.Err(whole)
		values = []types.Type{T.Value(whole)}
		if T.Kind(values[0]) == types.KindTuple {
			values = []types.Type{}
			for i := 0; i < T.Count(T.Value(whole)); i++ {
				values = append(values, T.At(T.Value(whole), i))
			}
		}
	}
	results := []int32{}
	for _, t := range values {
		results = append(results, c.add(Object{Kind: ObjVar, Type: t, Func: fi, Result: true, state: resolved}))
	}
	f.Results = results
	c.info.Funcs = append(c.info.Funcs, f)
	return fi
}

// methodAs names a method of an interface type as type arguments made it: the
// declaration the program wrote, and the signature the method has now.
type methodAs struct {
	decl int32
	sig  types.Type
}

// methodFor returns the function that uses of a method of an interface type are
// checked against. That is the declaration the program wrote, unless the type was made
// by type arguments: `interface{ Put(x A) }` in a function with the type parameter `A`
// becomes `interface{ Put(int) }` in an instance, and that type is the one the program
// may also write, or reach through a value, where no `A` is known. Such a method gets
// a function of its own from its signature, with the names of the declaration.
func (c *checker) methodFor(m types.IMethod) int32 {
	if m.Func < 0 || int(m.Func) >= len(c.info.Funcs) || c.info.Funcs[m.Func].Sig == m.Sig || c.info.Types.Kind(m.Sig) != types.KindFunc {
		return m.Func
	}
	key := methodAs{decl: m.Func, sig: m.Sig}
	if fi, known := c.methodOf[key]; known {
		return fi
	}
	like := c.info.Funcs[m.Func]
	fi := c.shaped(m.Sig)
	made := c.info.Funcs[fi]
	// What a message shows of the method is where the program wrote it.
	made.Value, made.Decl, made.Name, made.Unsafe, made.Pkg, made.File = false, like.Decl, like.Name, like.Unsafe, like.Pkg, like.File
	c.info.Objects[made.Object].Name, c.info.Objects[made.Object].Ident = like.Name, c.info.Objects[like.Object].Ident
	if len(like.Params) == len(made.Params) {
		for i, p := range like.Params {
			c.info.Objects[made.Params[i]].Name, c.info.Objects[made.Params[i]].Ident = c.info.Objects[p].Name, c.info.Objects[p].Ident
		}
	}
	if like.Recv != 0 {
		o := c.info.Objects[like.Recv]
		o.Func = fi
		made.Recv = c.add(o)
	}
	c.info.Funcs[fi] = made
	c.methodOf[key] = fi
	return fi
}

// adopt gives the methods of an interface type the functions they are checked
// against (see methodFor), so that every later reader of the type finds them.
func (c *checker) adopt(x types.Type) {
	T := &c.info.Types
	if x == types.Invalid || T.Under(x) != types.KindInterface {
		return
	}
	for i := 0; i < T.NumIMethods(x); i++ {
		if m := T.IMethod(x, i); c.methodFor(m) != m.Func {
			T.SetIMethodFunc(x, i, c.methodFor(m))
		}
	}
}

// adoptAll does the same for every interface type the checker made, before the
// program is lowered: what follows reads the declarations from the types.
func (c *checker) adoptAll() {
	for x := 0; x < c.info.Types.NumTypes(); x++ {
		c.adopt(types.Type(x))
	}
}

// through returns a selection of a method that an interface asks for with the function
// the use is checked against. on is the type the method was looked up in.
func (c *checker) through(sel types.Selection, on types.Type) types.Selection {
	if sel.Kind != types.InterfaceSel {
		return sel
	}
	if fi := c.methodFor(sel.Asked); fi != sel.Asked.Func {
		sel.Asked.Func = fi
		if sel.Promoted() {
			on = sel.Recv // the interface type that on embeds
		}
		c.adopt(on)
	}
	return sel
}

// funcType resolves `func(...) ...` written as a type.
func (c *checker) funcType(node int32) types.Type {
	fi := int32(len(c.info.Funcs))
	obj := c.add(Object{Kind: ObjFunc, Func: fi})
	c.info.Funcs = append(c.info.Funcs, Func{Decl: node, Object: obj, Abstract: true, Value: true, Outer: -1, Pkg: c.at, File: c.file})
	c.signature(fi)
	if !c.sound(fi) {
		return types.Invalid
	}
	sig := c.info.Funcs[fi].Sig
	if c.info.Types.HasDots(sig) && c.dotsAt != node {
		c.dotsElsewhere(node)
		return types.Invalid
	}
	c.signatureOf(sig, fi)
	if c.tree.Node(node).Flag&syntax.FlagOnce != 0 {
		return c.info.Types.Once(sig)
	}
	if c.tree.Node(node).Flag&syntax.FlagMutating != 0 {
		return c.info.Types.Mutating(sig)
	}
	return sig
}

// within reports whether a function is a given function or a literal inside it.
func (c *checker) within(fi int32, outer int32) bool {
	for fi >= 0 {
		if fi == outer {
			return true
		}
		if !c.info.Funcs[fi].Lit {
			return false
		}
		fi = c.info.Funcs[fi].Outer
	}
	return false
}

// captured reports whether a variable belongs to a function around the literal that is
// being checked.
func (c *checker) captured(obj int32) bool {
	if obj == 0 || c.fn < 0 || !c.info.Funcs[c.fn].Lit {
		return false
	}
	o := c.info.Objects[obj]
	return o.Kind == ObjVar && o.Func != -1 && o.Func != c.fn
}

// frame is the state of the function whose body is being checked, kept while the body
// of a literal inside it is checked.
type frame struct {
	fn        int32
	targets   []target
	labels    []label
	pending   string
	fallOK    int32
	skipUse   int32
	appendFor int32
	appendTo  int32
	appendSt  int32
	orStmt    int32
	orWhole   int32
	orOperand int32
	caseNode  int32
	caseTag   int32
	ampFor    int32
	unwrapOf  int32
	written   []int32
	self      string
	comm      int32
	sending   offer
}

func (c *checker) enter(fi int32) frame {
	f := frame{c.fn, c.targets, c.labels, c.pending, c.fallOK, c.skipUse, c.appendFor, c.appendTo, c.appendStmt, c.orStmt, c.orWhole, c.orOperand, c.caseNode, c.caseTag, c.ampFor, c.unwrapOf, c.written, c.selfName, c.comm, c.sending}
	c.fn, c.targets, c.labels, c.pending = fi, []target{}, []label{}, ""
	c.fallOK, c.skipUse, c.appendFor, c.appendTo, c.appendStmt = 0, 0, 0, 0, 0
	c.orStmt, c.orWhole, c.orOperand, c.caseNode, c.caseTag, c.ampFor, c.unwrapOf = 0, 0, 0, 0, 0, 0, 0
	c.written = []int32{}
	c.comm, c.sending = 0, offer{}
	return f
}

func (c *checker) leaveFunc(f frame) {
	c.fn, c.targets, c.labels, c.pending = f.fn, f.targets, f.labels, f.pending
	c.fallOK, c.skipUse, c.appendFor, c.appendTo, c.appendStmt = f.fallOK, f.skipUse, f.appendFor, f.appendTo, f.appendSt
	c.orStmt, c.orWhole, c.orOperand, c.caseNode, c.caseTag, c.ampFor, c.unwrapOf = f.orStmt, f.orWhole, f.orOperand, f.caseNode, f.caseTag, f.ampFor, f.unwrapOf
	c.written, c.selfName = f.written, f.self
	c.comm, c.sending = f.comm, f.sending
}

// funcLit checks a function literal: its signature, its body in the scope it is
// written in, and what it captures.
func (c *checker) funcLit(node int32) operand {
	n := c.tree.Node(node)
	if n.Flag&syntax.FlagLoop != 0 {
		return c.loopBody(node)
	}
	use := c.usedAs(node)
	c.useNode = 0
	fi := int32(len(c.info.Funcs))
	obj := c.add(Object{Kind: ObjFunc, Func: fi})
	wanted := types.Invalid
	if c.wantLit == node+1 {
		wanted = c.wantType
	}
	given := int32(0)
	if c.litArg == node {
		given = c.argFor
	}
	promised, mayGive := c.promisedOnce(node, use, wanted)
	c.info.Funcs = append(c.info.Funcs, Func{Decl: node, Object: obj, Lit: true, Outer: c.fn, Wanted: wanted, Once: mayGive, Undecided: mayGive && !promised, Held: use == useHeld, Deferred: c.deferring == node, Started: use == useStarted || c.startedBy(given), Gives: []int32{}, GivenFor: given, Pkg: c.at, File: c.file})
	c.onceArg, c.litArg = 0, 0
	c.signature(fi)
	if c.wantLit == node+1 {
		c.shapeLit(fi, c.fromLit(fi, c.wantType, c.wantOpen), c.wantFor)
	}
	c.wantLit = 0
	writes := len(c.litWrites)
	saved := c.enter(fi)
	c.open()
	f := c.info.Funcs[fi]
	for _, p := range f.Params {
		c.declare(p)
	}
	for _, r := range f.Results {
		c.declare(r)
	}
	c.collectLabels(n.C)
	c.stmtList(c.tree.Node(n.C).A)
	// Every place the borrows of the literal are given is known now: what its writes
	// reach decides whether it is a `mutating func`.
	c.followAgain(writes)
	c.ends(fi)
	c.closeScope()
	c.leaveFunc(saved)
	if c.fn < 0 || !c.info.Funcs[c.fn].Lit {
		// The outermost literal is done: nothing around it follows its writes again.
		c.litWrites = []litWrite{}
	}
	c.captures(fi)
	c.usesOne(fi)
	if !c.sound(fi) {
		return invalid()
	}
	sig := c.info.Funcs[fi].Sig
	c.signatureOf(sig, fi)
	if c.info.Funcs[fi].Mutates {
		sig = c.info.Types.Mutating(sig)
	}
	if len(c.info.Funcs[fi].Gives) > 0 {
		sig = c.info.Types.Once(sig)
	} else if !promised {
		c.info.Funcs[fi].Once = false // it may be called again
	}
	switch use {
	case useStored, useGiven, useStarted:
		c.escape(fi, node)
	case useReturned:
		c.escapeBy(fi, node, true)
	case useHeld:
		c.heldLit = fi + 1
	}
	return operand{mode: modeValue, typ: sig}
}

// expecting says that node is read where the type t is expected by what, which a message
// can name, as in "parameter `g` of `Each[Step]`". It matters when node is a function
// literal and t a function type: see shapeLit.
func (c *checker) expecting(node int32, t types.Type, open []types.Type, what string) {
	c.wantLit = 0
	if inner := c.strip(node); t != types.Invalid && c.tree.Node(inner).Kind == syntax.NodeFuncLit {
		c.wantLit, c.wantType, c.wantOpen, c.wantFor = inner+1, t, open, what
	}
}

// onlyTheWord adds, to a message on a value of the wrong type, what is the matter when
// the two types are written alike apart from the word `mutating` somewhere inside
// them. That happens where the type that is expected was made by a type argument: a
// function type put where a declaration wrote a type parameter is the plain type, and
// the same function type written as the type of a parameter is a `mutating func`. No
// type that a program writes is then the type that is expected; a literal that leaves
// its type out takes it.
func (c *checker) onlyTheWord(d *diag.Diagnostic, node int32, target types.Type) {
	found := c.info.TypeOf[c.strip(node)]
	if found == types.Invalid || target == types.Invalid {
		return
	}
	a, b := c.typeName(found), c.typeName(target)
	if T := &c.info.Types; c.onceApart(d, c.typeName(T.Underlying(found)), c.typeName(T.Underlying(target))) {
		return
	}
	if a == b || strings.ReplaceAll(a, "mutating ", "") != strings.ReplaceAll(b, "mutating ", "") {
		return
	}
	if c.promised(target, found) != types.Invalid || c.info.Types.Widens(found, target) {
		// The word differs at the top, where what the promise allows says what is
		// wrong, and no type argument need have put the plain type there.
		return
	}
	d.Notes = append(d.Notes, "the two types differ only in the word `mutating`: a function type that is written as the type of a parameter is a `mutating func`, and one that a type argument puts where a declaration wrote a type parameter is the plain function type, which promises that a call changes nothing")
	lit := c.tree.Node(c.strip(node))
	if lit.Kind == syntax.NodeCompositeLit && lit.A != 0 {
		d.Help = append(d.Help, "leave the type of the literal out, as in `{ ... }`: it then takes the type that is expected here")
	}
	if lit.Kind != syntax.NodeFuncLit {
		// A literal function is told to drop the word; for any other value the type
		// has to be one that the program can write.
		d.Help = append(d.Help, "a function type with a name is one type wherever it is written: declare it, as in `type Visit func(int) int`, and use the name as the type argument and in the types that are written")
	}
}

// expects is expecting for a value that no call takes: a variable that is declared with
// a type, an assignment, a result, a field or an element of a literal, an element that
// `append` adds. The type is known as it is written, and no type parameter of a call
// waits to be said.
func (c *checker) expects(node int32, t types.Type, what string) {
	c.forNode, c.forType, c.forWhat = c.strip(node), t, what
	c.expecting(node, t, []types.Type{}, what)
}

// expected makes of a function with type parameters, used where a function type is
// expected by what, the instance that the type asks for, as instanceFor does for an
// argument of a call. It reports whether x can be looked at further: any other
// operand, and any other type that is expected, is left as it is.
func (c *checker) expected(x *operand, target types.Type, what string) bool {
	T := &c.info.Types
	if x.mode != modeFunc || x.obj == 0 || target == types.Invalid {
		return true
	}
	fi := c.info.Objects[x.obj].Func
	if fi < 0 || !c.info.Funcs[fi].Template() {
		return true
	}
	w := T.Underlying(target)
	if T.Kind(w) == types.KindOptional {
		w = T.Underlying(T.Elem(w))
	}
	if T.Kind(w) != types.KindFunc {
		// No function type: the function is no value without its type arguments,
		// which is said as everywhere else.
		return true
	}
	return c.instanceFor(x, target, []types.Type{}, what, false)
}

// wordWritten adds, to a message on a function literal of the wrong type, the
// parameters that the literal writes `mutating func` where the type that is expected
// has the function type without the word: the literal would have taken the plain
// type, had it not written the word (see shapeLit).
func (c *checker) wordWritten(d *diag.Diagnostic, node int32, target types.Type) {
	T := &c.info.Types
	lit := c.strip(node)
	if c.tree.Node(lit).Kind != syntax.NodeFuncLit || target == types.Invalid {
		return
	}
	w := T.Underlying(target)
	if T.Kind(w) == types.KindOptional {
		w = T.Underlying(T.Elem(w))
	}
	if T.Kind(w) != types.KindFunc {
		return
	}
	w = T.Promising(w)
	for fi := range c.info.Funcs {
		f := c.info.Funcs[fi]
		if !f.Lit || f.Decl != lit || len(f.Params) != T.Count(w) {
			continue
		}
		for i, p := range f.Params {
			o := c.info.Objects[p]
			wi := T.At(w, i)
			if o.Type == types.Invalid || wi == types.Invalid || o.Mode != types.ModeDefault || T.ParamMode(w, i) != types.ModeDefault {
				continue
			}
			if c.sameButWord(T.Unmarked(o.Type), T.Unmarked(wi)) {
				d.Help = append(d.Help, "the parameter `"+c.asWritten(p)+"` is given a `"+c.typeName(wi)+"`, a function that changes nothing it captured: write its type without `mutating`, and the literal is of the type that is expected")
			}
		}
	}
}

// readParam returns the parameter of a function literal that is lent to it for reading
// only (see shapeLit) and that obj is, or that obj is a borrow of; 0 when obj is
// neither.
func (c *checker) readParam(obj int32) int32 {
	o := c.info.Objects[obj]
	if o.Borrow && !o.Param && o.Source != 0 {
		obj = o.Source
		o = c.info.Objects[obj]
	}
	if o.Param && o.NoCall && o.Func >= 0 && c.litFor[o.Func] != "" {
		return obj
	}
	return 0
}

// readsOnly adds, to a message on a call through a parameter of a function literal that
// took the reading of the function type it was expected as, where the parameter is,
// why it is only read and what to do. o is the parameter, with its name as written.
func (c *checker) readsOnly(d *diag.Diagnostic, o Object) {
	what := c.litFor[o.Func]
	d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a parameter of a function literal that is passed for " + what}}
	d.Notes = append(d.Notes, "the type of "+what+" comes from a function that is written with a type parameter where `"+o.Name+"` is "+c.a(o.Type)+". Code that is written for every type only reads a value of that type, and promises so to whoever calls it; the function that is passed keeps the promise, so it may not call what it is given")
	d.Help = []string{"where the functions have to be called, do it in a function whose parameter is written with the type itself, such as `" + o.Name + " " + c.typeName(o.Type) + "`, and not with a type parameter"}
	if T := &c.info.Types; T.Kind(o.Type) == types.KindParam {
		d.Help = []string{"where the functions have to be called, do it where the constraint says that they are functions: in the body of the function that declares the type parameter, or in one whose type parameter has the same constraint"}
	}
}

// fromLit returns the function type want, which is expected of the literal fi, with the
// type parameters that nothing has said yet (open) replaced by what the parameters of
// the literal say they are. A literal that is written before the argument that says a
// type parameter says it itself, and what it says is fixed as every type that is
// compared as written is; so the type that the instance will have for the literal is
// known here, and the literal is shaped for it as for a type that was known before.
// The parameter that is written `f func(int)` says the plain type that it writes.
//
// Where an argument that comes later says another type, the call is refused as for
// any two arguments that disagree. The literal is then checked for a type that no
// instance has, which costs nothing: what it was shaped for is the stricter reading.
func (c *checker) fromLit(fi int32, want types.Type, open []types.Type) types.Type {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	if len(open) == 0 || f.Sig == types.Invalid || !T.Mentions(want) {
		return want
	}
	w := T.Underlying(want)
	if T.Kind(w) == types.KindOptional {
		w = T.Underlying(T.Elem(w))
	}
	if T.Kind(w) != types.KindFunc || T.Count(w) != len(f.Params) {
		return want
	}
	bound, fixed := nothingSaid(len(open))
	// A parameter that writes its type in full says it first: one that is written
	// `f func(int)` says the plain type only where no other parameter says more.
	for _, plain := range []bool{false, true} {
		for i, p := range f.Params {
			o := c.info.Objects[p]
			wi, have := T.At(w, i), o.Type
			if have == types.Invalid || wi == types.Invalid || !T.Mentions(wi) || c.saidPlain(p) != plain {
				continue
			}
			if plain && T.Kind(have) == types.KindOptional {
				have = T.Optional(T.Promising(T.Elem(have)))
			} else if plain {
				have = T.Promising(have)
			}
			before, was := types.CopyOf(bound), copyFlags(fixed)
			if !T.Unify(wi, have, open, bound, fixed, false) {
				for k := range bound {
					bound[k], fixed[k] = before[k], was[k]
				}
			}
		}
	}
	from, to := []types.Type{}, []types.Type{}
	for k, p := range open {
		if bound[k] != types.Invalid {
			from, to = append(from, p), append(to, bound[k])
		}
	}
	return T.Subst(want, from, to)
}

// shapeLit gives the parameters of a function literal what the function type that is
// expected where the literal is written says about them, wherever the two are written
// alike. Two things about a parameter have no spelling, so that a literal could never
// be of a type that says them:
//
//   - That a function of the type only reads the parameter (the mark that type
//     arguments make, see types.Reading). The parameter of the literal is then lent
//     for reading only, and the body may not call it.
//   - That a parameter in the default mode is a function that changes nothing it
//     captured: `f func(int)` written as a parameter is a `mutating func(int)`, and
//     a type argument put where a template wrote a type parameter is the plain type.
//     The parameter of the literal is then of the plain type, unless the literal
//     writes the word `mutating` itself.
//
// Everything else about the literal stays as it is written, and a literal that is not
// written alike is refused where it is passed, as before.
func (c *checker) shapeLit(fi int32, want types.Type, what string) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	w := T.Underlying(want)
	if T.Kind(w) == types.KindOptional {
		// An optional callback: the literal is wrapped for it.
		w = T.Underlying(T.Elem(w))
	}
	w = T.Promising(w)
	if f.Sig == types.Invalid || T.Kind(w) != types.KindFunc || T.Count(w) != len(f.Params) || T.Variadic(w) != T.Variadic(f.Sig) {
		return
	}
	ptypes, modes, wholes, reads := []types.Type{}, []types.Mode{}, []bool{}, []bool{}
	took := false
	for i, p := range f.Params {
		o := c.info.Objects[p]
		wi := T.At(w, i)
		read := false
		if o.Type != types.Invalid && wi != types.Invalid && T.ParamMode(w, i) == o.Mode && o.Mode == types.ModeDefault {
			if alike := T.Unmarked(o.Type) == T.Unmarked(wi); o.Type != wi && (alike || (c.saidPlain(p) && c.sameButWord(T.Unmarked(o.Type), T.Unmarked(wi)))) {
				// Written alike: the parameter is of the type that is expected,
				// which is the type of every value the literal is called with.
				o.Type = wi
				c.info.TypeOf[o.Ident] = wi
				took = true
			}
			if o.Type == wi && T.ParamReads(w, i) {
				o.NoCall, read, took = true, true, true
			}
			c.info.Objects[p] = o
		}
		ptypes = append(ptypes, o.Type)
		modes = append(modes, o.Mode)
		wholes = append(wholes, o.Whole)
		reads = append(reads, read)
	}
	if !took {
		return
	}
	c.info.Funcs[fi].Sig = T.Reading(T.Func(ptypes, modes, wholes, T.Variadic(f.Sig), T.Results(f.Sig)), reads)
	c.litFor[fi] = what
}

// saidPlain reports whether a parameter is written with a function type, or an
// optional of one, that does not have the word `mutating`: the type of such a
// parameter in the default mode is a `mutating func` by the rule on parameters, not
// by what the program wrote.
func (c *checker) saidPlain(param int32) bool {
	group, known := c.paramGroup[c.info.Objects[param].Ident]
	if !known {
		return false
	}
	node := c.strip(c.tree.Node(group).B)
	if n := c.tree.Node(node); n.Kind == syntax.NodeOptionalType {
		node = c.strip(n.A)
	}
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeFuncType && n.Flag&(syntax.FlagMutating|syntax.FlagOnce) == 0
}

// sameButWord reports whether the type have, of a parameter in the default mode, is
// the type want with the word `mutating` that the rule on parameters adds: for a
// function type, and for an optional of one.
func (c *checker) sameButWord(have types.Type, want types.Type) bool {
	T := &c.info.Types
	if T.Kind(want) == types.KindOptional && T.Kind(have) == types.KindOptional {
		have, want = T.Elem(have), T.Elem(want)
	}
	return T.Kind(want) == types.KindFunc && !T.IsMutating(want) && have == T.Mutating(want)
}

// captures finds the places of the functions around a literal that its body uses. A
// literal captures the places it uses, field by field, not whole variables.
func (c *checker) captures(fi int32) {
	list := []Capture{}
	seen := map[string]bool{}
	c.capturesIn(c.info.Funcs[fi].Decl, fi, &list, seen)
	f := c.info.Funcs[fi]
	for _, node := range f.Gives {
		at, found := c.capturedFor(node, fi), false
		for i := range list {
			if c.placeKey(list[i].Node) == c.placeKey(at) {
				if !list[i].Given {
					list[i].Gave = node
				}
				list[i].Given, found = true, true
			}
		}
		if obj := c.capturePath(at, fi); !found && obj != 0 {
			// A literal inside this one takes the place whole, of which the program names
			// only a part.
			list = append(list, Capture{Obj: obj, Node: at, Type: c.info.TypeOf[at], Given: true, Gave: node})
		}
	}
	for _, node := range f.Leads {
		for i := range list {
			if list[i].Obj == c.info.Ref[node] && list[i].Led == 0 && c.tree.Node(c.bare(list[i].Node)).Kind == syntax.NodeIdent {
				list[i].Led = node
			}
		}
	}
	f.Captures = list
	c.info.Funcs[fi] = f
}

func (c *checker) capturesIn(node int32, fi int32, list *[]Capture, seen map[string]bool) {
	if c.tree.Node(node).Kind == syntax.NodeFrom {
		return // the clause of a type or of a literal names a parameter of its own
	}
	if obj := c.capturePath(node, fi); obj != 0 {
		if key := c.placeKey(node); !seen[key] {
			seen[key] = true
			*list = append(*list, Capture{Obj: obj, Node: node, Type: c.info.TypeOf[node]})
		}
		return
	}
	n, children := c.tree.Node(node), c.tree.Children(node)
	switch n.Kind {
	case syntax.NodeGo, syntax.NodeGoValue:
		// The goroutine is given what its method is called on, as the program writes it.
		children = c.tree.Children(c.strip(n.A))
	case syntax.NodeCall:
		if on := c.promotedOn(n.A, fi); on != 0 {
			children[0] = on
		}
	case syntax.NodeRange:
		// The loop calls the method that it ranges over.
		if on := c.promotedOn(n.B, fi); on != 0 {
			for i := range children {
				if children[i] == n.B {
					children[i] = on
				}
			}
		}
	case syntax.NodeSelector:
		// A method value that is only called or lent borrows as a call does. One that is kept owns
		// what the program names.
		if on := c.promotedOn(node, fi); on != 0 && c.info.Aux[node] == ValueLent {
			children[0] = on
		}
	}
	for _, child := range children {
		c.capturesIn(child, fi, list, seen)
	}
}

// promotedOn returns the embedded value that a call or a method value in a literal reaches a method
// on, where the program names only the captured place that the value is in, or 0: the method is
// called on that value, and not on all that it is in.
func (c *checker) promotedOn(callee int32, fi int32) int32 {
	at := c.strip(callee)
	n := c.tree.Node(at)
	if n.Kind != syntax.NodeSelector || c.info.Sel[at] == 0 {
		return 0
	}
	sel := c.info.Selections[c.info.Sel[at]]
	t := c.info.TypeOf[n.A]
	if sel.Kind != types.MethodSel || len(sel.Path) == 0 || t == types.Invalid || c.info.Types.Under(t) != types.KindStruct {
		return 0 // through a pointer: the pointer is what is captured
	}
	if c.capturePath(n.A, fi) == 0 {
		return 0
	}
	return c.embeddedIn(at, sel.Path)
}

// embeddedOn returns the type of the embedded value that the selector at reaches a method on, in a
// struct of the type t, or types.Invalid where the method is one of t itself or a pointer is on the way.
func (c *checker) embeddedOn(at int32, t types.Type) types.Type {
	T := &c.info.Types
	if c.info.Sel[at] == 0 || len(c.info.Selections[c.info.Sel[at]].Path) == 0 {
		return types.Invalid
	}
	for _, step := range c.info.Selections[c.info.Sel[at]].Path {
		if T.Under(t) != types.KindStruct {
			return types.Invalid
		}
		t = T.Field(T.Underlying(t), int(step)).Type
	}
	return t
}

// capturePath returns the variable a node is a place of, when the variable belongs to a
// function around the literal and the place is the variable or a field of it through
// structs only; 0 otherwise.
func (c *checker) capturePath(node int32, fi int32) int32 {
	T := &c.info.Types
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		obj := c.info.Ref[node]
		if obj == 0 {
			return 0
		}
		o := c.info.Objects[obj]
		if o.Kind != ObjVar || o.Func == -1 || o.Ident == node || c.within(o.Func, fi) {
			return 0
		}
		return obj
	case syntax.NodeParen:
		return c.capturePath(n.A, fi)
	case syntax.NodeSelector:
		if c.info.Sel[node] == 0 || c.info.Selections[c.info.Sel[node]].Kind != types.FieldSel {
			return 0
		}
		if t := c.info.TypeOf[n.A]; t == types.Invalid || T.Under(t) != types.KindStruct {
			return 0 // through a pointer: the pointer is what is captured
		}
		if _, lent := c.borrowingField(node); lent {
			return 0 // what a view borrows is reached through the view
		}
		return c.capturePath(n.A, fi)
	}
	return 0
}

// escape records that a literal is used where it may outlive the call it is written in,
// and checks what it captured: it owns all of it from here on.
func (c *checker) escape(fi int32, at int32) {
	c.escapeBy(fi, at, false)
}

// escapeBy does the work of escape. returned is set where the literal is the value of
// a `return` in a function that is declared with `from`: what the literal uses of a
// parameter that the clause names it may borrow, where that parameter is lent, and
// take over with its loans, where it is given.
func (c *checker) escapeBy(fi int32, at int32, returned bool) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	if f.Escapes {
		if f.Returned && !returned {
			c.keptBesides(fi, at)
		}
		return
	}
	// What the clause of the function around the literal names.
	named := []Named{}
	if returned && f.Outer >= 0 && len(c.info.Funcs[f.Outer].Results) > 1 {
		returned = false // among several results a function value borrows nothing
	}
	if returned && f.Outer >= 0 {
		named = c.info.Sources(c.info.Funcs[f.Outer])
	}
	f.Escapes, f.EscapesAt, f.Returned = true, at, len(named) > 0
	f.Captures = c.takenWhole(f.Captures)
	for i, cap := range f.Captures {
		// A place of a lent parameter stays where it is; a copy type that is only
		// read is copied, as into any literal that escapes.
		if c.takenHow(named, cap.Obj) == takesPlace && cap.Type != types.Invalid && (c.info.Objects[cap.Obj].Mode == types.ModeInout || !T.IsCopy(cap.Type) || T.HoldsBorrow(cap.Type)) {
			f.Captures[i].Lent = true
		}
	}
	c.info.Funcs[fi] = f
	if !returned && c.returning != 0 && c.returning == c.strip(at) {
		// A literal that is returned from a function without the clause: where it
		// borrows one parameter, the clause is what is missing.
		c.captureFix = c.clauseFor(f.Outer, f.Captures)
	}
	if lends := c.mayBorrow(named); lends != "" {
		c.captureNote = "the `from` clause lets what is returned borrow " + lends + ", and nothing else: every other parameter is lent only while the function runs. Make a value of the function's own before the literal, with `clone`, or take the parameter with `sink`"
		c.captureFix = c.clauseReaching(f.Outer, named, f.Captures)
	}
	note, fix := c.captureNote, c.captureFix
	lit := c.tree.Node(f.Decl)
	keyword := source.Span{Start: lit.Span.Start, End: lit.Span.Start + len("func")}
	why := diag.Label{Span: keyword, Text: "this function literal is stored, returned or given away, so it owns what it captures"}
	if at != f.Decl {
		why = diag.Label{Span: c.span(at), Text: "the function literal is not only called here: it is stored, returned or given away, so it owns what it captures"}
		if c.escapeHow != "" {
			why.Text = c.escapeHow
		}
	}
	fn, around, aroundAt := c.fn, c.started, c.startedAt
	if around == "" {
		c.startedAt = c.going.keyword
	}
	switch to := c.strip(at); {
	case f.Started:
		c.started = "runs"
		if c.going.callee != f.Decl {
			c.startedAt = keyword // no `go` stands here: a function such as `Go` of a WaitGroup starts it
		}
	case around != "":
		c.started = "uses" // by its name, in the literal whose captures are being taken
	case c.going.call != 0 && (to == c.going.callee || c.givenToGoroutine(to)):
		c.started = "is given"
	}
	if c.started != "" {
		why.Text = "a goroutine " + c.started + " this function literal, and may run on when the function around it has returned, so the literal owns what it captures"
		c.info.Funcs[fi].Shipped = !f.Started
	}
	c.fn = f.Outer // the captures are taken where the literal is written
	for _, cap := range f.Captures {
		o := c.info.Objects[cap.Obj]
		name := "`" + c.text(cap.Node) + "`"
		key := strconv.Itoa(int(cap.Obj)) + " " + c.text(cap.Node)
		if c.refused[key] {
			// A literal inside this one could not take the place either, and said so.
			continue
		}
		if cap.Lent || c.returning != 0 && c.returning == c.strip(at) && c.clauseTold(cap.Obj, "returned") {
			continue
		}
		how := c.takenHow(named, cap.Obj)
		if len(o.Lenders) > 0 && how == takesNothing {
			// A function value that borrows goes with a literal only where a function
			// with `from` returns the literal, and only as the parameter of its clause.
			c.refused[key] = true
			c.carriedCaptured(cap, f, at, why)
			continue
		}
		if o.Lit != 0 {
			// A literal held in a variable that this one takes with it escapes too.
			c.escape(o.Lit-1, cap.Node)
		}
		c.unbind(cap.Obj, cap.Node)
		c.captureNote, c.captureFix = note, fix
		if how == takesView {
			// What the view has itself: the clause can name that too.
			c.captureNote, c.captureFix = "", c.clauseMarked(f.Outer, cap.Obj)
		}
		switch {
		case cap.Type == types.Invalid:
		case o.Borrow || (o.Window && T.Under(o.Type) == types.KindSlice):
			what := "a borrow"
			if o.Window {
				what = "a window"
			}
			if o.Stands {
				what = "a borrow of a slice that another place owns"
			}
			if o.Param {
				what = "a slice that the caller lent"
			}
			d := diag.Diagnostic{
				Code:    diag.CaptureEscapes,
				Message: c.escaping() + " cannot capture " + name + ", which is " + what,
				Primary: diag.Label{Span: c.span(cap.Node), Text: name + " refers to a value that something else owns"},
				Related: []diag.Label{why},
				Notes:   []string{"a function value that is stored, returned or given away may be called after the function that made it has returned, so it owns everything it captured; a borrow or a window would then outlive what it refers to"},
			}
			if c.started != "" {
				d.Notes = []string{"a goroutine may run on when the function that started it has returned, so it owns everything it uses; a borrow or a window would then outlive what it refers to"}
			}
			if c.cloneable(cap.Type) {
				d.Help = []string{"make a value of its own before the literal, and capture that: `mine := clone(" + c.text(cap.Node) + ")`"}
			}
			if cap.Part != 0 {
				d.Related = append(d.Related, c.usedPart(cap))
				d.Notes = append(d.Notes, takesWhole)
				if copied := c.copiedPart(cap, fi); copied != "" {
					d.Help = []string{"make a copy of what the literal uses of " + name + " before the literal, and use that inside, as in `mine := " + copied + "`"}
				}
			}
			at := c.rootIdent(o.From)
			if src := c.info.Ref[at]; !o.Param && o.From != 0 && at != 0 && (c.takenHow(named, src) == takesPlace || c.takenHow(named, src) == takesView) {
				// The literal may use what the clause names, by the name that it has there.
				from := "`" + c.text(o.From) + "`"
				help := []string{"use " + from + " in the literal, in place of " + name + ": what this function returns borrows from `" + c.info.Objects[src].Name + "`, so the literal may refer to that"}
				help = append(help, d.Help...)
				d.Help = help
			}
			c.refused[key] = true
			c.report(d)
		case T.HoldsBorrow(cap.Type) && len(named) == 0:
			c.refused[key] = true
			c.viewCaptured(cap, name, why, !returned && c.returning != 0 && c.returning == c.strip(at))
		case T.IsCopy(cap.Type):
			// Copied into the function value. What a view borrows goes on to be borrowed,
			// and the ownership checker holds that to the clause.
		default:
			x := operand{mode: modeVar, typ: cap.Type, root: cap.Obj, node: cap.Node, reach: reachWhole}
			if c.tree.Node(c.bare(cap.Node)).Kind != syntax.NodeIdent {
				x.reach = reachField
			}
			if ok, from := c.movable(x); !ok {
				c.refused[key] = true
				if at != f.Decl {
					c.escapesAt = at
				}
				c.partly, c.partCopied = cap, c.copiedPart(cap, fi)
				c.cannotMove(x, capturing, from)
				c.escapesAt, c.partly, c.partCopied = 0, Capture{}, ""
			} else {
				c.gave(x)
			}
		}
	}
	c.fn = fn
	c.captureNote, c.captureFix = "", []diag.Fix{}
	switch wrote := "write " + strconv.Itoa(int(f.writesGlobal)); {
	case f.writesGlobal == 0 || c.refused[wrote]:
		// A literal inside this one that writes the variable said so.
	case c.started != "":
		c.refused[wrote] = true
		c.startedWrites(f, why)
	default:
		c.refused[wrote] = true
		o := c.info.Objects[f.globalWritten]
		o.Name = c.asWritten(f.globalWritten)
		label := "this may run after the program is initialized"
		if through := c.info.Objects[c.info.Ref[c.rootIdent(f.writesGlobal)]]; through.Name != o.Name {
			label = "`" + through.Name + "` borrows from `" + o.Name + "`, and this may run after the program is initialized"
		}
		c.report(diag.Diagnostic{
			Code:    diag.ReadOnly,
			Message: "a function literal that escapes cannot write the package variable `" + o.Name + "`",
			Primary: diag.Label{Span: c.span(f.writesGlobal), Text: label},
			Related: []diag.Label{why},
			Notes:   []string{"package variables are written only while the program is initialized: by their own values and by `init`; a function value that is stored may be called later, wherever it is written"},
			Help:    []string{"compute the value while the program is initialized, or pass the variable to the function as an `inout` parameter"},
		})
	}
	c.started, c.startedAt = around, aroundAt
}

// escaping is how a message names the literal whose captures are checked.
func (c *checker) escaping() string {
	if c.started != "" {
		return "a function literal that a goroutine " + c.started
	}
	return "a function literal that escapes"
}

// How a function literal that a function with a clause returns takes what the clause names.
const (
	takesNothing = iota // the clause does not name the variable
	takesGiven          // the parameter was given to the function, and goes with the literal
	takesPlace          // the literal borrows the variable where it is
	takesView           // the literal holds a view, or a copy of it, and borrows what that borrows
)

// takenHow returns how such a literal takes the variable obj, where named is what the clause names.
func (c *checker) takenHow(named []Named, obj int32) int {
	for _, s := range named {
		o := c.info.Objects[obj]
		switch {
		case s.Obj != obj:
		case o.Mode == types.ModeSink:
			return takesGiven
		case c.info.Types.HoldsBorrow(o.Type) && !s.Self:
			return takesView
		default:
			return takesPlace
		}
	}
	return takesNothing
}

// mayBorrow says what such a literal may borrow, or nothing where it was all given to the function.
func (c *checker) mayBorrow(named []Named) string {
	lent := []string{}
	for _, s := range named {
		name := "`" + c.info.SourceText(s) + "`"
		switch c.takenHow(named, s.Obj) {
		case takesPlace:
			lent = append(lent, name)
		case takesView:
			lent = append(lent, "what "+name+" refers to")
		}
	}
	return list(lent)
}

// viewCaptured reports a function literal that escapes and captures a view. returned is set
// where the literal is returned by a function that has no `from` clause.
func (c *checker) viewCaptured(cap Capture, name string, why diag.Label, returned bool) {
	view := c.viewIn(cap.Type)
	label := name + " refers to values that live elsewhere"
	if view != cap.Type {
		label = name + " may hold " + c.a(view) + ", which refers to values that live elsewhere"
	}
	related := []diag.Label{why}
	related = append(related, c.viewDeclared(view)...)
	d := diag.Diagnostic{
		Code:    diag.CaptureEscapes,
		Message: c.escaping() + " cannot capture " + name + ", which is " + c.a(cap.Type),
		Primary: diag.Label{Span: c.span(cap.Node), Text: label},
		Related: related,
		Notes:   []string{"a function value that is stored, returned or given away may be called after the function that made it has returned, so it owns everything it captured; a view would then outlive what it borrows from"},
		Help:    []string{"read what the literal needs before it, into variables that hold values of their own: a number as it is, and what is lent as a `clone`"},
	}
	if owned, ok := c.ownedForm(view); ok && view == cap.Type {
		d.Help = []string{"make a value that owns its data before the literal, and capture that: `mine := " + c.text(cap.Node) + ".Own()`, which is " + c.a(owned)}
	}
	if c.started != "" {
		d.Notes = []string{"a goroutine may run on when the function that started it has returned, so it owns everything it uses; a view would then outlive what it borrows from"}
	}
	o := c.info.Objects[cap.Obj]
	local := !o.Param && o.Func == c.fn
	if returned && local && c.fn >= 0 && !c.hasLender(c.fn) {
		// What the view borrows belongs to this function.
		d.Help = append(d.Help, "or capture the variable that "+name+" borrows from, which the literal then takes over, and make the view in the literal")
	}
	if own := local && c.clauseFits(c.fn) && c.hasLender(c.fn); returned && (own || len(c.captureFix) > 0) {
		d.Notes = append(d.Notes, "a function with a `from` clause may return a literal that holds a view: the clause names the parameter that the view borrows from, and the caller keeps that in use for as long as it uses the function value")
		if len(c.captureFix) > 0 {
			d.Fixes = append(d.Fixes, c.captureFix...)
			d.Help = []string{}
		} else {
			d.Help = append(d.Help, "or end the signature with `from` and the parameter that "+name+" borrows from")
		}
	}
	c.report(d)
}

// hasLender reports whether a function has a parameter, or a receiver, that a `from` clause
// could name.
func (c *checker) hasLender(fi int32) bool {
	f := c.info.Funcs[fi]
	if f.Recv != 0 && c.canLend(f.Recv) {
		return true
	}
	for _, p := range f.Params {
		if c.canLend(p) {
			return true
		}
	}
	return false
}

// takenWhole returns what a literal that escapes captures, given the places it uses. A
// literal captures places field by field, with one exception: of a value whose type has
// a cleanup method it takes the whole value, also when it uses only a part, as a
// literal that calls a method of the value does. The value is then cleaned up with the
// literal. Left where it is, it would be cleaned up when the function that made the
// literal returns, and the literal would go on with a copy of a part of it: a
// descriptor that was closed.
//
// A part of a value that is taken whole is not taken by itself, whatever the type of the value: it is
// reached through the whole, and is where it was.
func (c *checker) takenWhole(list []Capture) []Capture {
	seen := map[string]bool{}
	for _, cap := range list {
		seen[c.placeKey(cap.Node)] = true
	}
	found := []Capture{}
	for _, cap := range list {
		whole := c.wholeOf(cap.Node)
		if whole == 0 || seen[c.placeKey(whole)] {
			continue
		}
		seen[c.placeKey(whole)] = true
		found = append(found, Capture{Obj: cap.Obj, Node: whole, Type: c.info.TypeOf[whole], Part: cap.Node})
	}
	list = append(list, found...)
	out := []Capture{}
	for _, cap := range list {
		if !insideOf(c.placeKey(cap.Node), seen) {
			out = append(out, cap)
		}
	}
	for _, cap := range list {
		// What gives a part away gives the whole away.
		for i := range out {
			if cap.Given && insideOf(c.placeKey(cap.Node), map[string]bool{c.placeKey(out[i].Node): true}) {
				out[i].Given = true
			}
		}
	}
	return out
}

// wholeOf returns the outermost value on the way from a variable to a place of it that is taken as a
// whole, or 0 where there is none: one with a cleanup method, also an embedded one that the program
// leaves out.
func (c *checker) wholeOf(node int32) int32 {
	T := &c.info.Types
	whole := int32(0)
	for node = c.bare(node); c.tree.Node(node).Kind == syntax.NodeSelector; {
		from := c.bare(c.tree.Node(node).A)
		t := c.info.TypeOf[from]
		if t == types.Invalid || c.info.Sel[node] == 0 {
			return whole
		}
		if T.HasCleanup(t) {
			whole = from
		} else {
			path := c.info.Selections[c.info.Sel[node]].Path
			for i := 1; i < len(path); i++ {
				if t = T.Field(T.Underlying(t), int(path[i-1])).Type; T.HasCleanup(t) {
					whole = c.embeddedIn(node, path[:i])
					break
				}
			}
		}
		node = from
	}
	return whole
}

// embeddedIn makes a node for an embedded value that a selector goes through and does not name.
// path leads to it from the value in front of the dot.
func (c *checker) embeddedIn(node int32, path []int32) int32 {
	T := &c.info.Types
	n := c.tree.Node(node)
	name, at, steps := c.text(n.A), c.info.TypeOf[n.A], []int32{}
	for _, step := range path {
		field := T.Field(T.Underlying(at), int(step))
		name, at, steps = name+"."+field.Name, field.Type, append(steps, step)
	}
	made := c.addNode(syntax.Node{Kind: syntax.NodeSelector, Span: n.Span, A: n.A, B: n.B})
	c.info.TypeOf[made] = at
	c.info.Sel[made] = int32(len(c.info.Selections))
	c.info.Selections = append(c.info.Selections, types.Selection{Kind: types.FieldSel, Path: steps, Type: at})
	c.spelled[made] = name
	return made
}

// takesWhole is why a message on a captured value names more than the literal uses.
const takesWhole = "a function literal that escapes takes a value with a cleanup method whole, also where it uses only a part of it: the value is then cleaned up with the literal, and not while the literal can still be called"

// usedPart shows the part of a captured value that the literal uses.
func (c *checker) usedPart(cap Capture) diag.Label {
	return diag.Label{Span: c.span(cap.Part), Text: "the literal uses `" + c.text(cap.Part) + "`, a part of `" + c.text(cap.Node) + "`"}
}

// copiedPart returns what makes a copy of the part of a captured value that a literal uses, or ""
// where a copy would not do: there is none, or the literal changes the value, this part of it or
// another, and so captures it all the same.
func (c *checker) copiedPart(cap Capture, fi int32) string {
	if cap.Part == 0 {
		return ""
	}
	whole := c.placeKey(cap.Node)
	for _, at := range c.litParts[fi] {
		if at = c.pathOf(at); at == 0 {
			return ""
		}
		if key := c.placeKey(at); key == whole || insideOf(key, map[string]bool{whole: true}) || insideOf(whole, map[string]bool{key: true}) {
			return ""
		}
	}
	t, text := c.info.TypeOf[cap.Part], c.text(cap.Part)
	switch {
	case c.info.Types.IsCopy(t):
		return text
	case c.cloneable(t):
		return "clone(" + text + ")"
	}
	return ""
}

// pathOf returns the variable that a place is in, or the field of it through structs only that is
// the last on the way to the place, or 0 where no variable is at the bottom.
func (c *checker) pathOf(node int32) int32 {
	if node == 0 {
		return 0
	}
	node = c.bare(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		return node
	case syntax.NodeSelector:
		on := c.pathOf(n.A)
		t := c.info.TypeOf[n.A]
		if on != 0 && on == c.bare(n.A) && c.info.Sel[node] != 0 && c.info.Selections[c.info.Sel[node]].Kind == types.FieldSel && t != types.Invalid && c.info.Types.Under(t) == types.KindStruct {
			return node
		}
		return on
	case syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert, syntax.NodeOr:
		return c.pathOf(n.A)
	}
	return 0
}

// insideOf reports whether a place is a part of one of those given. All are written as placeKey does.
func insideOf(key string, places map[string]bool) bool {
	for i := len(key) - 1; i > 0; i-- {
		if key[i] == '.' && places[key[:i]] {
			return true
		}
	}
	return false
}

// capturing is what cannotMove is told when a literal that escapes captures a value of
// a move type.
const capturing = "captured by a function literal that escapes"

// methodHeld starts what cannotMove is told when a method value, which follows it, captures the
// value that the method is called on.
const methodHeld = "captured by the method value `"

// rootIdent returns the identifier at the bottom of a place.
func (c *checker) rootIdent(node int32) int32 {
	for {
		node = c.placeIn(node)
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice:
			node = n.A
		case syntax.NodeUnary:
			node = n.A
		default:
			return node
		}
	}
}

// wroteGlobal records a write to a package variable from inside function literals: a
// literal that escapes may run after the program is initialized.
func (c *checker) wroteGlobal(node int32, global int32) {
	for fi := c.fn; fi >= 0 && c.info.Funcs[fi].Lit; fi = c.info.Funcs[fi].Outer {
		if c.info.Funcs[fi].writesGlobal == 0 {
			f := c.info.Funcs[fi]
			f.writesGlobal, f.globalWritten = node, global
			c.info.Funcs[fi] = f
		}
	}
}

// funcValue turns a function that is named and not called into a value. A function
// named by its declaration captures nothing, so it can be written any number of times.
func (c *checker) funcValue(x *operand) {
	fi := c.info.Objects[x.obj].Func
	if c.info.Funcs[fi].Template() {
		c.needsTypeArgs(x.node, fi)
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return
	}
	c.resolve(x.obj)
	sig := c.info.Funcs[fi].Sig
	if c.info.Funcs[fi].Unsafe {
		c.unsafeValue(x.node, fi)
		sig = types.Invalid
	}
	if c.info.Funcs[fi].Extern || c.info.Funcs[fi].Called {
		c.externValue(x, fi)
		return
	}
	if sig == types.Invalid || !c.sound(fi) {
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return
	}
	c.signatureOf(sig, fi)
	c.asValue[fi] = true
	if of := c.info.Funcs[fi].Of; of != 0 {
		// An instance used as a value: its template is written under a function type.
		c.asValue[of-1] = true
	}
	*x = operand{mode: modeValue, typ: sig, node: x.node}
	c.info.TypeOf[x.node] = sig
}

// methodValue checks `x.M` that is not called: a function value that captures x. sel
// is the selection, and abstract is set for a method that an interface asks for.
func (c *checker) methodValue(node int32, x operand, mode types.Mode, sig types.Type, fi int32) operand {
	n := c.tree.Node(node)
	name := c.tree.Name(n.B)
	use := c.usedAs(node)
	c.useNode = 0
	by := c.sharedOn(n.A)
	if c.info.Types.IsShared(c.info.TypeOf[c.strip(n.A)]) {
		by = c.strip(n.A)
	}
	if decl := c.declOf(fi); mode == types.ModeSink && by != 0 && decl != 0 && c.tree.Node(decl).D != 0 {
		// The method is one of the value that is shared, which no owner gives away.
		c.sharedReceiver(n.A, by, "`"+name+"` consumes its receiver", diag.Label{Span: c.span(c.tree.Node(c.tree.Node(decl).D).B), Text: "`" + name + "` takes its receiver by `sink`"})
		return invalid()
	}
	gives := mode == types.ModeSink && !c.info.Types.IsCopy(c.selfType(x.typ))
	if gives && !c.calledAtMostOnce(node, use) {
		c.notOnce(node, fi)
		return invalid()
	}
	if sig == types.Invalid {
		return invalid()
	}
	if c.info.Funcs[fi].Unsafe {
		c.unsafeValue(node, fi)
		return invalid()
	}
	if list := c.info.Types.Sources(sig); len(list) > 0 && list[0].At < 0 {
		c.fromValue(node, fi)
		return invalid()
	}
	c.signatureOf(sig, fi)
	c.asValue[fi] = true
	if of := c.info.Funcs[fi].Of; of != 0 {
		// An instance used as a value: its template is written under a function type.
		c.asValue[of-1] = true
	}
	if gives && c.info.Types.HoldsBorrow(x.typ) {
		c.viewTaken(node, x.typ, sig, use == useHeld)
		return invalid()
	}
	if gives {
		// The function value takes the receiver over where it is written, as a call of the
		// method would, and gives it to the one call.
		if !c.receiver(node, x, c.info.Selections[c.info.Sel[node]]) {
			return invalid()
		}
		return operand{mode: modeValue, typ: c.info.Types.Once(sig)}
	}
	// The method value of a variable, held in a new local: it borrows the receiver
	// for as long as the local is only called or lent, like a literal held that way.
	// A place behind a raw pointer is borrowed the same way: no variable holds it,
	// and it does not end with the statement.
	rooted := x.root != 0
	if x.mode == modeVar && x.root == 0 {
		behind := x
		behind.node = n.A
		rooted = c.rawReceiver(behind) || c.behindRaw(n.A) != 0
	}
	held := use == useHeld && x.mode == modeVar && rooted && !(x.window && c.info.Types.Under(x.typ) == types.KindSlice)
	on := x.typ
	if use == useLent || held {
		c.info.Aux[node] = ValueLent
		if part := c.embeddedOn(node, x.typ); part != types.Invalid {
			on = part // it borrows the embedded value, and not all that the value is in
		}
	}
	if mode == types.ModeInout || c.info.Types.OfOneGoroutine(on) {
		// A call of the value changes the receiver it holds, or may do so.
		sig = c.info.Types.Mutating(sig)
	}
	if held {
		y := x
		y.node = n.A
		c.heldBound = node + 1
		c.bound[node] = y
	}
	if use != useLent && !held {
		// The function value owns its receiver: a copy of it, or the value itself.
		if x.window && c.info.Types.Under(x.typ) == types.KindSlice {
			c.noWindow(x, methodHeld+c.text(node)+"`")
			return invalid()
		}
		if c.info.Types.HoldsBorrow(x.typ) {
			c.viewBound(node, x.typ, node, use == useHeld)
			return invalid()
		}
		y := x
		y.node = n.A
		if c.sharedHeld(node) != 0 && !c.info.Types.IsCopy(x.typ) {
			c.info.Aux[node] = ValueShares
		} else if !c.interfaceKept(node, y, sig, node) || !c.consume(&y, methodHeld+c.text(node)+"`") || !c.fieldKept(node, x.typ, sig, node) {
			return invalid()
		}
	}
	return operand{mode: modeValue, typ: sig}
}

// selfType returns the type of what a method is called on, for an operand of the type t: what a
// pointer leads to, and every other value itself.
func (c *checker) selfType(t types.Type) types.Type {
	if T := &c.info.Types; T.Points(t) || T.Under(t) == types.KindRaw {
		return T.Elem(T.Underlying(t))
	}
	return t
}

// calledAtMostOnce reports whether the method value written at node, which is used as use says, may
// be a `once func`: where one is asked for, and where nothing says which type it has to be.
func (c *checker) calledAtMostOnce(node int32, use uint8) bool {
	wanted := types.Invalid
	if c.forNode == c.strip(node) {
		wanted = c.forType
	}
	_, may := c.promisedOnce(c.strip(node), use, wanted)
	return may
}

// notOnce reports the method value written at node, of the method fi that consumes its receiver, where
// a function is asked for that may be called more than once.
func (c *checker) notOnce(node int32, fi int32) {
	n := c.tree.Node(node)
	name := c.tree.Name(n.B)
	f := c.info.Funcs[fi]
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + c.text(node) + "` cannot be used here: `" + name + "` consumes its receiver, and the function that is asked for may be called more than once",
		Primary: diag.Label{Span: c.span(node), Text: "each call would give `" + c.text(n.A) + "` away again"},
		Notes:   []string{"a method value is a function that holds its receiver. One of a method with a `sink` receiver gives the receiver to the method when it is called, and a second call would find nothing: so it is a `once func`, which is called at most once"},
		Help:    []string{},
	}
	switch decl := c.declOf(fi); {
	case decl != 0 && c.tree.Node(decl).D != 0:
		d.Related = []diag.Label{{Span: c.span(c.tree.Node(c.tree.Node(decl).D).B), Text: "`" + name + "` takes its receiver by `sink`"}}
	case f.Decl != 0 && c.tree.Node(f.Decl).Kind == syntax.NodeMethodSpec:
		// A method that an interface lists: the interface says what a call does.
		d.Related = []diag.Label{{Span: c.span(f.Decl), Text: "the interface lists `" + name + "` as `sink`: a call consumes the value"}}
	}
	if c.litArg == c.strip(node) && c.argFor != 0 {
		if help := c.onceParam(c.argFor); help != "" {
			d.Help = append(d.Help, help)
		}
	} else if T := &c.info.Types; c.forNode == c.strip(node) && T.Kind(T.Underlying(c.forType)) == types.KindFunc {
		d.Help = append(d.Help, "a place for a function that is called at most once has the type `"+c.typeName(T.Once(T.Underlying(c.forType)))+"`")
	}
	d.Help = append(d.Help, "call the method where the value is given away: `"+c.text(node)+pick(len(f.Params) == 0, "()", "(...)")+"`")
	c.report(d)
}

// fieldKept checks the method value written at node that owns its receiver, a value of the type t. A
// method of an embedded field holds that field alone, which is moved out of the value around it: not
// one with a cleanup method, whose fields stay together. sig is the type of the function, and at is where
// it is stored, returned or given away.
func (c *checker) fieldKept(node int32, t types.Type, sig types.Type, at int32) bool {
	T := &c.info.Types
	part := c.embeddedOn(node, t)
	if part == types.Invalid || T.IsCopy(part) {
		return true
	}
	n := c.tree.Node(node)
	name, owner, of := c.tree.Name(n.B), "", types.Invalid
	field, named := c.text(n.A), true
	for _, step := range c.info.Selections[c.info.Sel[node]].Path {
		if T.HasCleanup(t) {
			owner, of = field, t
		}
		f := T.Field(T.Underlying(t), int(step))
		named = named && !c.hidden(f.Name, f.Pkg)
		field, t = field+"."+f.Name, f.Type
	}
	if of == types.Invalid {
		return true
	}
	more := []string{}
	if named && c.cloneable(part) {
		if text, before := c.text(node), c.text(n.A)+"."; strings.HasPrefix(text, before) {
			name = text[len(before):] // with its type arguments
		}
		more = append(more, "to keep a copy of the field alone, write `clone("+field+")."+name+"`")
	}
	c.notKept(node, n.A, field, owner, of, sig, at, more)
	return false
}

// interfaceKept is fieldKept for a method that a struct has from an interface it embeds: the method value owns the
// embedded interface value, x, which the checker has named in front of the dot (see namedField).
func (c *checker) interfaceKept(node int32, x operand, sig types.Type, at int32) bool {
	field, on := c.tree.Node(node).A, c.tree.Node(node).A
	owner, of := "", types.Invalid
	for c.unnamedField(on) {
		on = c.tree.Node(on).A
		if t := c.info.TypeOf[on]; owner == "" && t != types.Invalid && c.info.Types.HasCleanup(t) {
			owner, of = c.text(on), t
		}
	}
	if owner == "" {
		return true
	}
	x.node = field
	if _, why := c.movable(x); why != "`"+owner+"`, "+hasCleanup(c.typeName(of)) {
		return true // it stays for another reason, or is moved
	}
	c.notKept(node, on, c.text(field), owner, of, sig, at, []string{})
	return false
}

// notKept reports the method value written at node, of the type sig, which would own the embedded field of the value
// written at on. owner is the value, of the type of, that the field cannot be moved out of, at is where the method value is
// kept, and more are further ways out.
func (c *checker) notKept(node int32, on int32, field string, owner string, of types.Type, sig types.Type, at int32, more []string) {
	T := &c.info.Types
	name := c.tree.Name(c.tree.Node(node).B)
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + c.text(node) + "` cannot be kept: that would move `" + field + "` out of `" + owner + "`, " + hasCleanup(c.typeName(of)),
		Primary: diag.Label{Span: c.span(node), Text: "`" + name + "` is a method of the embedded field `" + field + "`, and the method value would own it"},
		Notes:   []string{"a method value that is stored, returned or given away owns its receiver", "the cleanup method runs when the owner of the value dies, and it must find every field in place"},
	}
	if c.strip(at) != c.strip(node) {
		how := "it is stored, returned or given away here"
		if c.escapeHow != "" {
			how = c.escapeHow
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: how})
	}
	whole := "write a function literal that calls the method: it takes `" + c.text(on) + "` over as a whole"
	switch {
	case !c.writtenPlace(on):
		d.Help = []string{"hold the value in a variable first, and write a function literal that calls the method on it"}
	case T.Kind(sig) == types.KindFunc && T.Count(sig) == 0:
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.callingLiteral(node, sig), Text: whole}}
	default:
		d.Help = []string{whole}
	}
	d.Help = append(d.Help, more...)
	c.report(d)
}

// callingLiteral returns the function literal that calls the method value written at node, whose type
// sig has no parameters.
func (c *checker) callingLiteral(node int32, sig types.Type) string {
	T := &c.info.Types
	results := T.Results(sig)
	if T.Count(results) == 0 {
		return "func() { " + c.text(node) + "() }"
	}
	gives := c.typeName(results)
	if T.Count(results) == 1 {
		gives = c.typeName(T.At(results, 0))
		if gives[0] == '(' {
			gives = "(" + gives + ")" // `(func() int)?`, which a list of results would begin like
		}
	}
	return "func() " + gives + " { return " + c.text(node) + "() }"
}

// viewTaken reports the method value written at node, of the type sig, of a method that takes its
// receiver over, which is a view of the type t or holds one. held is set where a new variable is to
// hold the method value: there a literal uses the view where it is.
func (c *checker) viewTaken(node int32, t types.Type, sig types.Type, held bool) {
	T := &c.info.Types
	n := c.tree.Node(node)
	text, of := "`"+c.text(node)+"`", "`"+c.text(n.A)+"`"
	call := c.text(node) + pick(T.Count(sig) == 0, "()", "(...)")
	d := diag.Diagnostic{
		Code:    diag.CaptureEscapes,
		Message: "the method value " + text + " cannot be made: it would own " + of + ", which is " + c.a(t),
		Primary: diag.Label{Span: c.span(node), Text: "`" + c.tree.Name(n.B) + "` consumes its receiver, so the function value would hold it, and " + of + " refers to values that live elsewhere"},
		Related: c.viewDeclared(c.viewIn(t)),
		Notes:   []string{"a function value that owns what it holds may be called after the function that made it has returned; a view would then outlive what it borrows from"},
		Help:    []string{"call the method where the view is given away: `" + call + "`, or `defer " + call + "` for the end of the function"},
	}
	if held && c.writtenPlace(n.A) && T.Count(sig) == 0 {
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.callingLiteral(node, sig), Text: "or hold a function literal that calls the method: it uses the view where it is, for as long as the variable is only called or lent", Choice: true}}
	}
	c.report(d)
}

// viewBound reports the method value written at node, whose receiver is a view of the type t,
// where it is stored, returned or given away, which happens at the node at. unnamed is set where
// a new variable is to hold the method value and no variable holds the view.
func (c *checker) viewBound(node int32, t types.Type, at int32, unnamed bool) {
	text, held := "`"+c.text(node)+"`", "`"+c.text(c.tree.Node(node).A)+"`"
	view := c.viewIn(t)
	d := diag.Diagnostic{
		Code:    diag.CaptureEscapes,
		Message: "the method value " + text + " cannot be kept: it would hold " + held + ", which is " + c.a(t),
		Primary: diag.Label{Span: c.span(node), Text: "a method value that is stored, returned or given away owns its receiver, and " + held + " refers to values that live elsewhere"},
		Related: c.viewDeclared(view),
		Notes:   []string{"a function value that is kept may be called after the function that made it has returned; a view would then outlive what it borrows from"},
		Help:    []string{"call the method where it is needed, or pass " + text + " to a call that uses it and keeps nothing: there the view is used where it is"},
	}
	if unnamed {
		// No variable holds the view.
		d.Message = "the method value " + text + " cannot be held in a variable: " + held + ", its receiver, is " + c.a(t) + " that no variable holds"
		d.Primary.Text = "the view has no name, and is gone when the statement ends"
		d.Notes = []string{"a method value that a variable holds uses its receiver where that is, for as long as it is only called or lent"}
		d.Help = []string{"give the view a name first, and take the method of that: `v := " + c.text(c.tree.Node(node).A) + "`, and then `v." + c.tree.Name(c.tree.Node(node).B) + "`"}
	}
	if c.strip(at) != c.strip(node) {
		how := "it is stored, returned or given away here"
		if c.escapeHow != "" {
			how = c.escapeHow
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: how})
	}
	if c.returning != 0 && c.returning == c.strip(at) {
		d.Help = append(d.Help, "or return a function literal that calls the method, from a function whose `from` clause names what "+held+" borrows from: such a literal may hold a view")
	}
	c.report(d)
}

// unbind records that a local which holds a method value is used for more than calls:
// it is stored, returned or given away, so the method value owns its receiver, a copy
// of it or the value itself.
func (c *checker) unbind(obj int32, at int32) {
	o := c.info.Objects[obj]
	node := o.Bound - 1
	if o.Bound == 0 || c.info.Aux[node] != ValueLent {
		return
	}
	c.info.Aux[node] = 0
	y := c.bound[node]
	if y.typ != types.Invalid && c.info.Types.HoldsBorrow(y.typ) {
		c.viewBound(node, y.typ, at, false)
		return
	}
	if c.sharedHeld(node) != 0 && y.typ != types.Invalid && !c.info.Types.IsCopy(y.typ) {
		c.info.Aux[node] = ValueShares
		return
	}
	fn := c.fn
	c.fn = o.Func // the receiver is taken where the method value is written
	if c.interfaceKept(node, y, c.info.TypeOf[node], at) && c.consume(&y, methodHeld+c.text(node)+"`") {
		c.fieldKept(node, y.typ, c.info.TypeOf[node], at)
	}
	c.fn = fn
}

// callValue checks a call through a function value. The type of a function does not
// say whether it changes what it captured, so the call needs exclusive access to the
// place that holds the value.
func (c *checker) callValue(node int32, f operand) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	fi, known := c.signatureFor(T.Promising(T.Underlying(f.typ)))
	if !known {
		c.rest(n.B, 0)
		return invalid()
	}
	if !c.alone(n.A, f, "called") || !c.usesUp(n.A, f, "called") {
		c.rest(n.B, 0)
		return invalid()
	}
	if c.starts(node) && !c.functionStarted(n.A, f) {
		c.rest(n.B, 0)
		return invalid()
	}
	c.info.Calls[node] = Call{Kind: CallValue, Func: fi}
	if lit := c.strip(n.A); c.tree.Node(lit).Kind == syntax.NodeFuncLit {
		// A literal that is called where it is written: the arguments are checked
		// against the literal itself, so that a message names its parameters, and
		// not those of the first function that was written with the same type.
		for i := len(c.info.Funcs) - 1; i >= 0; i-- {
			if c.info.Funcs[i].Lit && c.info.Funcs[i].Decl == lit {
				return c.arguments(node, int32(i))
			}
		}
	}
	return c.arguments(node, fi)
}

// lentInside reports whether a variable is a borrow of the function that an optional
// parameter in the default mode holds, declared from the whole parameter and given no
// other place since: `if g := &visit`, where `visit` is a `(func(Node))?`.
func (c *checker) lentInside(obj int32) bool {
	o := c.info.Objects[obj]
	if !o.Borrow || o.Param || o.Source == 0 || o.From == 0 {
		return false
	}
	src := c.info.Objects[o.Source]
	T := &c.info.Types
	if !src.Param || src.Mode != types.ModeDefault || T.Under(src.Type) != types.KindOptional || !T.HoldsMutating(src.Type) {
		return false
	}
	if src.NoCall {
		// A parameter of a function literal that is lent to it for reading only
		// (see shapeLit): nothing it holds is called.
		return false
	}
	if src.Func >= 0 && c.info.Funcs[src.Func].Recv == o.Source {
		return false
	}
	// `&visit`, `&visit or { ... }` and `&(visit or { ... })`: the whole parameter.
	from := c.strip(o.From)
	for step := 0; step < 3; step++ {
		switch n := c.tree.Node(from); {
		case n.Kind == syntax.NodeOr:
			from = c.strip(n.A)
		case n.Kind == syntax.NodeUnary && n.Op == syntax.And:
			from = c.strip(n.A)
		}
	}
	if c.tree.Node(from).Kind != syntax.NodeIdent || c.info.Ref[from] != o.Source {
		return false
	}
	for _, b := range c.binds {
		if b.borrow == obj && b.at != 0 {
			return false
		}
	}
	return true
}

// givenAfterCall reports a borrow that is given another place after the function it
// borrowed from an optional parameter was called through it: the call was allowed
// because the borrow stood for that parameter and nothing else.
func (c *checker) givenAfterCall(obj int32, r int32) bool {
	o := c.info.Objects[obj]
	if o.calledLent == 0 {
		return false
	}
	src := c.info.Objects[o.Source]
	c.report(diag.Diagnostic{
		Code:    diag.CallNeedsExclusive,
		Message: "`" + o.Name + "` cannot be given another place: the function of the parameter `" + src.Name + "` is called through it",
		Primary: diag.Label{Span: c.span(r), Text: "`" + o.Name + "` would stand for this from here on"},
		Related: []diag.Label{{Span: c.span(o.calledLent), Text: "the function is called through `" + o.Name + "` here"}, {Span: c.span(o.Ident), Text: "`" + o.Name + "` borrows what `" + src.Name + "` holds"}},
		Notes:   []string{"an optional function parameter in the default mode is lent to be called, and a borrow of the function it holds may call it. That holds while the borrow stands for the parameter alone: through any other place it only reads, and a call of a `mutating func` is a write"},
		Help:    []string{"declare a second variable for the other place"},
	})
	return true
}

// alone checks a function value that is called, or lent to a function that may call
// it: the place that holds it is reached for writing, since the call may change what
// the function captured. doing is "called" or "lent to be called".
//
// A place whose type is a type parameter with no one underlying type is held to the
// rule too, where every type of its set holds a `mutating func` (see
// types.Table.HoldsMutating): a field of a receiver that is only read is not lent to be
// called through `(mutating func() int)?(h.f)`, whatever `F` the field is declared with.
func (c *checker) alone(node int32, f operand, doing string) bool {
	if by := c.sharedOn(node); by != 0 && c.info.Types.HoldsMutating(c.info.TypeOf[c.bare(node)]) {
		c.sharedCalled(node, by, doing)
		return false
	}
	if (f.mode != modeVar && !f.place) || f.root == 0 {
		// A value that no place holds. A place seen through a conversion between two
		// names for one type is still that place, and is held to the rule.
		return true
	}
	held := f.typ
	if inner := c.bare(node); f.mode != modeVar && inner != node && c.info.TypeOf[inner] != types.Invalid {
		// What the place holds is said by its own type, not by the type a conversion
		// shows it under: `(mutating func())(h.f)` of a field that promises is still
		// a function that changes nothing it captured.
		held = c.info.TypeOf[inner]
	}
	if !c.info.Types.HoldsMutating(held) {
		// The type promises that a call changes nothing the function captured: the
		// place is only read.
		return true
	}
	o := c.info.Objects[f.root]
	o.Name = c.asWritten(f.root)
	direct := c.tree.Node(c.bare(node)).Kind == syntax.NodeIdent
	how := changeCall
	if doing != "called" {
		how = changePass
	}
	once := c.info.Types.IsOnce(held)
	if once && !(o.Param && o.Mode == types.ModeDefault && (direct || o.NoCall)) {
		// The call uses the function up: it is moved out of its place, which is checked as
		// every move is (see usesUp).
		return true
	}
	d := diag.Diagnostic{
		Code:    diag.CallNeedsExclusive,
		Primary: diag.Label{Span: c.span(node), Text: "the function may change what it captured"},
		Notes:   []string{"a `mutating func` may change what it captured, so every call through a value of such a type counts as a write to the place that holds it; a parameter of a function type in the default mode is one, with the word or without it"},
	}
	if once {
		d.Primary.Text = "a call uses the function up"
		d.Notes = []string{"a `once func` may give away what it captured, so a call of it uses it up, and leaves nothing for whoever lent it for reading"}
	}
	if doing != "called" {
		d.Notes = append(d.Notes, "a function that is passed for a parameter is lent to be called, which counts as a call")
	}
	switch {
	case o.Param && o.NoCall:
		// A parameter of a function literal that took the reading of the function
		// type it was expected as: the function that calls the literal promised
		// that the value is only read.
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": `" + o.Name + "` is lent to this function literal for reading only"
		c.readsOnly(&d, o)
		c.report(d)
		return false
	case o.Func == -1 && !c.starting():
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is held in the package variable `" + o.Name + "`, which is read only once the program is initialized"
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a package variable"}}
		d.Help = []string{"where the function that is kept there changes nothing it captured, its type is written without `mutating`, and it is called from anywhere", "for a choice among functions that are known, call them by name in a `switch`; a function that is passed along goes through a parameter"}
		c.report(d)
		return false
	case o.Param && o.Mode == types.ModeDefault && direct && o.Func >= 0 && c.info.Funcs[o.Func].Recv == f.root:
		// The receiver of a method on a function type. Whoever calls the method lends
		// it for reading, and often cannot do more: the value may sit in a field of a
		// value that is only read, in an interface value, in a package variable.
		method := c.info.Funcs[o.Func].Name
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is the receiver of `" + method + "`, which is lent for reading"
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a receiver in the default mode"}}
		d.Notes = append(d.Notes, "a call of `"+method+"` does not say that it writes: it is accepted on a value that can only be read, through an interface value too. A method that calls its receiver therefore takes it `inout`, and its callers then need the place that holds the function for writing")
		d.Help = []string{"to call the receiver, declare it `inout`: `" + o.Name + " inout " + c.typeName(o.Type) + "`; a call of the method is written as before"}
		if once {
			d.Notes[1] = "a call of `" + method + "` does not say that it uses up what it is called on: it is accepted on a value that can only be read, through an interface value too"
			d.Help = []string{"to call the receiver, declare it `sink`: `" + o.Name + " sink " + c.typeName(o.Type) + "`; a call of the method is written as before, and takes the function over"}
		}
		c.report(d)
		return false
	case o.Param && o.Mode == types.ModeDefault && direct:
		// A function parameter in the default mode lends the function exclusively. A
		// literal that calls the parameter of a function around it may change what
		// that function captured, as one that calls any other `mutating func` may.
		c.changes(f.root, node, how)
	case direct && c.lentInside(f.root):
		// A borrow of the function inside an optional parameter in the default
		// mode. The call site lent the optional as it lends a function, so the
		// function is called through the borrow; nothing else is written through
		// it, and it stands for nothing else.
		c.info.Objects[f.root].calledLent = node
		c.changes(f.root, node, how)
		c.wrote(f.root, node)
	case o.field != 0:
		// What a field of a view borrows, which others may be reading.
		at := c.tree.Node(o.field)
		name, view := c.tree.Name(at.B), c.info.TypeOf[c.strip(at.A)]
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": a field of a view only reads what it borrows"
		d.Related = []diag.Label{}
		if decl := c.fieldDecl(view, types.Selection{}, name); decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + name + "` is declared here, and is lent for reading"}}
		}
		d.Help = []string{"where the function that is kept there changes nothing it captured, its type is written without `mutating`", "or mark the field `sink`: the view then owns the function that it is given"}
		c.report(d)
		return false
	case c.locked(f.root) && c.readCall(f.root) != 0:
		// What a call lends for reading, or a variable that is bound to it.
		call := c.readCall(f.root)
		if cursor := c.cursorRead(call); cursor != 0 {
			d.Message = "`" + c.text(node) + "` cannot be " + doing + ": a cursor only reads the graph"
			d.Help = []string{"where the function that is kept there changes nothing it captured, its type is written without `mutating`"}
			d.Help = append(d.Help, c.cursorWrites(c.info.TypeOf[c.strip(cursor)], c.text(cursor))...)
			c.report(d)
			return false
		}
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": what `" + c.text(call) + "` returns is lent for reading"
		if o.call == 0 {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is bound to what the call lends"}}
		}
		c.callReads(&d, call, c.resultRead(f.root))
		d.Help = append(d.Help, "where the function that is kept there changes nothing it captured, its type is written without `mutating`, and it is called through any place that can be read")
		c.report(d)
		return false
	case c.locked(f.root):
		what := "the " + c.what(f.root) + " `" + o.Name + "`, which is read only"
		if !o.Param {
			what = "`" + o.Name + "`, which only reads what it refers to"
		}
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is reached through " + what
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
		if lit := c.readParam(f.root); lit != 0 {
			// A parameter of a function literal that holds such a function, and
			// that the type which is expected of the literal only reads: declared
			// `inout`, the literal would be of another type than the one expected.
			p := c.info.Objects[lit]
			p.Name = c.asWritten(lit)
			d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is reached through the parameter `" + p.Name + "`, which is lent to this function literal for reading only"
			if lit != f.root && direct {
				d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is a borrow of the parameter `" + p.Name + "`, which is lent to this function literal for reading only"
			} else if lit != f.root {
				d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is reached through `" + o.Name + "`, a borrow of the parameter `" + p.Name + "`, which is lent to this function literal for reading only"
			}
			c.readsOnly(&d, p)
			c.report(d)
			return false
		}
		if o.Param {
			d.Help = []string{c.modeHelp(f.root, types.ModeInout)}
		}
		if direct && !o.Param {
			// The borrow itself is what is called: it is not reached through itself.
			d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is a borrow that only reads what it refers to"
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here, and it lends for reading"}}
			if src := o.Source; src != 0 && src != f.root && c.info.Objects[src].Ident != 0 {
				s := c.info.Objects[src]
				d.Related[0].Text = "`" + o.Name + "` is declared here, and it lends `" + c.asWritten(src) + "` for reading"
				if (s.Param && s.Mode == types.ModeDefault && c.info.Types.Under(s.Type) == types.KindFunc) || !c.locked(src) {
					d.Help = []string{"call `" + c.asWritten(src) + "` itself, which is a write of it"}
				}
			}
		}
		d.Help = append(d.Help, "where the function that is kept there changes nothing it captured, its type is written without `mutating`, and it is called through any place that can be read")
		c.report(d)
		return false
	case c.cut(node) != 0:
		cut := c.cut(node)
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": it is reached through `" + c.text(cut) + "`, which is a read only window"
		d.Related = []diag.Label{{Span: c.span(cut), Text: "this is a window made without `&`"}}
		d.Help = []string{c.windowNamed(cut), "where the function that is kept there changes nothing it captured, its type is written without `mutating`, and it is called through any place that can be read"}
		c.report(d)
		return false
	case c.foundOn(node) != 0:
		or := c.foundOn(node)
		if c.changedAfterAll(node) {
			return true
		}
		held := c.text(c.tree.Node(or).A)
		v := c.spare("v", "w", "found")
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": what an `or` without an `&` finds is only read"
		d.Related = []diag.Label{{Span: c.span(or), Text: "this `or` looks at the value where it is"}}
		d.Help = []string{"borrow the value first, `" + v + " := &" + held + " or { ... }`, and call the function through `" + v + "`", "where the function that is kept there changes nothing it captured, its type is written without `mutating`, and it is called through any place that can be read"}
		c.report(d)
		return false
	default:
		c.changes(f.root, node, how)
		c.wrote(f.root, node)
	}
	return true
}
