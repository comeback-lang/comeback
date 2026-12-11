// Package lower turns a checked syntax tree into MIR.
//
// It expects a tree the checker accepted without a diagnostic, and so reports nothing
// itself: whatever it cannot lower is a defect of the compiler, and it panics with a
// message that says so.
package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// jump holds the blocks `break` and `continue` go to for one statement.
type jump struct {
	exit int32
	next int32 // -1 for a switch, which `continue` does not refer to
}

type lowerer struct {
	tree    syntax.Tree
	info    check.Info
	pkg     string
	prog    mir.Program
	globals map[int32]int32 // the object of a package variable to its index in prog.Globals

	// The function being lowered. fn is its index among the functions of the checker,
	// or -1 for the function that gives the package variables their values.
	fn      int32
	f       mir.Func
	cur     int32           // the block statements are added to
	locals  map[int32]int32 // the object of a variable to its local
	jumps   map[int32]jump  // a loop or switch statement to its blocks
	through int32           // the block `fallthrough` goes to, or -1
	// unused is a call that stands as a statement: whatever it yields is dropped.
	unused int32
}

// Lower returns the MIR of a program.
func Lower(tree syntax.Tree, info check.Info) mir.Program {
	l := lowerer{tree: tree, info: info, pkg: tree.Name(tree.Package), globals: map[int32]int32{}}
	l.prog = mir.Program{File: tree.File, Funcs: []mir.Func{}, Globals: []mir.Global{}, Start: []int32{}, Main: info.Main}

	// Package variables, in the order they are declared.
	root := tree.Node(tree.Root)
	for i := 0; i < tree.ListLen(root.A); i++ {
		decl := tree.Node(tree.ListAt(root.A, i))
		if decl.Kind != syntax.NodeVarDecl {
			continue
		}
		for j := 0; j < tree.ListLen(decl.A); j++ {
			names := tree.Node(tree.ListAt(decl.A, j)).A
			for k := 0; k < tree.ListLen(names); k++ {
				ident := tree.ListAt(names, k)
				obj := info.Ref[ident]
				if obj == 0 || tree.Name(ident) == "_" {
					continue
				}
				o := info.Objects[obj]
				l.globals[obj] = int32(len(l.prog.Globals))
				l.prog.Globals = append(l.prog.Globals, mir.Global{Name: l.pkg + "." + o.Name, Type: o.Type, Span: tree.Node(ident).Span})
			}
		}
	}

	// The functions keep the indices the checker gave them. The names are fixed first,
	// because a call may come before the function it calls.
	isInit := map[int32]int{}
	for i, fi := range info.Inits {
		isInit[fi] = i
	}
	for fi, cf := range info.Funcs {
		if cf.Abstract {
			// A method that an interface asks for has no body. The checker puts all
			// of them after the functions of the file, so the indices stay the same.
			continue
		}
		name := l.pkg + "." + cf.Name
		if cf.Method {
			name = l.pkg + "." + info.Types.Name(cf.RecvType) + "." + cf.Name
		}
		if n, ok := isInit[int32(fi)]; ok {
			// The init functions share one name in the source, so each gets a number,
			// in the order they run. No other function can have such a name.
			name = l.pkg + ".init." + strconv.Itoa(n)
		}
		l.prog.Funcs = append(l.prog.Funcs, l.signature(name, cf))
	}
	for fi, cf := range info.Funcs {
		if !cf.Abstract {
			l.function(int32(fi))
		}
	}
	if len(info.Globals) > 0 {
		l.prog.Start = append(l.prog.Start, int32(len(l.prog.Funcs)))
		l.initializer()
	}
	l.prog.Start = append(l.prog.Start, info.Inits...)
	l.prog.Types = l.info.Types
	return l.prog
}

// signature returns a function with its parameters and results, and no body yet.
func (l *lowerer) signature(name string, cf check.Func) mir.Func {
	f := mir.Func{Name: name, Span: l.tree.Node(cf.Decl).Span, Params: []int32{}, Results: []int32{}, Locals: []mir.Local{}, Blocks: []mir.Block{}}
	add := func(obj int32, kind mir.LocalKind) int32 {
		o := l.info.Objects[obj]
		local := mir.Local{Kind: kind, Name: o.Name, Type: o.Type, Span: f.Span}
		if o.Ident != 0 {
			local.Span = l.tree.Node(o.Ident).Span
		}
		if local.Name == "_" {
			local.Name = ""
		}
		f.Locals = append(f.Locals, local)
		return int32(len(f.Locals) - 1)
	}
	if cf.Method {
		recv := add(cf.Recv, mir.LocalParam)
		f.Locals[recv].Ref = l.info.Objects[cf.Recv].Mode == types.ModeInout
		f.Params = append(f.Params, recv)
	}
	for _, obj := range cf.Params {
		f.Params = append(f.Params, add(obj, mir.LocalParam))
	}
	if cf.Fails {
		// A function that can fail has one result: what it declares, or its error.
		// Results it gives names to are variables of its body, which a `return` gathers.
		if l.namesResults(cf) {
			for _, obj := range cf.Results {
				add(obj, mir.LocalVar)
			}
		}
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalResult, Type: l.resultType(cf), Span: f.Span})
		f.Results = append(f.Results, int32(len(f.Locals)-1))
		return f
	}
	for _, obj := range cf.Results {
		f.Results = append(f.Results, add(obj, mir.LocalResult))
	}
	return f
}

// function lowers the body of one function of the program.
func (l *lowerer) function(fi int32) {
	cf := l.info.Funcs[fi]
	l.fn = fi
	l.f = l.prog.Funcs[fi]
	l.locals = map[int32]int32{}
	l.jumps = map[int32]jump{}
	l.through = -1
	at := 0
	if cf.Method {
		l.locals[cf.Recv] = l.f.Params[0]
		at = 1
	}
	for i, obj := range cf.Params {
		l.locals[obj] = l.f.Params[at+i]
	}
	// The results the function declares, which start at their zero values, named or
	// not. In a function that can fail only named results are variables: they are
	// the locals after the parameters.
	declared := l.f.Results
	if cf.Fails {
		declared = []int32{}
		if l.namesResults(cf) {
			for i := range cf.Results {
				declared = append(declared, int32(len(l.f.Params)+i))
			}
		}
	}
	for i := range declared {
		l.locals[cf.Results[i]] = declared[i]
	}
	l.cur = l.block()
	span := l.f.Span
	for _, r := range declared {
		l.use(mir.LocalPlace(r), mir.Zero(l.f.Locals[r].Type), span)
	}
	body := l.tree.Node(cf.Decl).C
	l.stmts(l.tree.Node(body).A)
	end := source.Span{Start: l.tree.Node(body).Span.End - 1, End: l.tree.Node(body).Span.End}
	if cf.Fails && len(cf.Results) == 0 {
		// Reaching the end of a function that returns nothing but an error is success.
		l.succeed([]mir.Operand{}, end)
		l.leave(end)
	}
	l.finish(len(l.f.Results) == 0, end)
	l.prog.Funcs[fi] = l.f
}

// initializer builds the function that gives the package variables their values, in
// the order the checker found.
func (l *lowerer) initializer() {
	span := l.tree.Node(l.tree.Root).Span
	l.fn = -1
	l.f = mir.Func{Name: l.pkg + ".$init", Span: span, Params: []int32{}, Results: []int32{}, Locals: []mir.Local{}, Blocks: []mir.Block{}}
	l.locals = map[int32]int32{}
	l.jumps = map[int32]jump{}
	l.through = -1
	l.cur = l.block()
	placed := false
	for _, g := range l.info.Globals {
		spec := l.tree.Node(g.Spec)
		if l.tree.ListLen(spec.C) == 0 {
			continue // the variable keeps its zero value
		}
		if !placed {
			// A message about the function as a whole, as one about the room it needs
			// is, points at the first variable that is given a value.
			l.f.Span = spec.Span
			placed = true
		}
		if g.Index >= 0 {
			l.declare(l.tree.ListAt(spec.A, int(g.Index)), l.tree.ListAt(spec.C, int(g.Index)))
			continue
		}
		value := l.tree.ListAt(spec.C, 0)
		results := l.call(value)
		for k := 0; k < l.tree.ListLen(spec.A); k++ {
			l.store(l.tree.ListAt(spec.A, k), l.part(value, k, results[k]))
		}
	}
	l.finish(true, span)
	l.prog.Funcs = append(l.prog.Funcs, l.f)
}

// namesResults reports whether a function gives its results names. Either all of them
// have one or none has.
func (l *lowerer) namesResults(cf check.Func) bool {
	return len(cf.Results) > 0 && l.info.Objects[cf.Results[0]].Name != ""
}

// finish ends the function: a block that control can still leave returns, or is
// marked as never reached when the function must return a value.
func (l *lowerer) finish(returns bool, span source.Span) {
	for i := range l.f.Blocks {
		if l.f.Blocks[i].Term.Kind != mir.TermNone {
			continue
		}
		if returns {
			l.f.Blocks[i].Term = mir.Term{Kind: mir.TermReturn, Span: span}
		} else {
			l.f.Blocks[i].Term = mir.Term{Kind: mir.TermUnreachable, Span: span}
		}
	}
}

// ---- Blocks, locals and statements

func broken(what string) {
	panic("internal compiler error: lowering met " + what + ", which the checker should have rejected")
}

// block adds an empty block and returns its index.
func (l *lowerer) block() int32 {
	l.f.Blocks = append(l.f.Blocks, mir.Block{Stmts: []mir.Stmt{}})
	return int32(len(l.f.Blocks) - 1)
}

// end gives the current block its terminator. A block that already has one keeps it:
// what follows a `return` in the source is never reached.
func (l *lowerer) end(t mir.Term) {
	if l.f.Blocks[l.cur].Term.Kind == mir.TermNone {
		l.f.Blocks[l.cur].Term = t
	}
}

// jump ends the current block with a jump.
func (l *lowerer) jump(to int32, span source.Span) {
	l.end(mir.Term{Kind: mir.TermGoto, Then: to, Span: span})
}

// branch ends the current block with a conditional jump.
func (l *lowerer) branch(cond mir.Operand, then int32, els int32, span source.Span) {
	l.end(mir.Term{Kind: mir.TermBranch, A: cond, Then: then, Else: els, Span: span})
}

// dead starts a block nothing jumps to, for the statements after one that leaves.
func (l *lowerer) dead() {
	l.cur = l.block()
}

// emit adds a statement to the current block.
func (l *lowerer) emit(s mir.Stmt) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	stmts := l.f.Blocks[l.cur].Stmts
	stmts = append(stmts, s)
	l.f.Blocks[l.cur].Stmts = stmts
}

// temp adds a temporary and returns its local.
func (l *lowerer) temp(t types.Type, span source.Span) int32 {
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Span: span})
	return int32(len(l.f.Locals) - 1)
}

// use adds `dest = value`.
func (l *lowerer) use(dest mir.Place, value mir.Operand, span source.Span) {
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: dest, A: value, Span: span})
}

// compute adds an assignment of an rvalue to a new temporary and returns the
// temporary as an operand.
func (l *lowerer) compute(t types.Type, s mir.Stmt, span source.Span) mir.Operand {
	local := l.temp(t, span)
	s.Kind, s.Dest, s.Span = mir.StmtAssign, mir.LocalPlace(local), span
	l.emit(s)
	return mir.Copy(mir.LocalPlace(local), t)
}

// hold returns a place that holds the value of an operand and nothing else does: the
// temporary itself when the operand is one, a new temporary otherwise. A variable of
// the program is never handed out: what is done to the value of an expression must
// not be done to the variable it was read from, and what is done to the variable
// later must not change the value.
func (l *lowerer) hold(o mir.Operand, span source.Span) mir.Place {
	if o.Kind == mir.OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 && l.f.Locals[o.Place.Root].Kind == mir.LocalTemp && !l.f.Locals[o.Place.Root].Ref {
		return o.Place
	}
	local := l.temp(o.Type, span)
	l.use(mir.LocalPlace(local), o, span)
	return mir.LocalPlace(local)
}

// fix returns an operand whose value no later statement can change: a constant as it
// is, anything else copied to a temporary.
func (l *lowerer) fix(o mir.Operand, span source.Span) mir.Operand {
	if o.Kind != mir.OperandCopy {
		return o
	}
	if !o.Place.Global && len(o.Place.Proj) == 0 && l.f.Locals[o.Place.Root].Kind == mir.LocalTemp && !l.f.Locals[o.Place.Root].Ref {
		return o
	}
	local := l.temp(o.Type, span)
	l.use(mir.LocalPlace(local), o, span)
	return mir.Copy(mir.LocalPlace(local), o.Type)
}

// check adds a check that panics when it fails, and continues in a new block.
func (l *lowerer) check(kind mir.PanicKind, x mir.Operand, y mir.Operand, span source.Span) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	next := l.block()
	l.end(mir.Term{Kind: mir.TermAssert, Panic: kind, X: x, Y: y, Then: next, Span: span})
	l.cur = next
}

// ---- Facts about nodes

func (l *lowerer) span(node int32) source.Span {
	return l.tree.Node(node).Span
}

// typeOf returns the type of an expression. A constant nothing gave a type has the
// default type of its kind.
func (l *lowerer) typeOf(node int32) types.Type {
	return l.info.Types.Default(l.info.TypeOf[node])
}

func (l *lowerer) under(t types.Type) types.Kind {
	return l.info.Types.Under(t)
}

// strip returns an expression without the parentheses around it.
func (l *lowerer) strip(node int32) int32 {
	for l.tree.Node(node).Kind == syntax.NodeParen {
		node = l.tree.Node(node).A
	}
	return node
}

// blank reports whether a node is the blank name `_`.
func (l *lowerer) blank(node int32) bool {
	return l.tree.Node(node).Kind == syntax.NodeIdent && l.tree.Name(node) == "_"
}

// variable returns the place of the variable an object is.
func (l *lowerer) variable(obj int32) mir.Place {
	if g, ok := l.globals[obj]; ok {
		return mir.GlobalPlace(g)
	}
	if local, ok := l.locals[obj]; ok {
		return mir.LocalPlace(local)
	}
	// A variable declared in the body: it gets its local when it is first met.
	o := l.info.Objects[obj]
	local := mir.Local{Kind: mir.LocalVar, Name: o.Name, Type: o.Type, Span: l.f.Span}
	if o.Ident != 0 {
		local.Span = l.span(o.Ident)
	}
	l.f.Locals = append(l.f.Locals, local)
	l.locals[obj] = int32(len(l.f.Locals) - 1)
	return mir.LocalPlace(l.locals[obj])
}

// one returns the constant 1 of a numeric type.
func one(t types.Type) mir.Operand {
	return mir.Const(constant.MakeInt(constant.FromInt64(1)), t)
}
