package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds what follows from the marker `unsafe.NoShare`.
//
// A type that writes through a cell from a method that only reads its receiver has to be safe to
// use from several goroutines at once, or to hold the marker. One goroutine at a time reaches a
// value of such a type (types.OfOneGoroutine). It is given to a goroutine, sent and returned like
// any other value of a type that is moved. What several goroutines may reach at once does not take
// it: a shared value, a package variable, and an interface value, whose type does not say what it
// holds. Neither does a type parameter, unless its constraint is `unshared`, so that the body of a
// generic function needs no second look. And a function literal that uses a value it captured may
// change what it captured, whatever it does with it: so its type is a `mutating func`, which
// nothing calls through a shared value or a package variable, and no `sync.Each`.

// markedIn returns, of the types that t is made of, the one that holds the marker, or the type
// parameter that may stand for such a type.
func (c *checker) markedIn(t types.Type) types.Type {
	if found := c.markedBehind(t, map[types.Type]bool{}); found != types.Invalid {
		return found
	}
	return t
}

// markedBehind is markedIn for a type that has been reached on a way through those in seen. It returns
// types.Invalid where none holds the marker.
func (c *checker) markedBehind(t types.Type, seen map[types.Type]bool) types.Type {
	T := &c.info.Types
	if t == types.Invalid || seen[t] || !T.OfOneGoroutine(t) {
		return types.Invalid
	}
	seen[t] = true
	parts := []types.Type{}
	switch u := T.Underlying(t); T.Kind(u) {
	case types.KindParam:
		return t
	case types.KindMap:
		parts = append(parts, T.Key(u), T.Elem(u))
	case types.KindArray, types.KindOptional, types.KindSlice, types.KindPointer, types.KindShared, types.KindRaw:
		parts = append(parts, T.Elem(u))
	case types.KindResult:
		parts = append(parts, T.Value(u), T.Err(u))
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			parts = append(parts, T.At(u, i))
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			parts = append(parts, T.Member(u, i))
		}
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			if T.IsNoShare(T.Field(u, i).Type) {
				return t
			}
			parts = append(parts, T.Field(u, i).Type)
		}
	}
	for _, part := range parts {
		if found := c.markedBehind(part, seen); found != types.Invalid {
			return found
		}
	}
	return types.Invalid
}

// ofOne says why one goroutine at a time reaches a value of the type t, as a label, and shows where the
// type says so.
func (c *checker) ofOne(t types.Type) (string, []diag.Label) {
	T := &c.info.Types
	marked := c.markedIn(t)
	if T.Kind(marked) == types.KindParam {
		name := "`" + c.typeName(marked) + "`"
		text := name + " may stand for a type whose values one goroutine at a time may reach"
		if t != marked {
			text = c.a(t) + " may hold a value of the type parameter " + name + ", which may stand for a type whose values one goroutine at a time may reach"
		}
		return text, []diag.Label{}
	}
	text := "one goroutine at a time may reach " + c.a(marked)
	if t != marked {
		text = c.a(t) + " leads to " + c.a(marked) + ", and " + text
	}
	labels := []diag.Label{}
	if decl := T.Decl(marked); T.Kind(marked) == types.KindNamed && decl != 0 {
		body := c.tree.Node(c.strip(c.tree.Node(decl).B))
		if body.Kind == syntax.NodeStructType {
			for i := 0; i < c.tree.ListLen(body.A); i++ {
				field := c.tree.Node(c.tree.ListAt(body.A, i))
				if of := c.info.TypeOf[field.B]; field.B != 0 && T.IsNoShare(of) {
					return text, []diag.Label{{Span: c.span(field.B), Text: "`" + c.typeName(marked) + "` says so here"}}
				}
			}
		}
	}
	return text, labels
}

// oneAtATime reports a value of a type that holds the marker where several goroutines could reach it
// at once. why says how they could.
func (c *checker) oneAtATime(at source.Span, t types.Type, message string, why string, help ...string) {
	text, declared := c.ofOne(t)
	d := diag.Diagnostic{
		Code:    diag.OfOneGoroutine,
		Message: message,
		Primary: diag.Label{Span: at, Text: text},
		Related: declared,
		Notes:   []string{why + "; the methods of a type with the marker `" + c.markerName() + "` may write where they only read their receiver, and take no lock"},
		Help:    []string{},
	}
	d.Help = append(d.Help, help...)
	c.report(d)
}

// storedAsInterface reports a value of the type from that goes through steps, one of which makes an
// interface value of what one goroutine at a time may reach, and says whether it did. A step that
// makes a union does not: the type of a closed union says what it holds. help is what is written in
// place of the interface, where the caller knows that.
func (c *checker) storedAsInterface(at source.Span, from types.Type, steps []Conv, help ...string) bool {
	T := &c.info.Types
	for i, s := range steps {
		if s.Kind != ConvInterface || !T.OfOneGoroutine(from) {
			from = s.To
			continue
		}
		marked := c.markedIn(from)
		switch {
		case len(help) > 0:
		case i+1 < len(steps) && steps[i+1].Kind == ConvError:
			help = c.errorNamed(from)
		case T.Kind(marked) != types.KindParam:
			help = []string{"a variable of the type `" + c.typeName(from) + "` holds it, and so does one of an interface that lists the type among others: `interface { " + c.typeName(from) + " | ... }`"}
		}
		if T.Kind(marked) == types.KindParam {
			help = append(help, pick(len(help) > 0, "or ", "")+c.lessWide(marked)+": a value of every other type can be stored in an interface value")
		}
		c.oneAtATime(at, from, "an interface value cannot hold "+c.a(from)+", and "+c.a(s.To)+" is asked for here", notSaid, help...)
		return true
	}
	return false
}

// errorNamed says what a result is declared with in place of `error`, where the error is one of the type
// err, whose values one goroutine at a time may reach.
func (c *checker) errorNamed(err types.Type) []string {
	help := []string{"name the type of the error in the result, `! " + c.typeName(err) + "` in place of `! error`: such a result says what it holds"}
	if marked := c.markedIn(err); marked != err {
		help = append(help, "or let the error hold what it says, and not "+c.a(marked))
	}
	return help
}

// neverStored reports whether no interface value holds one of the type t: one goroutine at a time may
// reach such a value, and for a closed union that is so for each member. What a type parameter stands
// for is another matter.
func (c *checker) neverStored(t types.Type) bool {
	T := &c.info.Types
	if !T.IsUnion(t) {
		return T.Kind(c.markedIn(t)) != types.KindParam && T.OfOneGoroutine(t)
	}
	for i := 0; i < T.NumMembers(t); i++ {
		if !c.neverStored(T.Member(t, i)) {
			return false
		}
	}
	return true
}

// seenAsMethods reports a question whether a closed union holds a value with the methods of t, where a
// member that has them is of a type whose values one goroutine at a time may reach: what the question
// finds would be an interface value. at is the type that is asked for, and value the union.
func (c *checker) seenAsMethods(xt types.Type, t types.Type, at int32, value int32) bool {
	T := &c.info.Types
	if !T.IsDynamic(t) {
		return false
	}
	for i := 0; i < T.NumMembers(xt); i++ {
		if m := T.Member(xt, i); T.OfOneGoroutine(m) && (c.isA(m, t) || c.onlyFor(m, t) != "") {
			c.oneAtATime(c.span(at), m, "`"+c.text(value)+"` may hold "+c.a(m)+", and "+c.a(t)+" cannot", notSaid, "ask for the types that the union lists, one by one: `"+c.typeName(m)+"` in place of `"+c.typeName(t)+"`")
			return true
		}
	}
	return false
}

// markerName writes the marker as the file knows package `unsafe`.
func (c *checker) markerName() string { return c.unsafeName() + ".NoShare" }

const (
	underLock  = "let a lock hold it, which lends it to one goroutine at a time: `sync.NewMutex(...)`, and a value of that is shared"
	notSaid    = "the type of an interface value does not say what it holds, so it may be shared, and then several goroutines reach it at once"
	manyAtOnce = "every owner of a shared value may read it at any time, several goroutines at once"
)

// lessWide says how the constraint of the type parameter p is written so that p stands for no type
// whose values one goroutine at a time may reach.
func (c *checker) lessWide(p types.Type) string {
	T := &c.info.Types
	if constraint := T.ParamConstraint(p); T.ConstraintFlags(constraint)&types.ConsReturnable != 0 {
		return "give `" + c.typeName(p) + "` the constraint `any` in place of `" + c.constraintName(constraint) + "`, which admits such types as well"
	}
	return "leave `unshared` out of the constraint of `" + c.typeName(p) + "`"
}

// sharedByMany reports a value of the type t that `shared` is given, or a shared type written over t,
// and says whether it was one that cannot be shared.
func (c *checker) sharedByMany(at source.Span, t types.Type) bool {
	T := &c.info.Types
	if t == types.Invalid || !T.OfOneGoroutine(t) {
		return false
	}
	help := []string{underLock, "or give it away, to a goroutine or over a channel, where only one needs it at a time"}
	if marked := c.markedIn(t); T.Kind(marked) == types.KindParam {
		help = []string{c.lessWide(marked) + ": every other type can be shared"}
	}
	c.oneAtATime(at, t, c.a(t)+" cannot be shared", manyAtOnce, help...)
	return true
}

// markedAtTop reports the package variables that hold a value which one goroutine at a time may reach.
func (c *checker) markedAtTop(last int32) {
	for obj := int32(1); obj < last; obj++ {
		o := c.info.Objects[obj]
		if o.Kind != ObjVar || o.Func != -1 || o.Ident == 0 || !c.info.Types.OfOneGoroutine(o.Type) {
			continue
		}
		c.from(o.Ident)
		c.oneAtATime(c.span(o.Ident), o.Type, "the package variable `"+o.Name+"` cannot hold "+c.a(o.Type), "every goroutine may read a package variable at any time",
			"make the value in the function that uses it, and pass it on from there", "or let a lock hold it: `var "+o.Name+" = sync.NewMutex(...)`, which lends it to one goroutine at a time")
	}
}

// usesOne marks a function literal that uses a value which it captured and which one goroutine at a time
// may reach: it has a `mutating func` type, since a function that promises to change nothing may be
// called by several goroutines at once.
func (c *checker) usesOne(fi int32) {
	f := c.info.Funcs[fi]
	if f.Mutates {
		return
	}
	for _, used := range f.Captures {
		if used.Type != types.Invalid && c.info.Types.OfOneGoroutine(used.Type) {
			c.info.Funcs[fi].Mutates = true
			c.info.Funcs[fi].MutatesAt, c.info.Funcs[fi].MutatesWhat, c.info.Funcs[fi].MutatesHow = used.Node, used.Obj, changeByOne
			return
		}
	}
}

// unsharedWanted reports a type argument whose values one goroutine at a time may reach, for a type parameter
// whose constraint does not admit such types.
func (c *checker) unsharedWanted(node int32, arg types.Type, d genericDecl, at int) {
	T := &c.info.Types
	name, param := c.typeName(arg), c.typeName(d.params[at])
	pkg := c.filePkg[c.fileOf(d.node)]
	why := "code that is written for every type may share the value with `shared`, or store it in an interface value, and then several goroutines reach it at once"
	help := []string{}
	if c.isSync(pkg) {
		// RWMutex and Lazy, which let several goroutines read what they hold.
		why = pick(d.name == "RWMutex" || d.name == "NewRWMutex", "every goroutine that waits in `RLock` is lent the value, several at once", "every goroutine that calls `Get` is lent the value, several at once")
		help = append(help, "`sync.Mutex["+name+"]` lends the value to one goroutine at a time, also for reading")
	} else if c.info.Packages[pkg].Held {
		help = append(help, "let a lock hold the value, which lends it to one goroutine at a time: `sync.Mutex["+c.typeName(c.markedIn(arg))+"]` is a type like any other")
	} else if constraint := T.ParamConstraint(d.params[at]); constraint == c.info.Any {
		help = append(help, "where `"+d.name+"` does neither, let the constraint say so: `"+param+" unshared`")
	} else {
		help = append(help, "where `"+d.name+"` does neither, embed `unshared` in the constraint of `"+param+"`: `interface { unshared; ... }`")
	}
	if marked := c.markedIn(arg); T.Kind(marked) == types.KindParam {
		help = []string{c.lessWide(marked) + ", or let `" + d.name + "` say it as well"}
	}
	c.oneAtATime(c.span(node), arg, "`"+name+"` cannot be given for the type parameter `"+param+"` of `"+d.name+"`", why, help...)
}
