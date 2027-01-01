package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers function values: function literals and what they capture, named
// functions and methods used as values, calls through a value, and `defer`.
//
// A function literal is a function of its own. What it captures comes first among its
// parameters: each captured place is reached where it is, read only when the body
// never writes through it. A literal that is called where it is written is called
// like any function, with the captured places as arguments. Anywhere else a function
// value is made, which holds the code and what was captured: the addresses of the
// places while the literal only borrows, the values themselves when it escapes.

// capture is one place of the functions around a literal that the literal uses: a
// variable, or a field of one through structs.
type capture struct {
	obj    int32   // the variable
	fields []int32 // the fields that lead from it to the place
	typ    types.Type
	name   string // the place as the program writes it
	node   int32  // its first use in the literal
	// holder is set where the literal is handed the result through a holder: typ is then
	// the optional, and the place is what that holds.
	holder mir.HolderKind
	// lent is set for a place that a literal which owns its environment borrows: a
	// place of the parameter that the `from` clause of the function around it names.
	lent bool
	// given is set for a place that the literal takes over where it is written, since its
	// body gives it away: typ is then the optional that the place is handed over in. once is
	// set in its stead for a parameter in the default mode that is a `once func`: the
	// literal borrows it, and takes over its one call.
	given bool
	once  bool
	gave  int32 // for given: where the literal gives it away first
	// led is set for a borrow or a window of the function around a loop over a function that
	// the loop's body gives another place: the name by which it does so first. typ is then the
	// type of a borrow, and the body is handed it in a slot (see turn.go).
	led int32
	// toWrite is set with led where the program may write through it in the loop or after it.
	toWrite bool
	// late is set for a place of a deferred literal that one of the deferred literals of the
	// function takes over when it runs: its number among those of the function (see
	// takenLate), plus one. The literal is handed the holder of the place.
	late int32
}

// capturedPlace returns the variable and the fields of a place a literal captures.
func (l *lowerer) capturedPlace(node int32) (int32, []int32) {
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeParen:
		return l.capturedPlace(n.A)
	case syntax.NodeIdent:
		return l.info.Ref[node], []int32{}
	case syntax.NodeSelector:
		obj, fields := l.capturedPlace(n.A)
		sel := l.selection(l.info.Sel[node])
		fields = append(fields, sel.Path...)
		return obj, fields
	}
	broken("a captured place of the kind " + n.Kind.String())
	return 0, []int32{}
}

func sameFields(a []int32, b []int32) bool {
	return len(a) == len(b) && startsWith(a, b)
}

// startsWith reports whether a list of fields begins with another.
func startsWith(a []int32, prefix []int32) bool {
	if len(prefix) > len(a) {
		return false
	}
	for i := range prefix {
		if a[i] != prefix[i] {
			return false
		}
	}
	return true
}

// effective returns what a literal captures, with no place twice: a place that lies
// inside another captured place is reached through that one, so that no two
// parameters of the literal stand for the same storage.
func (l *lowerer) effective(cf check.Func, fi int32) []capture {
	T := &l.info.Types
	all := []capture{}
	for _, c := range cf.Captures {
		if c.Node == 0 {
			// A variable that no name reaches, which the body of a loop over a
			// function takes whole (see check.Func.State).
			all = append(all, capture{obj: c.Obj, fields: []int32{}, node: cf.Decl})
			continue
		}
		obj, fields := l.capturedPlace(c.Node)
		if cf.Loop && renews(cf, obj) {
			fields = l.untilView(obj, fields)
		}
		all = append(all, capture{obj: obj, fields: fields, node: c.Node, lent: c.Lent, given: c.Given, gave: c.Gave, led: c.Led, toWrite: c.LedToWrite})
	}
	l.asLoopsTake(all, cf, fi)
	for _, c := range all {
		for j, other := range all {
			// The borrow of a view that the body gives another place, where a part of the view is met before that.
			if c.led != 0 && other.obj == c.obj && sameFields(c.fields, other.fields) {
				all[j].led, all[j].toWrite = c.led, c.toWrite
			}
			// A place is taken over with every place that it lies in.
			if c.given && other.obj == c.obj && startsWith(c.fields, other.fields) {
				all[j].given = true
				if other.gave == 0 {
					all[j].gave = c.gave
				}
			}
		}
	}
	out := []capture{}
	for i, c := range all {
		covered := false
		for j, other := range all {
			if i == j || other.obj != c.obj || len(other.fields) > len(c.fields) {
				continue
			}
			if startsWith(c.fields, other.fields) && (len(other.fields) < len(c.fields) || j < i) {
				covered = true
			}
		}
		if covered {
			continue
		}
		c.typ, c.name = l.fieldsOf(c.obj, c.fields)
		if o := l.obj(c.obj); c.led != 0 && !borrows(o) && !windows(o) && !o.Param {
			c.led = 0 // a slice declared without a value, which another assignment made an owner
		}
		switch {
		case c.given && l.calledOnce(c.obj):
			c.given, c.once = false, true
		case c.given:
			c.typ = T.Optional(c.typ)
		case c.led != 0:
			o := l.obj(c.obj)
			c.typ = T.Borrow(c.typ, c.toWrite, !addresses(o))
		}
		out = append(out, c)
	}
	return out
}

// renews reports whether a literal may give a part of a variable from outside of it something else to borrow.
func renews(cf check.Func, obj int32) bool {
	for _, renewed := range cf.Renews {
		if renewed == obj {
			return true
		}
	}
	return false
}

// untilView returns the fields that lead from a variable to the view in which a place lies, where the
// place may hold a borrow, and the fields as they are for any other place. The body of a loop over a
// function may give such a part of a view something else to borrow, as in `w.rows = append(w.rows, r)`,
// and what is said of that afterwards is said of the view (see mir.Func.Leads).
func (l *lowerer) untilView(obj int32, fields []int32) []int32 {
	T := &l.info.Types
	if t, _ := l.fieldsOf(obj, fields); !T.HoldsBorrow(t) {
		return fields
	}
	for i := range fields {
		kept := []int32{}
		kept = append(kept, fields[:i]...)
		if t, _ := l.fieldsOf(obj, kept); T.IsView(t) {
			return kept
		}
	}
	return fields
}

// asLoopsTake has a literal, by its number, capture a view whole where the body of a loop over a function in it does that
// for a part of the view: the body is lent what the literal was.
func (l *lowerer) asLoopsTake(all []capture, cf check.Func, fi int32) {
	for _, body := range l.info.Funcs {
		within, at := false, body.Outer
		for body.Loop && !cf.Loop && !within && at >= 0 && l.info.Funcs[at].Lit {
			within, at = at == fi, l.info.Funcs[at].Outer
		}
		for i := 0; within && i < len(body.Captures); i++ {
			if body.Captures[i].Node == 0 {
				continue
			}
			obj, fields := l.capturedPlace(body.Captures[i].Node)
			for j := 0; j < len(all) && renews(body, obj); j++ {
				if whole := l.untilView(obj, fields); all[j].obj == obj && startsWith(all[j].fields, whole) {
					all[j].fields = whole
				}
			}
		}
	}
}

// fieldsOf returns the type and the name of the place that a list of fields leads to from a
// variable.
func (l *lowerer) fieldsOf(obj int32, fields []int32) (types.Type, string) {
	T := &l.info.Types
	o := l.obj(obj)
	t, name := o.Type, o.Name
	for i, f := range fields {
		u := T.Underlying(t)
		if T.Points(u) {
			u = T.Underlying(T.Elem(u))
		}
		field := T.Field(u, int(f))
		if !l.promotes(t, fields[i:]) {
			name += "." + field.Name
		}
		t = field.Type
	}
	return t, name
}

// promotes reports whether the first of some fields is an embedded one that the program can leave
// out, since the next one that is not embedded, or the last one, is found without it.
func (l *lowerer) promotes(t types.Type, fields []int32) bool {
	T := &l.info.Types
	of := t
	for i, f := range fields {
		u := T.Underlying(of)
		if T.Points(u) {
			u = T.Underlying(T.Elem(u))
		}
		field := T.Field(u, int(f))
		of = field.Type
		if field.Embedded && i+1 < len(fields) {
			continue
		}
		sel := T.Lookup(t, field.Name)
		if i == 0 || sel.Kind != types.FieldSel || len(sel.Path) != i+1 {
			return false
		}
		for k, step := range sel.Path {
			if step != fields[k] {
				return false
			}
		}
		return true
	}
	return false
}

// initial reports whether a literal runs only while the program is initialized: it is
// written in an `init` function or in the value of a package variable, and neither it
// nor a literal around it escapes.
func (l *lowerer) initial(fi int32) bool {
	for fi >= 0 && l.info.Funcs[fi].Lit {
		if l.info.Funcs[fi].Escapes {
			return false
		}
		fi = l.info.Funcs[fi].Outer
	}
	if fi < 0 {
		return true
	}
	f := l.info.Funcs[fi]
	return f.Name == "init" && !f.Method
}

// lentGlobals adds to what a literal captures the package variables that it names, or
// that a literal inside it names. A literal that runs while the package is
// initialized is lent them like the variables of the function around it, so that it
// never writes one by name, and what it does to them is seen where it is called.
func (l *lowerer) lentGlobals(node int32, caps []capture) []capture {
	if l.tree.Node(node).Kind == syntax.NodeIdent {
		obj := l.info.Ref[node]
		if _, ok := l.globals[obj]; !ok || obj == 0 {
			return caps
		}
		for _, c := range caps {
			if c.obj == obj {
				return caps
			}
		}
		o := l.obj(obj)
		caps = append(caps, capture{obj: obj, fields: []int32{}, typ: o.Type, name: o.Name, node: node})
		return caps
	}
	for _, child := range l.tree.Children(node) {
		caps = l.lentGlobals(child, caps)
	}
	return caps
}

// foreign reports whether a variable is one the literal being lowered captures: it
// belongs to a function around the literal, or it is a package variable that the
// literal is lent.
func (l *lowerer) foreign(obj int32) bool {
	if l.fn < 0 || !l.info.Funcs[l.fn].Lit {
		return false
	}
	o := l.obj(obj)
	if o.Kind == check.ObjVar && o.Func == -1 {
		for _, c := range l.caps {
			if c.obj == obj {
				return true
			}
		}
		return false
	}
	return o.Kind == check.ObjVar && o.Func != -1 && o.Func != l.origin(l.fn)
}

// resolve turns a path that starts at a variable of a function around the literal
// into one that starts at the parameter which stands for the captured place.
func (l *lowerer) resolve(p path) path {
	fields := []int32{}
	match := func() int {
		for i, c := range l.caps {
			if c.obj == p.cap && sameFields(c.fields, fields) {
				return i
			}
		}
		return -1
	}
	rest := 0
	found := match()
	for found < 0 && rest < len(p.steps) {
		s := p.steps[rest]
		if s.as != types.Invalid || (!s.deref && s.field < 0) {
			break
		}
		rest++
		if s.deref {
			continue
		}
		fields = append(fields, int32(s.field))
		found = match()
	}
	if found < 0 {
		broken("a place of another function that the literal did not capture")
	}
	out := path{root: mir.LocalPlace(l.f.Params[found]), typ: l.caps[found].typ, steps: []step{}}
	if l.caps[found].holder != mir.NotHolder {
		out = l.opened(l.caps[found], l.f.Params[found], p.at)
	}
	if l.caps[found].given || l.caps[found].led != 0 {
		at := l.received[found]
		out = path{root: mir.LocalPlace(at), typ: l.f.Locals[at].Type, steps: []step{}}
	}
	for i := rest; i < len(p.steps); i++ {
		out.steps = append(out.steps, p.steps[i])
	}
	return out
}

// settleCaptures marks the captured places a literal never writes through as read
// only, once its body is lowered.
func (l *lowerer) settleCaptures(fi int32) {
	f := l.prog.Funcs[l.funcAt[fi]]
	// The program gets its types when lowering ends; the analysis needs them now.
	now := l.prog
	now.Types = l.info.Types
	written := mir.Written(now, f)
	for i := 0; i < int(f.Captures); i++ {
		if p := f.Params[i]; !written[p] {
			f.Locals[p].ReadOnly = true
		}
	}
}

// captured returns the places a literal captures as the function value takes them:
// lent where they are while the literal borrows, and copied or moved in when it owns
// what it captured. No code of the program runs here: the places are variables and
// fields.
func (l *lowerer) captured(fi int32, owning bool, span source.Span) []mir.Arg {
	out, _ := l.capturedWith(fi, owning, span)
	return out
}

// capturedWith is captured, and returns beside it what a literal that owns its
// environment borrows: for each place that it holds without owning it, the temporary
// that stands for the place, as the carrier of the function value takes it.
func (l *lowerer) capturedWith(fi int32, owning bool, span source.Span) ([]mir.Arg, []mir.Arg) {
	T := &l.info.Types
	callee := l.prog.Funcs[l.funcAt[fi]]
	out := []mir.Arg{}
	sources := []mir.Arg{}
	if l.info.Funcs[fi].Loop {
		l.putOffAhead(fi)
	}
	for i, c := range l.lits[fi] {
		p := path{typ: l.obj(c.obj).Type, steps: []step{}, at: l.span(c.node)}
		switch {
		case c.late > 0:
			arg := l.handsOver(c)
			if callee.Locals[callee.Params[i]].ReadOnly {
				arg.Pass = mir.PassRef
			}
			out = append(out, arg)
			continue
		case c.holder != mir.NotHolder:
			p.root, p.typ = mir.LocalPlace(l.held[c.obj]), c.typ
		case l.foreign(c.obj):
			p.cap = c.obj
		default:
			p.root = l.variable(c.obj)
		}
		for _, f := range c.fields {
			p.steps = append(p.steps, step{field: int(f)})
		}
		place, _ := l.commit(p)
		if c.led != 0 {
			out = append(out, l.lendsOut(fi, c, place, callee.Locals[callee.Params[i]].ReadOnly))
			continue
		}
		v := mir.Copy(place, c.typ)
		v.Span = l.span(c.node) // where the literal uses the place
		if owning {
			v.Span = span
		}
		arg := mir.Arg{Value: v, Pass: mir.PassInout}
		if c.once {
			l.spend(c.obj, v.Span)
		}
		switch {
		case c.given:
			// The place leaves the function here, in the slot that the literal is handed.
			v.Type = T.Elem(c.typ)
			if l.info.Funcs[fi].Loop && c.gave != 0 {
				v.Span = l.span(c.gave)
			}
			slot := mir.LocalPlace(l.slot(fi, c.typ, span))
			l.build(slot, mir.AltPresent, []mir.Operand{v}, span)
			if l.info.Funcs[fi].Loop {
				l.lentOut[fi] = append(l.lentOut[fi], handedOut{k: i, slot: slot.Root, place: place, typ: c.typ})
			}
			arg.Value = mir.Copy(slot, c.typ)
			if owning {
				if arg.Pass = mir.PassCopy; !T.IsCopy(c.typ) {
					arg.Value, arg.Pass = l.give(arg.Value), mir.PassMove
				}
			}
		case owning && c.lent:
			// Borrowed where it is. A temporary stands for the place, for the
			// function value and for its carrier.
			if callee.Locals[callee.Params[i]].ReadOnly {
				arg.Pass = mir.PassRef
			}
			at := l.stand(place, c.typ, arg.Pass == mir.PassInout, l.span(c.node))
			arg.Value = mir.Copy(mir.LocalPlace(at), c.typ)
			arg.Value.Span = l.span(c.node)
			sources = append(sources, arg)
		case owning:
			if T.HoldsBorrow(c.typ) {
				sources = append(sources, l.behind(place, c.typ, l.span(c.node)))
			}
			if arg.Pass = mir.PassCopy; !T.IsCopy(c.typ) {
				arg.Value, arg.Pass = l.give(v), mir.PassMove
			}
		case callee.Locals[callee.Params[i]].ReadOnly:
			arg.Pass = mir.PassRef
		}
		out = append(out, arg)
	}
	return out, sources
}

// behind returns what the carrier of a function value holds for a view that the value was
// made of: a temporary that stands for what the view at a place borrows. The function value
// has the view itself, or a copy of it, so the place is as free as it was. The carrier reads
// nothing there.
func (l *lowerer) behind(place mir.Place, t types.Type, span source.Span) mir.Arg {
	source := mir.Copy(mir.LocalPlace(l.stand(mir.Lent(place), t, false, span)), t)
	source.Span = span
	return mir.Arg{Value: source, Pass: mir.PassRef}
}

// carried is what lowering knows of a carrier: the owner that it borrows, and what
// that owner borrows from, as the carrier holds it.
type carried struct {
	owner   int32
	sources []mir.Arg
}

// carriedBy returns what a carrier borrows, for an operand that reads one whole.
func (l *lowerer) carriedBy(o mir.Operand) (carried, bool) {
	if o.Kind != mir.OperandCopy || o.Place.Global || len(o.Place.Proj) != 0 {
		return carried{}, false
	}
	c, ok := l.carriers[o.Place.Root]
	return c, ok
}

// carries reports whether a variable holds a function value that borrows: the result
// of a call of a function with `from`, or a function literal that such a function
// returns. Lowering then makes two locals of it (see carryInto).
func (l *lowerer) carries(o check.Object) bool {
	if o.Param || o.Kind != check.ObjVar {
		return false
	}
	return len(o.Lenders) > 0 || (o.Lit != 0 && l.info.Funcs[o.Lit-1].Returned)
}

// carry makes the carrier of an owner that holds a function value which borrows, and
// returns it. sources is what the owner borrows from: temporaries that stand for
// places, each passed as the carrier holds it.
//
// The owner is where the function value is: it is moved, and freed where it dies. The
// ownership checker cannot see in it what it borrows from. The carrier is a function
// value of the same type that borrows the owner and every source, and calls the owner
// with what it is given. Every call and every lending goes through the carrier, so
// the sources stay lent up to the last use, by the rules that hold for any function
// value that borrows. A move takes the owner, and the new owner gets a carrier of its
// own with the same sources.
func (l *lowerer) carry(owner int32, sources []mir.Arg, span source.Span) mir.Operand {
	T := &l.info.Types
	t := l.f.Locals[owner].Type
	l.f.Locals[owner].Carried = true
	sig := T.Underlying(t)
	held := mir.Arg{Value: mir.Copy(mir.LocalPlace(owner), t), Pass: mir.PassRef}
	given := sources // as an adapter passes them on, to a value of another type
	if T.IsMutating(t) {
		held.Pass = mir.PassInout
	} else {
		// A function value of a type that promises to change nothing it captured
		// writes through none of its sources, also where one was lent for writing:
		// the temporary that stands for that source keeps it to itself all the same.
		reading := []mir.Arg{}
		for _, source := range sources {
			if source.Pass == mir.PassInout {
				source.Pass = mir.PassRef
			}
			reading = append(reading, source)
		}
		sources = reading
	}
	// One function for each type of function value and each list of sources.
	key := "carrier " + strconv.Itoa(int(t)) + " " + strconv.Itoa(int(held.Pass))
	for _, s := range sources {
		key += " " + strconv.Itoa(int(s.Value.Type)) + " " + strconv.Itoa(int(s.Pass))
	}
	name := l.valueName[key]
	if name == "" {
		name = l.prefix(l.f.Pkg) + "." + T.String(t) + ".carrier"
		first := name
		for n := 2; l.written(name); n++ {
			name = first + "$" + strconv.Itoa(n)
		}
		l.valueName[key] = name
	}
	fn, ok := l.thunks[name]
	if !ok {
		params := []mir.Local{paramFor("", t, held.Pass)}
		for _, s := range sources {
			params = append(params, paramFor("", s.Value.Type, s.Pass))
		}
		first := len(params)
		passes := []mir.PassKind{}
		for i := 0; i < T.Count(sig); i++ {
			pass := mir.PassAt(*T, sig, i)
			passes = append(passes, pass)
			params = append(params, paramFor("", T.At(sig, i), pass))
		}
		results := []types.Type{}
		rt := T.LentResults(sig)
		for i := 0; i < T.Count(rt); i++ {
			results = append(results, T.At(rt, i))
		}
		fn = l.thunk(name, span, params, results, int32(first), sig, func(ps []int32, rs []int32) {
			args := []mir.Arg{}
			for i, pass := range passes {
				args = append(args, l.forwarded(ps, first+i, pass, span))
			}
			dests := []mir.Place{}
			for _, r := range rs {
				dests = append(dests, mir.LocalPlace(r))
			}
			l.handsOn(mir.Term{Kind: mir.TermCallValue, A: mir.Copy(mir.LocalPlace(ps[0]), t), Args: args, Dests: dests, Span: span})
		})
		made := l.prog.Funcs[fn]
		made.Carrier = true
		l.prog.Funcs[fn] = made
		l.thunks[name] = fn
	}
	all := []mir.Arg{held}
	all = append(all, sources...)
	o := l.closure(t, fn, all, false, span)
	l.carriers[o.Place.Root] = carried{owner: owner, sources: given}
	return o
}

// carryInto declares a variable that holds a function value which borrows. The
// variable is the carrier; the value goes to an owner without a name that lives as
// long as the variable does, and is freed where the variable ends.
func (l *lowerer) carryInto(obj int32, v mir.Operand, span source.Span) {
	t := l.obj(obj).Type
	sources := []mir.Arg{}
	if c, ok := l.carriedBy(v); ok {
		sources = c.sources
	}
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Carried: true, Span: span})
	owner := int32(len(l.f.Locals) - 1)
	if l.loose {
		l.keep(owner)
	} else {
		l.declared(owner)
	}
	v.Type = t
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: mir.LocalPlace(owner), A: l.give(v), Span: span})
	carrier := l.carry(owner, sources, span)
	dest := l.variable(obj)
	l.set(dest, carrier, span)
	l.carriers[dest.Root] = carried{owner: owner, sources: sources}
}

// outerWindow reports whether a place is a variable that holds a window, which the literal captured whole.
func (l *lowerer) outerWindow(p mir.Place) bool {
	for i, c := range l.caps {
		if !p.Global && len(p.Proj) == 0 && l.f.Params[i] == p.Root {
			return len(c.fields) == 0 && windows(l.obj(c.obj)) && !l.info.Types.IsCopy(l.obj(c.obj).Type)
		}
	}
	return false
}

// closure makes a function value from a function and what it holds.
func (l *lowerer) closure(t types.Type, fn int32, held []mir.Arg, owning bool, span source.Span) mir.Operand {
	args, passes := []mir.Operand{}, []mir.PassKind{}
	for _, arg := range held {
		args = append(args, arg.Value)
		passes = append(passes, arg.Pass)
	}
	local := l.temp(t, span)
	if !owning {
		l.f.Locals[local].Dependent = true
	}
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvClosure, Dest: mir.LocalPlace(local), Func: fn, Args: args, Passes: passes, Flag: owning, Span: span})
	return mir.Copy(mir.LocalPlace(local), t)
}

// funcLit lowers a function literal that is not called where it is written.
func (l *lowerer) funcLit(node int32) mir.Operand {
	return l.literalAs(node, l.typeOf(node))
}

// literalAs is funcLit for a literal that becomes a value of the function type t.
func (l *lowerer) literalAs(node int32, t types.Type) mir.Operand {
	fi, ok := l.literal(node)
	if !ok {
		broken("a function literal the checker did not record")
	}
	owning := l.info.Funcs[fi].Escapes
	span := l.span(node)
	held, sources := l.capturedWith(fi, owning, span)
	if !owning && l.heldBack(node) {
		// An argument of a deferred call: it is given all that the literal holds, and makes the
		// literal when it runs. It then owns what the literal took over, and what the literal
		// reaches is reached where it is by then, as by a literal that the statement calls.
		at := l.temp(t, span)
		l.f.Locals[at].Dependent = true
		l.lends[at] = lentFunc{fn: l.funcAt[fi], held: held, typ: t, span: span}
		return mir.Copy(mir.LocalPlace(at), t)
	}
	o := l.closure(t, l.funcAt[fi], held, owning, span)
	if owning && l.info.Funcs[fi].Returned {
		// A function with `from` returns the literal: it borrows what the clause
		// names, and is used through a carrier until it is returned.
		return l.carry(o.Place.Root, sources, span)
	}
	return o
}

// namedFunc returns the function a name stands for where it is used as a value, or
// -1.
func (l *lowerer) namedFunc(node int32) int32 {
	if at := l.info.Inst[node]; at != 0 && !l.info.Funcs[at-1].Method {
		// A function with type parameters, with its type arguments. A method of an
		// instance of a type is selected on a value, and is no function by itself.
		return l.funcFor(at - 1)
	}
	if l.tree.Node(node).Kind != syntax.NodeIdent {
		return -1
	}
	obj := l.info.Ref[node]
	if obj == 0 || l.obj(obj).Kind != check.ObjFunc {
		return -1
	}
	return l.obj(obj).Func
}

// isMethodValue reports whether a selector is a method that is not called.
func (l *lowerer) isMethodValue(node int32) bool {
	if l.tree.Node(node).Kind != syntax.NodeSelector || l.info.Sel[node] == 0 {
		return false
	}
	kind := l.selection(l.info.Sel[node]).Kind
	return kind == types.MethodSel || kind == types.InterfaceSel
}

// local returns a parameter of a function the compiler writes, for a value that is
// passed the given way.
func paramFor(name string, t types.Type, pass mir.PassKind) mir.Local {
	p := mir.Local{Kind: mir.LocalParam, Name: name, Type: t}
	switch pass {
	case mir.PassInout:
		p.Ref = true
	case mir.PassRef:
		p.Ref, p.ReadOnly = true, true
	case mir.PassLend:
		p.Dependent = true
	}
	return p
}

// forward returns a parameter of a function the compiler writes as an argument of
// the call the function makes, passed the given way.
func forward(local int32, t types.Type, pass mir.PassKind) mir.Arg {
	if pass == mir.PassMove {
		return mir.Arg{Value: mir.Move(mir.LocalPlace(local), t), Pass: pass}
	}
	return mir.Arg{Value: mir.Copy(mir.LocalPlace(local), t), Pass: pass}
}

// forwarded returns parameter i of a function the compiler writes for a function value, as an
// argument of the call it makes. Where the result of the call is a function value that borrows
// from the parameter, a temporary stands for it, as it does in a call that a program makes.
func (l *lowerer) forwarded(ps []int32, i int, pass mir.PassKind, span source.Span) mir.Arg {
	arg := forward(ps[i], l.f.Locals[ps[i]].Type, pass)
	if !l.f.NamesWhole(ps[i]) || pass == mir.PassCopy || pass == mir.PassMove || !l.f.Locals[l.f.Results[0]].Carried {
		return arg
	}
	at := l.standFor(arg.Value.Place, arg.Value.Type, pass == mir.PassInout, pass == mir.PassInout, span)
	arg.Value = mir.Copy(mir.LocalPlace(at), arg.Value.Type)
	return arg
}

// handsOn makes the one call of a function that the compiler writes, or one of its calls where
// it has several, and returns what that yields: where it is a function value that borrows, the
// result stays lent with the argument it borrows from up to the return.
func (l *lowerer) handsOn(t mir.Term) {
	if len(l.f.From) == 0 || !l.f.Locals[l.f.Results[0]].Carried {
		l.invoke(t)
		return
	}
	now := l.typed()
	yields := now.Yields(t)
	if len(yields) == 0 {
		broken("a call that yields a function value which borrows from nothing it is given")
	}
	sources, after := []mir.Arg{}, []lentPart{}
	for _, callee := range yields {
		if len(callee.Path) == 0 {
			if on := t.Args[callee.Arg].Value; callee.Viewed && !callee.Self && on.Reads() {
				// The argument is a view, and the result borrows what that does.
				sources = append(sources, l.behind(on.Place, on.Type, t.Span))
			}
			continue
		}
		if part := l.partLent(&t.Args[callee.Arg], callee.Path, t.Span); part.write {
			after = append(after, part)
		} else {
			sources = append(sources, l.partHeld(part))
		}
	}
	l.invoke(t)
	for _, part := range after {
		sources = append(sources, l.partHeld(part))
	}
	for _, callee := range yields {
		source := t.Args[callee.Arg]
		if len(callee.Path) > 0 || callee.Viewed && !callee.Self && source.Value.Reads() {
			continue
		}
		switch source.Pass {
		case mir.PassMove, mir.PassCopy:
			continue // taken over: the caller knows what it borrowed from
		case mir.PassLend:
			source.Pass = mir.PassRef
		}
		sources = append(sources, source)
	}
	if len(sources) > 0 {
		l.carry(t.Dests[0].Root, sources, t.Span)
	}
}

// methodValue lowers `x.M` that is not called: a function value that holds x. The
// function is one the compiler writes, which takes x first and calls the method.
func (l *lowerer) methodValue(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	// In a function with type parameters the shared value may be what one of them stands for.
	on := l.typeOf(l.strip(n.A))
	behind := T.Under(on) == types.KindPointer && T.IsShared(T.Elem(T.Underlying(on)))
	if mark := l.info.Aux[node]; mark == check.ValueShares || mark != check.ValueLent && (T.IsShared(on) || behind) {
		return l.sharedMethod(node, behind)
	}
	span := n.Span
	sel := l.selection(l.info.Sel[node])
	owning := l.info.Aux[node] != check.ValueLent
	receiver := l.selected(n.A, sel)
	xt := l.typeOf(n.A)
	if T.Points(xt) || (T.Under(xt) == types.KindRaw && !l.ownMethod(n.A, sel)) {
		xt = T.Elem(T.Underlying(xt))
	}
	callee := check.Func{}
	recvType := xt
	recvPass := mir.PassRef
	name := ""
	gives := false // the method takes the receiver over
	if sel.Kind == types.MethodSel {
		if len(sel.Path) > 0 {
			receiver.steps = append(receiver.steps, step{deref: true}) // as in a call of the method
		}
		for _, field := range sel.Path {
			receiver.steps = append(receiver.steps, step{field: int(field)})
		}
		receiver.steps = append(receiver.steps, step{deref: true})
		callee = l.info.Funcs[sel.Method.Func]
		recvType = l.obj(callee.Recv).Type
		if l.passOf(callee.Recv) == mir.PassInout {
			recvPass = mir.PassInout
		}
		gives = callee.Recv != 0 && l.obj(callee.Recv).Mode == types.ModeSink && !T.IsCopy(recvType)
		name = l.prog.Funcs[l.funcAt[sel.Method.Func]].Name + ".value"
	} else {
		callee = l.info.Funcs[sel.Asked.Func]
		// One function for each type and method. Two types may be written alike: an
		// interface without a name in two packages, a type declared in two functions.
		// Each gets a function of its own, and a name of its own.
		key := strconv.Itoa(int(xt)) + "." + sel.Asked.Name
		name = l.valueName[key]
		if name == "" {
			name = l.prefix(l.f.Pkg) + "." + T.String(xt) + "." + sel.Asked.Name + ".value"
			first := name
			for n := 2; l.written(name); n++ {
				name = first + "$" + strconv.Itoa(n)
			}
			l.valueName[key] = name
		}
		if sel.Asked.Mode == types.ModeInout {
			recvPass = mir.PassInout
		}
		gives = sel.Asked.Mode == types.ModeSink && !T.IsCopy(xt)
	}
	heldType := recvType
	if gives {
		// The function value holds the receiver in a slot, which its one call empties: what is
		// never called frees the receiver with the slot.
		heldType, recvPass, owning = T.Optional(recvType), mir.PassInout, true
	}
	fn, ok := l.thunks[name]
	if !ok {
		// The receiver is what the function value captured, which is the variable itself.
		params := []mir.Local{paramFor("", heldType, recvPass)}
		more, passes := l.paramsOf(callee)
		params = append(params, more...)
		fn = l.thunk(name, span, params, l.resultsOf(callee), 1, callee.Sig, func(ps []int32, rs []int32) {
			rest := func() []mir.Arg {
				out := []mir.Arg{}
				for i, pass := range passes {
					out = append(out, l.forwarded(ps, i+1, pass, span))
				}
				return out
			}
			dests := []mir.Place{}
			for _, r := range rs {
				dests = append(dests, mir.LocalPlace(r))
			}
			from := ps[0]
			self := mir.Copy(mir.LocalPlace(from), recvType)
			if gives {
				from = l.temp(recvType, span)
				l.emptied(ps[0], heldType, from, "a `once func` was called a second time", span)
				self = l.give(mir.Copy(mir.LocalPlace(from), recvType))
			}
			switch {
			case sel.Kind == types.MethodSel:
				args := []mir.Arg{{Value: self, Pass: l.passOf(callee.Recv)}}
				args = append(args, rest()...)
				l.handsOn(mir.Term{Kind: mir.TermCall, Func: l.funcAt[sel.Method.Func], Args: args, Dests: dests, Span: span})
			case T.IsUnion(xt):
				l.dispatch(from, xt, sel.Asked.Name, sel.Asked.Pkg, gives, rest, dests, span)
			default:
				args := []mir.Arg{{Value: self, Pass: mir.PassLend}}
				if gives {
					args[0].Pass = mir.PassMove
				} else if recvPass == mir.PassInout {
					args[0].Pass = mir.PassInout
				}
				args = append(args, rest()...)
				l.handsOn(mir.Term{Kind: mir.TermCallMethod, Slot: sel.Index, Args: args, Dests: dests, Span: span})
			}
		})
		bound := l.prog.Funcs[fn]
		bound.Bound = true
		l.prog.Funcs[fn] = bound
		l.thunks[name] = fn
	}
	place, _ := l.commit(receiver)
	v := mir.Copy(place, recvType)
	v.Span = l.span(n.A)
	held := mir.Arg{Value: v, Pass: recvPass}
	if gives {
		slot := l.temp(heldType, span)
		l.f.Locals[slot].Slot = true
		l.build(mir.LocalPlace(slot), mir.AltPresent, []mir.Operand{l.give(v)}, span)
		held = mir.Arg{Value: l.give(mir.Copy(mir.LocalPlace(slot), heldType)), Pass: mir.PassMove}
		return l.closure(l.typeOf(node), fn, []mir.Arg{held}, true, span)
	}
	if owning {
		held.Pass = mir.PassCopy
		if !T.IsCopy(recvType) {
			held.Value, held.Pass = l.give(v), mir.PassMove
		}
		return l.closure(l.typeOf(node), fn, []mir.Arg{held}, true, span)
	}
	if !l.heldBack(node) || l.loops == 0 && !l.isTemp(v) {
		return l.closure(l.typeOf(node), fn, []mir.Arg{held}, false, span)
	}
	// An argument of a deferred call. A value that was made for the call belongs to the
	// deferred call. A place that a loop may come back to is found here, once, and it is what
	// the deferred call is given.
	if !l.isTemp(v) {
		held.Value.Place = mir.LocalPlace(l.stand(place, recvType, recvPass == mir.PassInout, v.Span))
	}
	o := l.closure(l.typeOf(node), fn, []mir.Arg{held}, false, span)
	l.lends[o.Place.Root] = lentFunc{fn: fn, held: []mir.Arg{held}, typ: o.Type, span: span, whole: sel.Kind == types.MethodSel && l.obj(callee.Recv).Whole}
	return o
}

// heldBack reports whether an expression is an argument of the call that a `defer` statement holds
// back. One of a call that runs before, to compute an argument, is none.
func (l *lowerer) heldBack(node int32) bool {
	if l.deferring == 0 {
		return false
	}
	list := l.tree.Node(l.deferring).B
	for i := 0; i < l.tree.ListLen(list); i++ {
		if l.strip(l.tree.ListAt(list, i)) == node {
			return true
		}
	}
	return false
}

// unionMethod returns the function that calls a method which a union lists, and whose result
// borrows, on the member that the union holds, and how the union goes to it. The function is
// one the compiler writes, with the clause that the union lists: what a call of it yields is
// held as what every other function with that clause does, whichever member the method is of.
func (l *lowerer) unionMethod(ut types.Type, asked types.IMethod, span source.Span) (int32, mir.PassKind) {
	T := &l.info.Types
	callee := l.info.Funcs[asked.Func]
	pass := mir.PassLend
	switch {
	case asked.Mode == types.ModeInout:
		pass = mir.PassInout
	case l.info.Names(callee, callee.Recv):
		pass = mir.PassRef
	case T.IsCopy(ut):
		pass = mir.PassCopy
	}
	key := "union " + strconv.Itoa(int(ut)) + "." + asked.Name + "." + strconv.Itoa(int(asked.Pkg))
	name := l.valueName[key]
	if name == "" {
		name = l.prefix(l.f.Pkg) + "." + T.String(ut) + "." + asked.Name + ".switch"
		first := name
		for n := 2; l.written(name); n++ {
			name = first + "$" + strconv.Itoa(n)
		}
		l.valueName[key] = name
	}
	if fn, ok := l.thunks[name]; ok {
		return fn, pass
	}
	params := []mir.Local{paramFor("", ut, pass)}
	more, passes := l.paramsOf(callee)
	params = append(params, more...)
	fn := l.thunkOf(name, span, params, l.resultsOf(callee), 0, 1, callee.Sig, func(ps []int32, rs []int32) {
		dests := []mir.Place{}
		for _, r := range rs {
			dests = append(dests, mir.LocalPlace(r))
		}
		l.dispatch(ps[0], ut, asked.Name, asked.Pkg, false, func() []mir.Arg {
			out := []mir.Arg{}
			for i, pass := range passes {
				out = append(out, l.forwarded(ps, i+1, pass, span))
			}
			return out
		}, dests, span)
	})
	l.thunks[name] = fn
	return fn, pass
}

// paramsOf returns the parameters of a function that the compiler writes to take what another
// function does, and how each is passed. What that function takes as the variable that owns a
// slice, this one takes the same way: it hands it on.
func (l *lowerer) paramsOf(callee check.Func) ([]mir.Local, []mir.PassKind) {
	params, passes := []mir.Local{}, []mir.PassKind{}
	for _, obj := range callee.Params {
		o := l.obj(obj)
		pass := l.passTo(callee, obj)
		passes = append(passes, pass)
		param := paramFor(o.Name, o.Type, pass)
		param.Whole = param.Ref && o.Whole
		params = append(params, param)
	}
	return params, passes
}

// resultsOf returns the types of what a call of a function yields.
func (l *lowerer) resultsOf(callee check.Func) []types.Type {
	results := []types.Type{}
	switch {
	case len(callee.Results) == 1 && l.info.Lends(callee):
		results = append(results, l.lentType(callee, 0))
	case callee.Fails:
		results = append(results, l.resultType(callee))
	default:
		for i, obj := range callee.Results {
			t := l.obj(obj).Type
			if l.info.LendsAt(callee, i) {
				t = l.lentType(callee, i)
			}
			results = append(results, t)
		}
	}
	return results
}

// dispatch calls a method that a union lists on the member a local holds: a switch on
// the tag, and a direct call of the method of each member. rest makes the arguments
// after the receiver, once for each member.
//
// With consumes set the union lists the method as `sink` and the local owns the value:
// a method with a `sink` receiver takes over the member it is called on, and any other
// method is lent it, so that what it leaves dies with the local.
func (l *lowerer) dispatch(held int32, ut types.Type, name string, pkg int32, consumes bool, rest func() []mir.Arg, dests []mir.Place, span source.Span) {
	T := &l.info.Types
	done := l.block()
	targets := []int32{}
	for i := 0; i < T.NumMembers(ut); i++ {
		targets = append(targets, l.block())
	}
	l.split(held, ut, targets, span)
	for i := 0; i < T.NumMembers(ut); i++ {
		l.cur = targets[i]
		own := T.LookupFrom(T.Member(ut, i), name, pkg)
		if own.Kind != types.MethodSel {
			broken("a member of a union without a method the union lists")
		}
		own = l.reached(own)
		method := l.info.Funcs[own.Method.Func]
		place := mir.Payload(held, i)
		for _, field := range own.Path {
			place = mir.Field(place, int(field))
		}
		pass := l.passTo(method, method.Recv)
		if l.info.Names(method, method.Recv) {
			// What the result borrows from: a temporary stands for the member, which is
			// known here and not where the call has returned.
			place = mir.LocalPlace(l.standFor(place, l.obj(method.Recv).Type, pass == mir.PassInout, pass == mir.PassInout, span))
		}
		args := []mir.Arg{{Value: mir.Copy(place, l.obj(method.Recv).Type), Pass: pass}}
		if pass == mir.PassMove {
			if !consumes || len(own.Path) > 0 {
				broken("a method of a member of a union that takes over a receiver it is only lent")
			}
			args[0].Value = mir.Move(place, l.obj(method.Recv).Type)
		}
		args = append(args, rest()...)
		if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
			l.dead()
		}
		t := mir.Term{Kind: mir.TermCall, Func: l.funcAt[own.Method.Func], Args: args, Dests: dests, Then: done, Span: span}
		if !l.info.Types.Borrows(method.Sig) {
			l.end(t)
			continue
		}
		l.handsOn(t)
		l.jump(done, span)
	}
	l.cur = done
}

// callValue lowers a call through a function value. A literal that is called where it
// is written is called like any function, with what it captures passed first. Any
// other function value is called where it is: the call needs the place alone, since
// the function may change what it holds.
func (l *lowerer) callValue(node int32) []mir.Operand {
	n := l.tree.Node(node)
	span := n.Span
	callee := l.info.Funcs[l.callOf(node).Func]
	fn := l.strip(n.A)
	if l.tree.Node(fn).Kind == syntax.NodeFuncLit {
		fi, ok := l.literal(fn)
		if !ok {
			broken("a function literal the checker did not record")
		}
		rest := l.apart(l.arguments(node, callee), l.takesNow(node, fi), span)
		held := l.captured(fi, false, l.span(fn))
		return l.yielding(node, callee, rest, false, func(args []mir.Arg, dests []mir.Place) mir.Term {
			held = append(held, args...)
			return mir.Term{Kind: mir.TermCall, Func: l.funcAt[fi], Args: held, Dests: dests, Span: span}
		}, span)
	}
	at := mir.Place{}
	t := l.typeOf(fn)
	rest, waits := []pending{}, l.deferring == node
	if l.info.Types.IsOnce(t) && l.placeUnder(fn) {
		// The call uses the function up: one that is only lent with the call that stands for
		// it, and one that the function owns by moving it to where it is called.
		obj := int32(0)
		if at := l.renamedFrom(fn); l.tree.Node(at).Kind == syntax.NodeIdent {
			obj = l.info.Ref[at]
		}
		from := l.pathFor(fn, true)
		rest = l.argumentsBeside(from, node, callee)
		at, _ = l.commit(from)
		return l.yielding(node, callee, rest, false, func(args []mir.Arg, dests []mir.Place) mir.Term {
			if l.calledOnce(obj) {
				l.spend(obj, l.span(fn))
			} else {
				at = l.usedUp(at, t, l.span(fn), waits)
			}
			return mir.Term{Kind: mir.TermCallValue, A: mir.Copy(at, t), Args: args, Dests: dests, Span: span}
		}, span)
	}
	if l.placeUnder(fn) || l.staysUnder(fn) {
		// Also a place seen through a conversion between names for one type, as
		// `Fn(h.f)(1)`: the function is called where it is, as the checker held it.
		// So is one that stays in what the expression made, as `mk().list[0](1)`.
		// Where an argument gives a borrow on the way there another place, the function that is
		// called would be another one than the call names.
		from := l.pathFor(fn, l.info.Types.IsMutating(t))
		rest = l.argumentsBeside(from, node, callee)
		at, _ = l.commit(from)
	} else {
		// A function value that is made for the call is held until the call is over.
		at = l.hold(l.fix(l.value(fn, types.Invalid), span), span)
		if l.info.Types.IsOnce(t) {
			at = l.usedUp(at, t, l.span(fn), waits)
		}
		rest = l.arguments(node, callee)
	}
	return l.yielding(node, callee, rest, false, func(args []mir.Arg, dests []mir.Place) mir.Term {
		return mir.Term{Kind: mir.TermCallValue, A: mir.Copy(at, t), Args: args, Dests: dests, Span: span}
	}, span)
}

// argumentsBeside is arguments for a call of a function value that a path leads to, which is held meanwhile, as
// reserveLed holds an argument. A mark on the local tells the messages what it is about: see mir.Local.
func (l *lowerer) argumentsBeside(from path, node int32, callee check.Func) []pending {
	n := l.tree.Node(node)
	if from.cap != 0 {
		from = l.resolve(from)
	}
	held, holding := l.holdLed(from.root, l.span(n.A), n.B, -1)
	if holding {
		l.f.Locals[held].Receiver, l.f.Locals[held].Part = true, true
	}
	args := l.arguments(node, callee)
	if holding {
		l.stand(mir.LocalPlace(held), l.f.Locals[held].Type, false, n.Span)
	}
	return args
}

// ---- Functions the compiler writes

// frame is the state of the function being lowered, kept while the compiler writes
// another function on the way.
type frame struct {
	fn      int32
	f       mir.Func
	cur     int32
	locals  map[int32]int32
	jumps   map[int32]jump
	through int32
	scopes  []scope
	falls   int
	gone    map[int32]bool
	loose   bool
	writes  bool
	unused  int32
	caps    []capture
	holders map[int32]int32
	order   []int32
	loops   int
	defers  int
	held    map[int32]int32
	// received, single and beside are as in the lowerer.
	received []int32
	single   map[int32]int32
	beside   map[int32]int32
	// taking, mates and telling are as in the lowerer.
	taking  []int32
	mates   map[int32][]int32
	telling []telling
}

// thunk writes a function of the compiler's own: parameters, results, and a body that
// the caller builds. It returns the index of the function. captures says how many of
// the parameters are what a function value holds, and sig is the type of the function without
// them, whose `from` clause it has, or types.Invalid.
func (l *lowerer) thunk(name string, span source.Span, params []mir.Local, results []types.Type, captures int32, sig types.Type, body func(params []int32, results []int32)) int32 {
	return l.thunkOf(name, span, params, results, captures, captures, sig, body)
}

// thunkOf is thunk for a function that takes more ahead of the parameters of sig than what it
// captured: lead says how many they are. The last of them is what a clause of sig that names
// the receiver is about.
func (l *lowerer) thunkOf(name string, span source.Span, params []mir.Local, results []types.Type, captures int32, lead int32, sig types.Type, body func(params []int32, results []int32)) int32 {
	f := mir.Func{Made: true, Pkg: l.f.Pkg, File: l.f.File, Name: name, Span: span, Params: []int32{}, Results: []int32{}, Locals: []mir.Local{}, Blocks: []mir.Block{}, Captures: captures, UnsafeBlocks: l.f.UnsafeBlocks}
	f.From = []types.Source{}
	for _, s := range l.info.Types.Sources(sig) {
		if at := int(lead) + s.At; at >= int(captures) {
			f.From = append(f.From, types.Source{At: at, Self: s.Self, Path: s.Path, Only: s.Only})
		}
	}
	for _, p := range params {
		p.Kind, p.Span = mir.LocalParam, span
		f.Locals = append(f.Locals, p)
		f.Params = append(f.Params, int32(len(f.Locals)-1))
	}
	for _, t := range results {
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalResult, Type: t, Span: span})
		f.Results = append(f.Results, int32(len(f.Locals)-1))
	}
	if len(f.From) > 0 && len(results) == 1 && !l.info.Types.HoldsBorrow(results[0]) {
		// What the function returns is a function value that borrows.
		f.Locals[f.Results[0]].Carried = true
		for _, s := range f.From {
			if from := s.At - int(lead); from >= 0 && l.info.Types.ParamMode(sig, from) == types.ModeSink {
				f.Locals[f.Params[s.At]].Carried = true
			}
		}
	}
	f = l.composed(f, span, body)
	index := int32(len(l.prog.Funcs))
	l.prog.Funcs = append(l.prog.Funcs, f)
	return index
}

// composed returns a function of the compiler's own with its body, which the caller builds of the parameters
// and the results that f has.
func (l *lowerer) composed(f mir.Func, span source.Span, body func(params []int32, results []int32)) mir.Func {
	saved := frame{l.fn, l.f, l.cur, l.locals, l.jumps, l.through, l.scopes, l.falls, l.gone, l.loose, l.writes, l.unused, l.caps, l.holders, l.order, l.loops, l.defers, l.held, l.received, l.single, l.beside, l.taking, l.mates, l.telling}
	l.fn, l.f = -2, f
	l.locals, l.jumps, l.through = map[int32]int32{}, map[int32]jump{}, -1
	l.scopes, l.falls, l.gone = []scope{}, 0, map[int32]bool{}
	l.loose, l.writes, l.unused = false, false, 0
	l.caps, l.holders, l.order, l.loops, l.defers = []capture{}, map[int32]int32{}, []int32{}, 0, 0
	l.held = map[int32]int32{}
	l.received, l.single = []int32{}, map[int32]int32{}
	l.beside = map[int32]int32{}
	l.taking, l.mates, l.telling = []int32{}, map[int32][]int32{}, []telling{}
	carriers, literals, leads, parts := l.carriers, l.literals, l.leads, l.parts
	l.carriers, l.literals, l.leads = map[int32]carried{}, map[int32]int32{}, map[int32]bool{}
	l.parts = map[int32][]mir.Operand{}
	l.cur = l.block()
	l.open(true)
	body(l.f.Params, l.f.Results)
	l.close(span)
	l.finish(true, span)
	l.unwinds()
	made := l.f
	l.fn, l.f, l.cur, l.locals, l.jumps, l.through = saved.fn, saved.f, saved.cur, saved.locals, saved.jumps, saved.through
	l.scopes, l.falls, l.gone, l.loose, l.writes, l.unused = saved.scopes, saved.falls, saved.gone, saved.loose, saved.writes, saved.unused
	l.caps, l.holders, l.order, l.loops, l.defers = saved.caps, saved.holders, saved.order, saved.loops, saved.defers
	l.held = saved.held
	l.received, l.single = saved.received, saved.single
	l.beside = saved.beside
	l.taking, l.mates, l.telling = saved.taking, saved.mates, saved.telling
	l.carriers, l.literals, l.leads, l.parts = carriers, literals, leads, parts
	return made
}

// forwarder writes the body of a function that calls a method of an interface type on its receiver: through the method
// table of an interface value, and on the member that a union holds (see check.Func.Forwards).
func (l *lowerer) forwarder(fi int32) {
	l.enter(fi)
	T := &l.info.Types
	cf := l.info.Funcs[fi]
	asked := T.IMethod(cf.Forwards, int(cf.Slot))
	passes := []mir.PassKind{}
	for _, obj := range cf.Params {
		passes = append(passes, l.passTo(cf, obj))
	}
	f := l.prog.Funcs[l.funcAt[fi]]
	span := f.Span
	l.prog.Funcs[l.funcAt[fi]] = l.composed(f, span, func(ps []int32, rs []int32) {
		rest := func() []mir.Arg {
			out := []mir.Arg{}
			for i, pass := range passes {
				out = append(out, l.forwarded(ps, i+1, pass, span))
			}
			return out
		}
		dests := []mir.Place{}
		for _, r := range rs {
			dests = append(dests, mir.LocalPlace(r))
		}
		if T.IsUnion(cf.Forwards) {
			l.dispatch(ps[0], cf.Forwards, asked.Name, asked.Pkg, false, rest, dests, span)
			return
		}
		pass := mir.PassLend
		if asked.Mode == types.ModeInout {
			pass = mir.PassInout
		}
		args := []mir.Arg{l.forwarded(ps, 0, pass, span)}
		args = append(args, rest()...)
		l.handsOn(mir.Term{Kind: mir.TermCallMethod, Slot: cf.Slot, Args: args, Dests: dests, Span: span})
	})
}

// ---- Deferred calls

// heldCall is a call that a `defer` statement holds back: its function and its
// arguments are computed, and the call itself is made when the function returns.
type heldCall struct {
	term   mir.Term     // the call as it would have been made here
	yields []types.Type // the types of what it yields
	union  types.Type   // when valid: the method `name` is called on a value of this union, the first argument
	name   string
	pkg    int32 // the package whose name `name` is, when it is not exported
	closes bool  // a call of `close`: term.Args holds the channel
	print  bool  // a call of `print` or `println`: term.Args are what it prints, newline says which
	line   bool
	// quiet is set for a call that the template writes through a type parameter: the
	// method that the type argument has is never handed a panic, as one that is called
	// through an interface value is not.
	quiet bool
	// listed is set for a call that the template writes through a type parameter,
	// whatever the type argument is: for each parameter of the method, whether the
	// constraint lists it as the caller's variable. The call is held as the constraint
	// lists it, also where what the type argument has takes `inout` there.
	listed []bool
	// values says which of the arguments are the values of a `...` parameter: the last ones.
	values gathered
}

// gathered says of a call that is held back how many values it is given for a `...` parameter,
// the slice type of that, and whether they are lent. The deferred call puts them together when it
// runs, as it makes an interface value then, so that each turn of a loop has its own.
type gathered struct {
	count int
	typ   types.Type
	lent  bool
}

// made makes a call, or holds it back when it is the call of a `defer` statement.
func (l *lowerer) made(t mir.Term, node int32) {
	if l.deferring != node {
		l.invoke(t)
		return
	}
	held := heldCall{term: t, yields: []types.Type{}, quiet: l.throughParam(node), listed: []bool{}}
	// The value the method is called on comes first among the arguments of the call.
	for i := 0; i+1 < len(t.Args); i++ {
		held.listed = append(held.listed, l.listedWhole(node, i))
	}
	for _, d := range t.Dests {
		held.yields = append(held.yields, l.f.Locals[d.Root].Type)
	}
	held.values = l.together
	l.deferring, l.deferred, l.together = 0, held, gathered{}
}

// deferStmt lowers `defer f(...)`. The function and the arguments are computed here.
// What the call needs goes to a function the compiler writes, which makes the call
// and drops what it yields; that function and its arguments are kept until the
// function around the statement returns.
func (l *lowerer) deferStmt(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	call := l.strip(n.A)
	held := heldCall{yields: []types.Type{}}
	// The interface values that the arguments of the call were shown as.
	made := map[int32]shown{}
	funcs := map[int32]lentFunc{}
	around, wraps, asWritten := l.deferring, l.wraps, l.asWritten // this statement may stand among the arguments of another one
	l.deferring, l.wraps, l.asWritten = 0, []wrapsLater{}, []int32{}
	if target := l.callOf(call); target.Kind == check.CallBuiltin {
		c := l.tree.Node(call)
		switch target.Builtin {
		case check.BuiltinPrint, check.BuiltinPrintln:
			held.print, held.line = true, target.Builtin == check.BuiltinPrintln
			for i := 0; i < l.tree.ListLen(c.B); i++ {
				v := l.shown(c.B, i, types.Invalid)
				pass := mir.PassCopy
				if v.Reads() && !T.IsCopy(v.Type) {
					pass = mir.PassLend
				}
				held.term.Args = append(held.term.Args, mir.Arg{Value: v, Pass: pass})
			}
		case check.BuiltinClose:
			held.closes = true
			held.term.Args = []mir.Arg{{Value: l.looked(l.tree.ListAt(c.B, 0), types.Invalid), Pass: mir.PassCopy}}
		case check.BuiltinPanic:
			// The value is the deferred call's from here on.
			v, pass := l.thrown(l.tree.ListAt(c.B, 0)), mir.PassCopy
			if !T.IsCopy(v.Type) {
				pass = mir.PassMove
			}
			held.term = mir.Term{Kind: mir.TermPanic, Args: []mir.Arg{{Value: v, Pass: pass}}}
		default:
			broken("a deferred call of a builtin that the checker should have refused")
		}
	} else {
		outer, lends := l.shows, l.lends
		l.shows, l.lends = map[int32]shown{}, map[int32]lentFunc{}
		l.deferring = call
		l.call(call)
		if l.deferring != 0 {
			broken("a deferred call that could not be held back")
		}
		held = l.deferred
		made, l.shows = l.shows, outer
		funcs, l.lends = l.lends, lends
	}
	// The pieces of the call, as the function the compiler writes takes them. A
	// function value that is called comes first.
	pieces := []mir.Arg{}
	if held.term.Kind == mir.TermCallValue {
		// The messages about what the value captured name it by where it stands.
		value := held.term.A
		value.Span = l.span(l.strip(l.tree.Node(call).A))
		pieces = append(pieces, mir.Arg{Value: value, Pass: mir.PassLend})
	}
	pieces = append(pieces, held.term.Args...)
	args, passes := []mir.Operand{}, []mir.PassKind{}
	params := []mir.Local{}
	onward := []mir.PassKind{}
	// For a piece that the call sees as an interface value which is lent a value to
	// read: the conversions that show it, and the type the call takes. The deferred
	// call holds the value, as it holds any value that is lent, and makes the
	// interface value when it runs. An interface value made here would hold the
	// address of a temporary of this function, which a later turn of a loop fills
	// again before the deferred call runs.
	//
	// It is the same for a method value that borrows its receiver, and for a literal that
	// gives away what it captured: what they hold lies in this function, and a later turn
	// fills it again. The deferred call is given the receiver, or all that the literal
	// captured, and makes the function value.
	showAs, takes := []int32{}, []types.Type{}
	binds := []lentFunc{}
	starts := []int{} // where what stands for each piece begins among the arguments
	// A variable that the call takes over when it runs stays with the function until then: the call
	// is handed its holder, and takes what the fields in rests lead to (see handed.go).
	waits, rests, ways := []int{}, [][]mir.Proj{}, []wrapsLater{}
	hand := func(v mir.Operand, pass mir.PassKind, whole bool, reads bool) {
		switch {
		case pass == mir.PassCopy && v.Reads() && !T.IsCopy(v.Type):
			broken("a value of a move type that a deferred call would copy")
		case (looks(pass) || pass == mir.PassInout) && l.isTemp(v) && !l.bits(v.Place):
			// A value that was made for the call is owned by the deferred call, which
			// lends it on when it runs.
			v, pass = l.give(v), mir.PassMove
			if v.Kind != mir.OperandMove && T.IsCopy(v.Type) {
				pass = mir.PassCopy // give made no value of its own of it
			}
		case pass == mir.PassMove:
			v = l.give(v)
		}
		args = append(args, v)
		passes = append(passes, pass)
		param := paramFor("", v.Type, pass)
		param.Whole = param.Ref && whole
		param.ReadOnly = param.ReadOnly || pass == mir.PassLend && reads
		params = append(params, param)
	}
	for i, piece := range pieces {
		v, pass := piece.Value, piece.Pass
		onward = append(onward, pass)
		takes = append(takes, v.Type)
		starts = append(starts, len(args))
		late, rest, same, gives := -1, []mir.Proj{}, -1, mir.Given{}
		way := wrapsLater{from: v}
		for _, w := range l.wraps {
			if v.Reads() && !v.Place.Global && v.Place.Root == w.local {
				way = w
			}
		}
		if pass == mir.PassMove {
			at, skip := l.waitsFor(call, way.from)
			late = at
			for i, step := range way.from.Place.Proj {
				if late >= 0 && i >= skip {
					rest = append(rest, step)
				}
			}
			if h, _ := l.handingOf(call, way.from); late >= 0 {
				gives = mir.Given{Steps: rest, Argument: h.Argument}
				if way.from.Span.End == 0 {
					way.from.Span = l.span(h.Place) // `*q`
				}
			}
		}
		ways = append(ways, way)
		for k, other := range waits {
			if late >= 0 && other == late {
				same = k
			}
		}
		waits, rests = append(waits, late), append(rests, rest)
		if same >= 0 {
			// Two parts of a variable that goes to the call whole.
			starts[i] = starts[same]
			params[starts[i]].Gives = append(params[starts[i]].Gives, gives)
			showAs, binds = append(showAs, 0), append(binds, lentFunc{fn: -1})
			continue
		}
		if late >= 0 {
			held := l.handsHolder(late, way.from.Span)
			args, passes = append(args, held.Value), append(passes, held.Pass)
			param := paramFor("", held.Value.Type, held.Pass)
			param.Gives = []mir.Given{gives}
			params = append(params, param)
			showAs, binds = append(showAs, 0), append(binds, lentFunc{fn: -1})
			continue
		}
		first, bind := int32(0), lentFunc{fn: -1}
		if v.Kind == mir.OperandCopy && !v.Place.Global && len(v.Place.Proj) == 0 {
			if s, ok := made[v.Place.Root]; ok && !s.write && pass == mir.PassLend {
				first, v = s.first, s.from
			} else if f, ok := funcs[v.Place.Root]; ok {
				bind = f
			}
		}
		showAs, binds = append(showAs, first), append(binds, bind)
		if bind.fn < 0 && pass == mir.PassLend && first == 0 && l.staysFunc(v) && !l.onlyReads(held, i) {
			// The deferred call finds the function value in its variable when it runs, as a deferred
			// literal does that calls it, and what stands between the two may call it as well. One that
			// goes to a parameter which only reads it is called by nobody there.
			hand(v, mir.PassInout, false, false)
			continue
		}
		captured := held.term.Kind == mir.TermCall && i < int(l.prog.Funcs[held.term.Func].Captures)
		if bind.fn < 0 && pass == mir.PassInout && l.inBody() && !captured && (l.bits(v.Place) || l.outerWindow(v.Place)) && T.Under(v.Type) == types.KindSlice {
			// The call runs when the body of the loop has returned, and the variable of the window has ended with
			// it: the call holds the window itself, and not where it lies. What a literal names is the variable.
			hand(v, mir.PassLend, false, false)
			params[len(params)-1].Borrow = mir.BorrowWrite
			continue
		}
		if bind.fn < 0 {
			// What the call that is held back takes as the variable that owns a slice is that
			// variable here, and what it only reads, the function that holds it only reads: it
			// hands the value on and does nothing else with it.
			hand(v, pass, pass == mir.PassInout && l.takesWhole(held, i), l.onlyReads(held, i))
			continue
		}
		for _, c := range bind.held {
			as := c.Pass
			if as == mir.PassRef && l.isTemp(c.Value) && l.bits(c.Value.Place) {
				as = mir.PassLend // the bits of a window made for the call, and not where they lie
			}
			hand(c.Value, as, bind.whole, false)
		}
	}
	hands := held.term.Kind == mir.TermCall && l.prog.Funcs[held.term.Func].Recovers && held.union == types.Invalid && !held.print && !held.quiet
	if hands {
		// The function behind the statement hands the panic on to the one it calls.
		params = append(params, l.panicPassed(span))
	}
	l.defers++
	name := l.f.Name + ".defer" + strconv.Itoa(l.defers)
	fn := l.thunk(name, span, params, []types.Type{}, 0, types.Invalid, func(ps []int32, rs []int32) {
		l.f.Recovers = hands
		// The call has what it takes over before anything else happens.
		taken, owns := map[int]mir.Arg{}, map[int]int32{}
		for i, late := range waits {
			if late < 0 {
				continue
			}
			if _, is := owns[late]; !is {
				owns[late] = l.takenFirst(ps[starts[i]], span)
			}
			v := partOf(owns[late], rests[i], ways[i].from.Type)
			if ways[i].first != 0 {
				v = l.wrap(v, ways[i].first, span)
			} else if held.term.Kind == mir.TermCallMethod && i == 0 && len(rests[i]) > 0 {
				v = l.fix(v, span) // the call frees the box where it finds the value: in a local as a whole
			}
			taken[i] = mir.Arg{Value: l.give(v), Pass: mir.PassMove}
		}
		// piece returns what the call that was held back takes as piece i.
		piece := func(i int) mir.Arg {
			if arg, is := taken[i]; is {
				return arg
			}
			p, o := int32(0), mir.Operand{}
			if starts[i] < len(ps) { // a literal may hold nothing
				p = ps[starts[i]]
				o = mir.Copy(mir.LocalPlace(p), l.f.Locals[p].Type)
			}
			switch {
			case showAs[i] != 0:
				o = l.shownAs(o, showAs[i], false, span)
			case binds[i].fn >= 0:
				lent := []mir.Arg{}
				for k, c := range binds[i].held {
					p := ps[starts[i]+k]
					lent = append(lent, mir.Arg{Value: mir.Copy(mir.LocalPlace(p), l.f.Locals[p].Type), Pass: c.Pass})
				}
				o = l.closure(binds[i].typ, binds[i].fn, lent, false, binds[i].span)
			case i == 0 && held.term.Kind == mir.TermCall && l.prog.Funcs[held.term.Func].Extern == mir.ThroughPointer:
				// A pointer to a function of C, also under a type with a cleanup method.
				o.Type = T.Underlying(o.Type)
				return mir.Arg{Value: o, Pass: mir.PassCopy}
			default:
				return forward(p, o.Type, onward[i])
			}
			o.Type = takes[i]
			return mir.Arg{Value: o, Pass: onward[i]}
		}
		rest := func(from int) []mir.Arg {
			out := []mir.Arg{}
			first := len(pieces) - held.values.count
			for i := from; i < first; i++ {
				out = append(out, piece(i))
			}
			if held.values.count > 0 {
				values := []mir.Operand{}
				for i := first; i < len(pieces); i++ {
					values = append(values, piece(i).Value)
				}
				out = append(out, mir.Arg{Value: l.inFrame(values, held.values.typ, held.values.lent, span), Pass: mir.PassLend})
			}
			if hands {
				passed := ps[len(ps)-1]
				out = append(out, mir.Arg{Value: mir.Copy(mir.LocalPlace(passed), l.f.Locals[passed].Type), Pass: mir.PassCopy})
			}
			return out
		}
		dests := []mir.Place{}
		for _, t := range held.yields {
			dests = append(dests, mir.LocalPlace(l.temp(t, span)))
		}
		switch {
		case held.print:
			shown := []mir.Operand{}
			for _, p := range ps {
				shown = append(shown, mir.Copy(mir.LocalPlace(p), l.f.Locals[p].Type))
			}
			l.emit(mir.Stmt{Kind: mir.StmtPrint, Args: shown, Flag: held.line, Span: span})
		case held.closes:
			was := l.compute(types.Bool, mir.Stmt{Rv: mir.RvClose, A: mir.Copy(mir.LocalPlace(ps[0]), l.f.Locals[ps[0]].Type)}, span)
			l.check(mir.PanicClose, was, mir.Operand{}, span)
		case held.term.Kind == mir.TermPanic:
			v := mir.Copy(mir.LocalPlace(ps[0]), l.f.Locals[ps[0]].Type)
			if arg, is := taken[0]; is {
				v = arg.Value
			}
			l.end(mir.Term{Kind: mir.TermPanic, A: l.give(v), Span: span})
			l.dead()
		case held.union != types.Invalid:
			// A method that the union lists as `sink` was given the value to keep.
			on := ps[0]
			if arg, is := taken[0]; is {
				on = l.temp(arg.Value.Type, span)
				l.use(mir.LocalPlace(on), arg.Value, span)
			}
			l.dispatch(on, held.union, held.name, held.pkg, onward[0] == mir.PassMove, func() []mir.Arg { return rest(1) }, dests, span)
		case held.term.Kind == mir.TermCallValue:
			l.invoke(mir.Term{Kind: mir.TermCallValue, A: piece(0).Value, Args: rest(1), Dests: dests, Span: span})
		default:
			l.invoke(mir.Term{Kind: held.term.Kind, Func: held.term.Func, Slot: held.term.Slot, Args: rest(0), Dests: dests, Span: span})
		}
	})
	holder, ok := l.holders[node]
	if !ok {
		broken("a `defer` statement the checker did not record")
	}
	for _, local := range l.asWritten {
		l.stand(mir.LocalPlace(local), l.f.Locals[local].Type, false, span)
	}
	for i, arg := range args {
		if passes[i] == mir.PassMove {
			l.goes(call, arg, false)
		}
	}
	for i, late := range waits {
		if late >= 0 {
			l.goes(call, ways[i].from, true)
		}
	}
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvDefer, Dest: mir.LocalPlace(holder), Func: fn, Args: args, Passes: passes, Flag: l.loops > 0 || l.inBody(), Span: span})
	l.deferring, l.wraps, l.asWritten = around, wraps, asWritten
}

// staysFunc reports whether an operand is a variable that holds a function value which was only lent to
// it, and that has the same one for as long as it lives: a parameter in the default mode or one that is
// declared `inout` without `var`, and a variable whose function value borrows. The rules on assignment
// see to that. A variable that owns its function value may be given another one, and a `once func` is
// called by whoever has its one call. A variable of an inner block ends before the deferred call runs:
// what is lent there is the function value, and the messages on turns of a loop speak of that.
//
// It is asked for a `mutating func` alone. Any number of holders may call a function value that changes
// nothing it captured, so that one is lent itself, and the ownership checker then sees what it uses as
// it is when the call runs, and not as it was when the function value was made.
func (l *lowerer) staysFunc(v mir.Operand) bool {
	T := &l.info.Types
	if !v.Reads() || v.Place.Global || len(v.Place.Proj) > 0 || !T.IsMutating(v.Type) || T.IsOnce(v.Type) {
		return false
	}
	for i, c := range l.caps {
		if l.f.Params[i] == v.Place.Root {
			o := l.obj(c.obj)
			return o.Param && (o.Mode == types.ModeDefault || o.Mode == types.ModeInout && !o.Whole) || o.Lit != 0 && !l.info.Funcs[o.Lit-1].Escapes || l.lendsReceiver(o) || l.carries(o)
		}
	}
	at := l.f.Locals[v.Place.Root]
	if at.Kind == mir.LocalParam {
		return at.Dependent || at.Ref && !at.Whole
	}
	return at.Kind == mir.LocalVar && at.Dependent && !at.Ref && l.outermost(v.Place.Root)
}

// outermost reports whether a variable was declared in the outermost block of the function, and so
// lives until it returns.
func (l *lowerer) outermost(local int32) bool {
	for _, s := range l.scopes {
		if !s.block {
			continue
		}
		for _, at := range s.locals {
			if at == local {
				return true
			}
		}
		return false
	}
	return false
}

// onlyReads reports whether piece i of a call that is held back goes to a parameter
// that only reads what it is lent (see mir.OnlyRead): a function that is lent there
// is not called. A function value that is called comes first among the pieces.
func (l *lowerer) onlyReads(held heldCall, i int) bool {
	t := held.term
	if held.print || held.closes || held.union != types.Invalid {
		return false
	}
	// The program gets its types when lowering ends; the question needs them now.
	now := l.prog
	now.Types = l.info.Types
	if t.Kind == mir.TermCallValue {
		return i >= 1 && mir.OnlyRead(now, t, i-1)
	}
	return mir.OnlyRead(now, t, i)
}

// takesWhole reports whether piece i of a call that is held back goes to a parameter
// that is declared `inout var`. The pieces are the function value that is called, if
// the call goes through one, and then the arguments.
func (l *lowerer) takesWhole(held heldCall, i int) bool {
	T := &l.info.Types
	t := held.term
	switch {
	case held.print || held.closes || t.Kind == mir.TermPanic:
		return false
	case i >= 1 && i-1 < len(held.listed) && held.listed[i-1]:
		// As the constraint of a type parameter lists it.
		return true
	case held.union != types.Invalid:
		// The union value comes first, then what each member's method takes.
		if i == 0 || T.NumMembers(held.union) == 0 {
			return false
		}
		// The union lists the method, and its members have it as listed or with
		// `inout` where the union lists `inout var`: what is listed is what the call
		// may be given, and no one member speaks for the others.
		if at := T.IMethodIndex(held.union, held.name, held.pkg); at >= 0 {
			sig := T.IMethod(held.union, at).Sig
			return sig != types.Invalid && i-1 < T.Count(sig) && T.ParamWhole(sig, i-1)
		}
		for m := 0; m < T.NumMembers(held.union); m++ {
			own := T.LookupFrom(T.Member(held.union, m), held.name, held.pkg)
			if own.Kind == types.MethodSel && own.Method.Sig != types.Invalid && i-1 < T.Count(own.Method.Sig) && T.ParamWhole(own.Method.Sig, i-1) {
				return true
			}
		}
		return false
	case t.Kind == mir.TermCallValue:
		// The function value comes first.
		sig := t.A.Type
		return i >= 1 && T.Under(sig) == types.KindFunc && i-1 < T.Count(sig) && T.ParamWhole(T.Underlying(sig), i-1)
	case t.Kind == mir.TermCallMethod:
		if i == 0 || len(t.Args) == 0 {
			return false
		}
		iface := T.Underlying(t.Args[0].Value.Type)
		if T.Kind(iface) != types.KindInterface || int(t.Slot) >= T.NumIMethods(iface) {
			return false
		}
		sig := T.IMethod(iface, int(t.Slot)).Sig
		return i-1 < T.Count(sig) && T.ParamWhole(sig, i-1)
	case t.Kind == mir.TermCall:
		if int(t.Func) < 0 || int(t.Func) >= len(l.prog.Funcs) {
			return false
		}
		callee := l.prog.Funcs[t.Func]
		return i < len(callee.Params) && callee.Locals[callee.Params[i]].Whole
	}
	return false
}

// runDefers runs the deferred calls of the function, the last one first, where
// control is about to leave it. results is set where the function returns its results,
// and not where it leaves them behind for an error.
func (l *lowerer) runDefers(span source.Span, results bool) {
	if len(l.order) == 0 || l.f.Blocks[l.cur].Term.Kind != mir.TermNone || l.gone[l.cur] || l.inBody() {
		return
	}
	for _, s := range l.filled(!results, span) {
		l.emit(s)
	}
	for i, holder := range l.taking {
		// Which of these are needed is known when the function is whole (see unwinds).
		if holder >= 0 && (l.inScope(holder) || l.alone(holder)) {
			l.emit(l.takes(i, span))
		}
	}
	l.emit(l.running(span))
	// A deferred call that panicked is found here, once all of them have run: the
	// function unwinds with that panic.
	l.check(mir.PanicDeferred, mir.Operand{}, mir.Operand{}, span)
	if results {
		l.back(span)
	}
}

// running returns the statement that runs the deferred calls of the function.
func (l *lowerer) running(span source.Span) mir.Stmt {
	args := []mir.Operand{}
	if l.inBody() {
		// The calls run where the function around the loop returns.
		span = l.tree.Node(l.info.Funcs[l.returner()].Decl).Span
		span.Start = span.End - 1
	}
	for _, holder := range l.order {
		args = append(args, mir.Copy(mir.LocalPlace(holder), types.Int))
	}
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: types.Int, Span: span})
	return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvRunDefers, Dest: mir.LocalPlace(int32(len(l.f.Locals) - 1)), Args: args, Span: span}
}

// written reports whether a function the compiler wrote already has a name.
func (l *lowerer) written(name string) bool {
	_, ok := l.thunks[name]
	return ok
}
