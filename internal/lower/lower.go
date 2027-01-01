// Package lower turns a checked syntax tree into MIR.
//
// It expects a tree the checker accepted without a diagnostic, and so reports nothing
// itself: whatever it cannot lower is a defect of the compiler, and it panics with a
// message that says so.
package lower

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// jump holds the blocks `break` and `continue` go to for one statement, and the scopes
// they leave on the way: every scope from depth on.
type jump struct {
	exit  int32
	next  int32 // -1 for a switch, which `continue` does not refer to
	depth int
}

// A scope is a stretch of a function that locals live in. A block has the variables
// that are declared in it. A statement has the temporaries it makes, which live until
// it ends. Where control leaves a scope, on whatever way, a StmtEnd says so for its
// locals, the last made first: that is where what they still own is freed, and from
// where nothing may refer to them.
type scope struct {
	block  bool    // variables that are declared inside belong to it
	locals []int32 // in the order they were made
}

type lowerer struct {
	tree    syntax.Tree
	info    check.Info
	pkg     string
	prog    mir.Program
	globals map[int32]int32 // the object of a package variable to its index in prog.Globals

	// The function being lowered. fn is its index among the functions of the checker,
	// or -1 for the function that gives the package variables their values.
	fn int32
	f  mir.Func
	// never has the names of functions that are given for a pointer of C behind which nothing returns: see never.go.
	never map[int32]bool
	// nothing has the pointers of C behind which nothing returns, and alike the struct types of C with the same fields, by what
	// they are declared over: see endless.
	nothing map[string]bool
	alike   map[types.Type][]types.Type
	// from and to are the type parameters and the type arguments that the tables of
	// the checker are read under, for an instance (see enter); root is that instance,
	// or -1. instAt finds an instance by its template and its type arguments, and
	// litCopy the entry that an instance has for a literal of its template.
	from    []types.Type
	to      []types.Type
	root    int32
	instAt  map[string]int32
	litCopy map[int64]int32
	// pointed has, for each type `c.Func[F]`, the function that calls through one: for each list of types
	// that a call passes behind the `...` of such a function, where it has one.
	pointed map[string]int32
	// pointedAs has the names of those functions.
	pointedAs map[string]bool
	cur       int32           // the block statements are added to
	locals    map[int32]int32 // the object of a variable to its local
	jumps     map[int32]jump  // a loop or switch statement to its blocks
	through   int32           // the block `fallthrough` goes to, or -1
	// The scopes that are open, the innermost last. falls is how many are open around
	// the case a `fallthrough` leaves; gone has the blocks that nothing jumps to; and
	// loose is set while a variable is made that a scope takes in later.
	scopes []scope
	falls  int
	gone   map[int32]bool
	loose  bool
	// writes is set while a place is lowered that is borrowed to be written.
	writes bool
	// unsafe has the span of every `unsafe` block of the program.
	unsafe []source.Span
	// unused is a call that stands as a statement: whatever it yields is dropped.
	unused int32

	// funcAt has, for each function of the checker, its place in prog.Funcs, or -1 for
	// one without a body. lits has what each function literal captures, litAt the
	// literal a NodeFuncLit is, and thunks the functions the compiler wrote, by name.
	funcAt []int32
	lits   map[int32][]capture
	litAt  map[int32]int32
	thunks map[string]int32
	// valueName is the name of the function written for a method value of an
	// interface or a union, by the type and the method.
	valueName map[string]string
	// pins has the variables that some function literal captures, and copied those
	// that a literal which owns what it captured holds.
	pins   map[int32]bool
	copied map[int32]bool
	// caps is what the literal being lowered captures. holders has, for each `defer`
	// statement of the function, the local that stands for its deferred calls, and
	// order the same locals as the statements are written. loops counts the loops
	// around the statement being lowered, and defers the thunks made for the function.
	caps    []capture
	holders map[int32]int32
	order   []int32
	loops   int
	defers  int
	// outs has, in the body of a loop over a function that a `return` leaves, the
	// locals that the values of the `return` are given in (see rets).
	outs []int32
	// sites has the blocks of the function being lowered that a panic leaves while
	// a `return` in the body of a loop over a function may be on its way: the call
	// that the loop is, and the check after it (see takeOver).
	sites []int32
	// telling has the calls of the function being lowered that are loops whose bodies put calls off which wait for no
	// other turn, and what is said of these on the way of a panic (see putOffOnPanic).
	telling []telling
	// given has the results of each function, by its index, that its deferred literals are
	// handed through holders, and held the holder of each in the function being lowered.
	given map[int32][]int32
	held  map[int32]int32
	// late has the places of each function, by its index, that a deferred literal takes over
	// when it runs. In the function being lowered taking has the holder of each, -1 until the
	// variable is there, and mates has the holders that go with a variable, by the local of
	// the variable.
	late   map[int32][]takenLate
	taking []int32
	mates  map[int32][]int32
	// atOnce has the variables that a deferred call takes over where the statement stands, by
	// the function and the variable (see litKey), since their block may end before the function
	// does. ending has those that were found to be so in this run, and untouched the table of
	// types as the next run is given it.
	atOnce    map[int64]bool
	ending    []int64
	untouched types.Table
	// waits has the places that a deferred call which is given them takes over when it runs, since
	// something needs them after the statement: by the function and the place. leaves has those that go
	// to the call at the statement, though the text of the program says otherwise. needed and unneeded
	// have those that were found to be so in this run, and leavings what the deferred calls of the function
	// being lowered are given. named and last have, for each variable of a function, where the program
	// names it, and the last place where it is given another value (see handed.go).
	waits    map[int64]bool
	leaves   map[int64]bool
	needed   []int64
	unneeded []int64
	leavings []leaving
	// wraps has the values that the deferred call being lowered takes over as values of another type:
	// they are converted when the call runs (see handed.go).
	wraps []wrapsLater
	// asWritten has a borrow of each variable that it takes over as an argument, where a later argument may change that.
	asWritten []int32
	named     map[int32][]int
	last      map[int32]int
	// received has, for each place that the literal being lowered captured, the variable
	// that the place is in where the literal took it over, and -1 for every other. single has,
	// for each variable with a `once func` that it does not own, the temporary that stands for
	// its one call, and beside has the same by the local of the variable, where the call comes
	// back with another value (see once.go).
	received []int32
	single   map[int32]int32
	beside   map[int32]int32
	// came has, for the receive of a case of a `select`, what it received, once the case that
	// it is in was taken.
	came map[int32]mir.Operand
	// lentOut has what the body of each loop over a function is handed in slots, by the function that
	// the body is, for the loops of the function being lowered. lefts has where the body being lowered
	// puts such a place back as it leaves the loop, and rests what the bodies that were lowered leave
	// there (see turn.go).
	lentOut map[int32][]handedOut
	// ledOut has the borrows that the body of each loop over a function is handed in slots (see turn.go).
	ledOut map[int32][]ledOut
	// ahead has the locals that stand for the calls which the body of each loop over a function puts off
	// (see later.go).
	ahead map[int32][]int32
	lefts []leftAt
	rests map[int32][]remains
	// carriers has, for each local of the function being lowered that is a carrier,
	// the owner that it borrows and what that owner borrows from (see carry).
	carriers map[int32]carried
	// literals has, for each local that holds a literal whose type has no zero value, the
	// local that the literal is in when a part of it is taken out (see takenFrom): the first
	// one until then.
	literals map[int32]int32
	// leads has the temporaries that stand for a place which a call lends, or that hold the
	// window it lends.
	leads map[int32]bool
	// parts has the values of the calls that return several of which some borrow, by the call.
	parts map[int32][]mir.Operand
	// started counts the functions that are written for the `go` statements of each function,
	// by its name.
	started map[string]int
	// yielded has, while the function that a goroutine runs is written, what the calls that
	// yield several values for its call yielded where the `go` statement stands.
	yielded map[int32][]mir.Operand
	// kept has what the value that a return statement gave a result borrows from: the
	// result is lent with it up to the return itself (see leave).
	kept []carried
	// unsure has the results that the function being lowered returns by name beside a value
	// that may change them, and answers what became of those of the functions so far.
	unsure  []ask
	answers []ask
	// deferring is the call a `defer` statement holds back, and deferred what that
	// call would have been.
	deferring int32
	deferred  heldCall
	// together says which of the arguments of that call are the values of a `...` parameter.
	together gathered
	// turns is set for a program whose functions each start with a check for tests.
	turns bool
	// shows says, for a temporary that holds an interface value which is lent a value,
	// what it was made of: a deferred call is given the value, and makes the interface
	// value when it runs.
	shows map[int32]shown
	// lends says the same of a temporary that holds a method value which borrows its
	// receiver, and of one that stands for a function literal which gives away what it
	// captured. It is only kept while the call of a `defer` statement is lowered.
	lends map[int32]lentFunc
}

// A lentFunc is what a function value that a deferred call is lent is made of, when the call
// runs: the function, and what it holds. For a method value that is the receiver, for which a
// temporary stands, and whole is set where that is the variable that owns a slice. A literal
// holds what it captured, with a slot for each place that it took over.
type lentFunc struct {
	fn    int32
	held  []mir.Arg
	typ   types.Type
	span  source.Span // where the program writes the value
	whole bool
}

// A shown is what a lent interface value was made of: the value, the first of the
// conversions that show it, and whether it is lent to be written.
type shown struct {
	from  mir.Operand
	first int32
	write bool
}

// Lower returns the MIR of a program. With turns set it is a program for tests: each of
// its functions starts with a check that fails when its turn has come (PanicInjected).
//
// For tables with Probe set it returns the program that is followed for the functions
// with type parameters and never built: the instances for stand in types with their
// bodies, and every other function as a signature (see stub). The package variables
// are given no values in it.
//
// Where a deferred literal takes over a variable whose block ends before the function
// does, the program is lowered again, with what the first time has shown (see late.go). It is the
// same where the function needs a variable that a deferred call was given (see handed.go).
func Lower(tree syntax.Tree, info check.Info, turns bool) mir.Program {
	atOnce, waits, leaves := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for {
		l := lowerer{tree: tree, info: info, turns: turns, pkg: info.Packages[info.Target].Name, globals: map[int32]int32{}, never: map[int32]bool{}, atOnce: atOnce, waits: waits, leaves: leaves}
		prog := l.program()
		if len(l.ending) == 0 && len(l.needed) == 0 && len(l.unneeded) == 0 {
			mir.MarkCaptures(prog)
			return prog
		}
		for _, key := range l.ending {
			atOnce[key] = true
		}
		for _, key := range l.needed {
			waits[key] = true
		}
		for _, key := range l.unneeded {
			leaves[key] = true
		}
		info.Types = l.untouched
	}
}

// program lowers the whole program once.
func (l *lowerer) program() mir.Program {
	tree, info := l.tree, l.info
	l.endless()
	l.prog = mir.Program{File: tree.File, Funcs: []mir.Func{}, Globals: []mir.Global{}, Start: []int32{}, Main: -1, Packages: []mir.Package{}, Files: []mir.File{}, Hides: info.Hides}
	for p, pkg := range info.Packages {
		l.prog.Packages = append(l.prog.Packages, mir.Package{Prefix: l.prefix(int32(p)), Name: pkg.Name, Held: pkg.Held, Header: pkg.Header, Beside: pkg.Beside, Inline: []string{}})
	}
	// The `unsafe` blocks of the program, read from the tree and not from the checker:
	// the verifier holds what the checker allowed against them.
	l.unsafe = []source.Span{}
	for _, n := range tree.Nodes {
		if n.Kind == syntax.NodeUnsafe {
			l.unsafe = append(l.unsafe, n.Span)
		}
	}
	for range tree.Files {
		l.prog.Files = append(l.prog.Files, mir.File{Imports: []mir.Import{}})
	}
	for p, pkg := range info.Packages {
		for _, f := range pkg.Files {
			l.prog.Files[f].Pkg = int32(p)
		}
	}
	for _, o := range info.Objects {
		if o.Kind == check.ObjPackage {
			f := tree.File.Index(tree.Node(o.Ident).Span.Start)
			imports := l.prog.Files[f].Imports
			imports = append(imports, mir.Import{Name: o.Name, Pkg: o.Imported})
			l.prog.Files[f].Imports = imports
		}
	}
	l.funcAt, l.lits, l.litAt, l.thunks = []int32{}, map[int32][]capture{}, map[int32]int32{}, map[string]int32{}
	l.from, l.to, l.root = []types.Type{}, []types.Type{}, -1
	l.instAt, l.litCopy, l.pointed = map[string]int32{}, map[int64]int32{}, map[string]int32{}
	l.pointedAs = map[string]bool{}
	for fi, f := range info.Funcs {
		switch {
		case f.Lit && f.Of == 0:
			// A literal of a template too: the body of an instance finds its own
			// through it.
			l.litAt[f.Decl] = int32(fi)
		case f.Of == 0 || !f.Live:
		case f.Lit:
			// An instance that is built and is a stand in instance as well has two
			// entries for each literal: the one of the program that is lowered here
			// is the one it finds.
			if info.Compiled(int32(fi)) {
				l.litCopy[litKey(info.Root(int32(fi)), f.Of-1)] = int32(fi)
			}
		default:
			l.instAt[check.InstKey(f.Of-1, f.TArgs)] = int32(fi)
		}
	}
	l.valueName = map[string]string{}
	l.came = map[int32]mir.Operand{}
	l.pins, l.copied = map[int32]bool{}, map[int32]bool{}
	l.given, l.held = map[int32][]int32{}, map[int32]int32{}
	l.late, l.taking, l.mates = map[int32][]takenLate{}, []int32{}, map[int32][]int32{}
	l.received, l.single = []int32{}, map[int32]int32{}
	l.beside = map[int32]int32{}
	l.lentOut, l.lefts, l.rests = map[int32][]handedOut{}, []leftAt{}, map[int32][]remains{}
	l.ledOut = map[int32][]ledOut{}
	l.carriers = map[int32]carried{}
	l.literals = map[int32]int32{}
	l.leads = map[int32]bool{}
	l.started, l.yielded = map[string]int{}, map[int32][]mir.Operand{}
	l.parts = map[int32][]mir.Operand{}
	l.shows = map[int32]shown{}
	l.lends = map[int32]lentFunc{}
	for _, f := range info.Funcs {
		for _, c := range f.Captures {
			l.pins[c.Obj] = true
			if f.Escapes {
				l.copied[c.Obj] = true
			}
		}
	}

	// Package variables, in the order they are declared: the packages in the order
	// they are initialized, and the files of each in theirs.
	files := []int{}
	for _, p := range info.Packages {
		files = append(files, p.Files...)
	}
	for _, fi := range files {
		root := tree.Node(tree.Files[fi].Root)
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
					l.prog.Globals = append(l.prog.Globals, mir.Global{Pkg: o.Pkg, Name: l.prefix(o.Pkg) + "." + o.Name, Type: o.Type, Span: tree.Node(ident).Span})
				}
			}
		}
	}

	// The functions the file declares keep the indices the checker gave them, which
	// the methods in the table of types go by: the checker lists them first. A function
	// literal comes after them, and a signature without a body (a method an interface
	// asks for, a function type) has no function. The names are fixed first, because a
	// call may come before the function it calls.
	isInit := map[int32]int{}
	numbered := make([]int, len(info.Packages))
	for _, fi := range info.Inits {
		at := info.Funcs[fi].Pkg
		isInit[fi] = numbered[at]
		numbered[at]++
	}
	names := map[int32]string{}
	instNames := map[string]bool{}
	inside := map[int32]int{}
	for fi := range info.Funcs {
		if !info.Compiled(int32(fi)) {
			// A signature without a body, a template, or an instance that nothing
			// reaches.
			l.funcAt = append(l.funcAt, -1)
			continue
		}
		l.enter(int32(fi))
		cf := l.self(int32(fi))
		name := l.prefix(cf.Pkg) + "." + cf.Name
		if cf.Of != 0 && !cf.Lit {
			// Two lists of type arguments may be written alike and be two lists: a
			// type declared in two functions, a struct without a name in two
			// packages, a function type that an instance made beside the one the
			// program writes. Each instance is a function of its own, with a name of
			// its own; the literals in it are named after it.
			name = l.prefix(cf.Pkg) + "." + l.instName(cf)
			if cf.Method {
				// A method of an instance of its type: `main.List[int].Push`. The prefix
				// names the package, which the type is written with outside of `main`.
				of := strings.ReplaceAll(info.Types.String(cf.RecvType), ", ", ",")
				if shown := info.Types.Packages(); int(cf.Pkg) < len(shown) {
					of = strings.TrimPrefix(of, shown[cf.Pkg]+".")
				}
				if written, one := l.ofOne(l.info.Funcs[cf.Of-1]); one {
					of = written
				}
				name = l.prefix(cf.Pkg) + "." + of + "." + strings.ReplaceAll(cf.Name, ", ", ",")
			}
			first := name
			for n := 2; instNames[name]; n++ {
				name = first + "$" + strconv.Itoa(n)
			}
			instNames[name] = true
		}
		of, one := "", false
		if cf.Forwards != types.Invalid {
			// The type stands in parentheses, as no other function has it: a declaration in a function may have the
			// name of a type of the package. Two interface types may be written alike as well.
			name = l.prefix(cf.Pkg) + ".(" + strings.ReplaceAll(info.Types.String(cf.Forwards), ", ", ",") + ")." + cf.Name
			first := name
			for n := 2; instNames[name]; n++ {
				name = first + "$" + strconv.Itoa(n)
			}
			instNames[name] = true
		} else if cf.Method && cf.Of == 0 {
			name = l.prefix(cf.Pkg) + "." + info.Types.Name(cf.RecvType) + "." + cf.Name
			if of, one = l.ofOne(cf); one {
				name = l.prefix(cf.Pkg) + "." + of + "." + cf.Name
			}
		}
		if cf.Method && cf.Of == 0 && cf.Forwards == types.Invalid && (cf.StandIn != 0 || one) {
			// A method of a stand in type: the stand ins of one type parameter share
			// its name. Two types that are written out may be shown alike as well.
			first := name
			for n := 2; instNames[name]; n++ {
				name = first + "$" + strconv.Itoa(n)
			}
			instNames[name] = true
		}
		if n, ok := isInit[int32(fi)]; ok {
			// The init functions of a package share one name in the source, so each
			// gets a number, in the order they run. No other function can have such
			// a name.
			name = l.prefix(cf.Pkg) + ".init." + strconv.Itoa(n)
		}
		if cf.Lit {
			// A literal is named after the function it is written in, with a number.
			outer := l.prefix(cf.Pkg) + ".$init"
			if cf.Outer >= 0 {
				outer = names[cf.Outer]
			}
			inside[cf.Outer]++
			name = outer + ".func" + strconv.Itoa(inside[cf.Outer])
			l.lits[int32(fi)] = l.effective(cf, int32(fi))
			if l.initial(int32(fi)) {
				l.lits[int32(fi)] = l.lentGlobals(cf.Decl, l.lits[int32(fi)])
			}
		} else if cf.Extern && cf.Dots > 0 && len(cf.Params) >= int(cf.Dots) {
			// Made for a call that passes more than the declaration names.
			passed := []types.Type{}
			for _, p := range cf.Params {
				passed = append(passed, info.Objects[p].Type)
			}
			name += l.behindDots(passed, cf.Dots)
		} else if len(l.prog.Funcs) != fi && cf.Of == 0 && cf.StandIn == 0 && cf.Forwards == types.Invalid {
			broken("a function the file declares after a signature without a body")
		}
		names[int32(fi)] = name
		l.funcAt = append(l.funcAt, int32(len(l.prog.Funcs)))
		made := l.signature(name, cf, l.lits[int32(fi)])
		if cf.Forwards != types.Invalid {
			made.Made, made.Forwards, made.Span = true, true, l.span(info.Funcs[info.Types.IMethod(cf.Forwards, int(cf.Slot)).Func].Decl)
		}
		made.Unread = info.LeftOut(int32(fi))
		if root := info.Root(int32(fi)); cf.Of != 0 && root >= 0 && info.Funcs[root].Of != 0 && (info.Funcs[root].StandIn == 0 || !info.Probe) {
			// What a message says about the function, or about a literal in it. An
			// instance for stand in types is the function as it is written, and a
			// message about it says no more than that.
			made.Inst = info.Funcs[root].Name
			made.Stood = info.Funcs[info.Funcs[root].Of-1].Stood
			if asked := info.Funcs[root].Asked; asked != 0 {
				made.Asked = tree.Node(asked).Span
			}
		}
		l.prog.Funcs = append(l.prog.Funcs, made)
	}
	l.enter(-1)
	if info.Main >= 0 {
		l.prog.Main = l.funcAt[info.Main]
	}
	// The functions that give the package variables their values, one for each
	// package that has some, have their place before any function the compiler writes
	// on the way.
	starts := make([]int32, len(info.Packages))
	for p := range info.Packages {
		starts[p] = -1
	}
	for _, g := range info.Globals {
		if starts[g.Pkg] < 0 && !info.Probe {
			starts[g.Pkg] = int32(len(l.prog.Funcs))
			l.prog.Funcs = append(l.prog.Funcs, mir.Func{})
		}
	}
	// Which variables a deferred literal takes over, and which results it is handed through a
	// holder, is found first: it says what the literal takes.
	given := false
	for fi, cf := range info.Funcs {
		if info.Compiled(int32(fi)) && info.Bodied(int32(fi)) && !cf.Extern && len(cf.Defers) > 0 {
			l.takenOver(int32(fi))
			given = given || len(cf.Handed) > 0
		}
	}
	if len(l.late) > 0 || given {
		l.untouched = l.info.Types.Clone()
	}
	for fi, cf := range info.Funcs {
		if info.Compiled(int32(fi)) && info.Bodied(int32(fi)) && !cf.Extern && len(cf.Defers) > 0 {
			l.handed(int32(fi))
		}
	}
	// A literal is lowered before the function it is written in, the innermost first:
	// whether it writes what it captured is read from its body, and decides how the
	// function around it hands the captured places over.
	for fi := len(info.Funcs) - 1; fi >= 0; fi-- {
		if info.Funcs[fi].Lit && info.Compiled(int32(fi)) {
			l.function(int32(fi))
			l.settleCaptures(int32(fi))
			l.remaining(int32(fi))
		}
	}
	for fi, cf := range info.Funcs {
		switch {
		case cf.Extern:
			l.extern(int32(fi))
		case cf.Forwards != types.Invalid && info.Bodied(int32(fi)):
			l.forwarder(int32(fi))
		case !cf.Lit && info.Compiled(int32(fi)) && info.Bodied(int32(fi)):
			l.function(int32(fi))
		case !cf.Lit && info.Compiled(int32(fi)):
			l.stub(int32(fi))
		}
	}
	// What runs before `main`: the packages one after the other, each one that a
	// package imports before it. A package gives its variables their values, then its
	// `init` functions run in the order they are written.
	for p := range info.Packages {
		if starts[p] >= 0 {
			l.initializer(starts[p], int32(p))
			l.prog.Start = append(l.prog.Start, starts[p])
		}
		for _, fi := range info.Inits {
			if info.Funcs[fi].Pkg == int32(p) && !info.Probe {
				l.prog.Start = append(l.prog.Start, l.funcAt[fi])
			}
		}
	}
	l.prog.Types = l.bound()
	return l.prog
}

// ofOne returns the receiver of a method that one instance of a type has, as it is written: such
// a method is named after that, as in `main.NodeAt.Text`. It reports whether f is one.
func (l *lowerer) ofOne(f check.Func) (string, bool) {
	T := &l.info.Types
	if o := T.Origin(f.RecvType); o == types.Invalid || o == f.RecvType {
		return "", false
	}
	written := strings.TrimSuffix(l.obj(f.Object).Name, "."+f.Name)
	return strings.ReplaceAll(written, ", ", ","), true
}

// bound returns the table of types for the passes that follow. An instance of a type
// that is declared with type parameters gets its methods here: those that the program
// reaches, each with the function that was made for it. The cleanup method of an
// instance is among them whenever the type has one: a value whose cleanup method
// nothing would call is a mistake of the compiler, and it stops here.
func (l *lowerer) bound() types.Table {
	T := &l.info.Types
	for fi, cf := range l.info.Funcs {
		if cf.Of == 0 || cf.Lit || !cf.Method || !l.info.Compiled(int32(fi)) || T.Origin(cf.RecvType) == types.Invalid {
			continue
		}
		for _, m := range T.Methods(T.Origin(cf.RecvType)) {
			if m.Name == l.info.Funcs[cf.Of-1].Name && m.Own == 0 {
				m.Func, m.Sig = l.funcAt[fi], cf.Sig
				T.BindMethod(cf.RecvType, m)
			}
		}
	}
	for i := 0; i < T.NumInstances(); i++ {
		t := T.InstanceAt(i)
		if T.Mentions(t) {
			continue
		}
		for _, m := range T.Methods(t) {
			if m.Own > 0 {
				// One function for each list of type arguments of its own: the
				// instance keeps the name alone, which hides what it hid.
				T.BindMethod(t, m)
				continue
			}
			if m.Name != types.Cleanup {
				continue
			}
			if _, made := l.instAt[check.InstKey(m.Func, T.TypeArgs(t))]; !made {
				broken("an instance of a type whose cleanup method the checker did not ask for: " + T.String(t))
			}
		}
	}
	if !l.info.Probe {
		// The stand in types were made for the functions that are followed once, in
		// a program of their own. This one holds no value of them.
		T.ForgetStandIns()
	}
	table := T.Backend()
	for fi, cf := range l.info.Funcs {
		if cf.Forwards != types.Invalid {
			table.SetForward(cf.Forwards, int(cf.Slot), l.funcAt[fi])
		}
	}
	return table
}

// blocksAt returns the `unsafe` blocks that a function has to do with: those written
// in it, and those it is written in, which a function literal is. The offsets of a
// build name one place of one file, so a span lies in a block only where the program
// wrote it there.
func (l *lowerer) blocksAt(span source.Span) []source.Span {
	out := []source.Span{}
	for _, b := range l.unsafe {
		if b.Start < span.End && span.Start < b.End {
			out = append(out, b)
		}
	}
	return out
}

// scopesIn returns the parts of a body in which names can be declared: see mir.Func.Scopes. The body of a
// function literal has parts of its own. Each variable whose part its name does not show learns here which one it is:
// in `if a := f() { ... } else { ... }` that of `a` is the first block, and that of the error the second.
func (l *lowerer) scopesIn(body int32) []source.Span {
	type part struct {
		node int32
		rest source.Span // what follows the statement that the node is in, where that declares variables
		deep int         // how many such parts it is in
	}
	out, todo := []source.Span{}, []part{{node: body}}
	for len(todo) > 0 {
		next := []part{}
		for _, at := range todo {
			n := l.tree.Node(at.node)
			list := false
			switch n.Kind {
			case syntax.NodeFuncLit:
				continue
			case syntax.NodeBlock, syntax.NodeCase, syntax.NodeCommCase:
				if at.node != body { // that is the function
					out = append(out, n.Span)
				}
				list = true
			case syntax.NodeIf, syntax.NodeFor, syntax.NodeRange, syntax.NodeSwitch, syntax.NodeTypeSwitch, syntax.NodeSelect:
				out = append(out, n.Span)
			case syntax.NodeIdent:
				if obj := l.info.Ref[at.node]; obj != 0 && at.rest.End > 0 && l.obj(obj).Ident == at.node {
					if local, ok := l.locals[obj]; ok {
						l.f.Locals[local].Block = at.rest
					}
				}
			}
			if obj := l.info.Implicit[at.node]; obj != 0 {
				own := n.Span
				if n.Kind == syntax.NodeIf {
					own = l.span(n.D)
				}
				if n.Kind == syntax.NodeOr {
					own = l.span(n.C)
					if l.tree.Node(n.C).Kind != syntax.NodeBlock {
						out = append(out, own) // `or return err`
					}
				}
				if local, ok := l.locals[obj]; ok {
					l.f.Locals[local].Block = own
				}
			}
			deep := at.deep
			for _, child := range l.tree.Children(at.node) {
				c, rest := l.tree.Node(child), at.rest
				defines := c.Kind == syntax.NodeAssign && c.Op == syntax.Define
				if list {
					rest = source.Span{}
					if deep < nested && (defines || c.Kind == syntax.NodeVarDecl) {
						deep++
						rest = source.Span{Start: c.Span.End, End: n.Span.End}
						out = append(out, rest)
					}
				} else if defines && n.Kind == syntax.NodeIf && child == n.B {
					rest = l.span(n.C)
				} else if n.Kind == syntax.NodeOr && child == n.B {
					rest = source.Span{} // the name of the error, whose part is known already
				}
				next = append(next, part{node: child, rest: rest, deep: deep})
			}
		}
		todo = next
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Start < out[j].Start || out[i].Start == out[j].Start && out[i].End > out[j].End
	})
	return out
}

// nested is how many statements that declare variables have a part of their own behind them, in one block and those
// around it. LLVM and a debugger go through such parts one inside the other.
const nested = 1000

// signature returns a function with its parameters and results, and no body yet.
func (l *lowerer) signature(name string, cf check.Func, caps []capture) mir.Func {
	f := mir.Func{Pkg: cf.Pkg, File: cf.File, Name: name, Span: l.tree.Node(cf.Decl).Span, Params: []int32{}, Results: []int32{}, Locals: []mir.Local{}, Blocks: []mir.Block{}}
	if cf.Lit && cf.Escapes && cf.EscapesAt != cf.Decl {
		f.Kept = l.tree.Node(cf.EscapesAt).Span
	}
	if cf.Lit && len(cf.Gives) > 0 {
		f.Gave = l.tree.Node(cf.Gives[0]).Span
	}
	f.Unsafe = cf.Unsafe
	f.Loop, f.Once, f.Started, f.Shipped = cf.Loop, cf.Once, cf.Started, cf.Shipped
	f.NoPreempt, f.NoPanic, f.Noted = cf.NoPreempt, cf.NoPanic, cf.Starts || cf.Waiting
	if cf.Called {
		f.Called, f.Symbol, f.NoReturn = true, cf.Symbol, cf.NoReturn
	}
	f.UnsafeBlocks = l.blocksAt(f.Span)
	// What a literal captures comes first: each is a place of the function around it,
	// which the literal reaches where it is.
	for _, c := range caps {
		borrow := mir.BorrowNone
		if c.lent {
			// A place of the parameter that the `from` clause of the function around
			// the literal names: the function value borrows it.
			borrow = mir.BorrowRead
			if l.obj(c.obj).Mode == types.ModeInout {
				borrow = mir.BorrowWrite
			}
		}
		// The function value that an adapter takes over stays one that borrows where
		// a literal captures it.
		taken := len(c.fields) == 0 && c.holder == mir.NotHolder && l.obj(c.obj).Param && len(l.obj(c.obj).Lenders) > 0
		name := c.name
		if c.given || c.led != 0 {
			name = "" // the variable that the literal has of it is named so
		}
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalParam, Name: name, Type: c.typ, Ref: true, Holder: c.holder, Borrow: borrow, Carried: taken, Slot: c.given && cf.Loop, Out: l.obj(c.obj).Ret != 0, Span: l.tree.Node(c.node).Span})
		f.Params = append(f.Params, int32(len(f.Locals)-1))
	}
	f.Captures = int32(len(caps))
	add := func(obj int32, kind mir.LocalKind) int32 {
		o := l.obj(obj)
		local := mir.Local{Kind: kind, Name: o.Name, Type: o.Type, Span: f.Span}
		if o.Ident != 0 {
			local.Span = l.tree.Node(o.Ident).Span
		}
		if local.Name == "_" && kind == mir.LocalParam {
			// Nothing reads it. A result of that name starts at its zero value and is
			// returned like any other.
			local.Name = ""
		}
		if kind == mir.LocalParam {
			// An `inout` parameter is the place of the caller. A value of a move type
			// that is only lent is held by its bits, which the function does not own.
			switch l.passTo(cf, obj) {
			case mir.PassRef:
				// The parameter that the function lends its caller a place of.
				local.Ref, local.ReadOnly = true, true
			case mir.PassInout:
				// One that is declared `inout var` is the caller's variable, which
				// owns its slice; a slice without the word is a window.
				local.Ref, local.Whole = true, o.Whole
			case mir.PassLend:
				local.Dependent = true
				// The receiver of a method on a function type is lent for reading:
				// the method does not call it, since nothing at a call of the method
				// says that the place which holds the function is written. The same
				// holds for an optional of a function, `type Hook (mutating func())?`.
				if cf.Method && cf.Recv == obj && (l.info.Types.Under(o.Type) == types.KindFunc || l.info.Types.HoldsMutating(o.Type)) {
					local.ReadOnly = true
				}
				// So is a parameter of an instance that the template writes with a
				// type parameter: code checked for every type calls none.
				if o.NoCall {
					local.ReadOnly = true
				}
			}
		}
		f.Locals = append(f.Locals, local)
		return int32(len(f.Locals) - 1)
	}
	if cf.Method {
		f.Params = append(f.Params, add(cf.Recv, mir.LocalParam))
	}
	for _, obj := range cf.Params {
		f.Params = append(f.Params, add(obj, mir.LocalParam))
	}
	f.From = []types.Source{}
	for _, src := range l.info.Sources(cf) {
		// What the function returns borrows: from the argument of this parameter
		// where it is lent, and from what the argument borrowed from where the
		// function takes it over.
		at := len(caps)
		if src.Obj != cf.Recv || !cf.Method {
			for i, obj := range cf.Params {
				if obj == src.Obj {
					at = len(f.Params) - len(cf.Params) + i
				}
			}
		}
		f.From = append(f.From, types.Source{At: at, Self: src.Self, Path: src.Path, Only: src.Only})
		f.Clause, f.Each = l.clause(cf), l.clauses(cf)
		if l.obj(src.Obj).Mode == types.ModeSink && !l.info.Types.HoldsBorrow(l.obj(src.Obj).Type) {
			f.Locals[f.Params[at]].Carried = true
		}
	}
	if cf.Recovers != 0 {
		f.Recovers = true
		f.Locals = append(f.Locals, l.panicPassed(f.Span))
		f.Params = append(f.Params, int32(len(f.Locals)-1))
	}
	f.Stops = cf.Recovery != 0
	if l.info.Lends(cf) && len(cf.Results) == 1 {
		// The place that is lent, or none, or an error.
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalResult, Type: l.lentType(cf, 0), Span: f.Span})
		f.Results = append(f.Results, int32(len(f.Locals)-1))
		return f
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
	for i, obj := range cf.Results {
		at := add(obj, mir.LocalResult)
		if l.info.LendsAt(cf, i) {
			f.Locals[at].Type = l.lentType(cf, i)
		}
		f.Results = append(f.Results, at)
	}
	if len(f.From) > 0 && len(f.Results) == 1 && !l.info.Types.HoldsBorrow(f.Locals[f.Results[0]].Type) {
		f.Locals[f.Results[0]].Carried = true
	}
	return f
}

// extern gives a function declared with `extern` its body: the one statement that
// calls the function of C with the parameters, and stores what it returns.
func (l *lowerer) extern(fi int32) {
	cf := l.info.Funcs[fi]
	f := l.prog.Funcs[l.funcAt[fi]]
	f.Extern = cf.Symbol
	if cf.Support != "" {
		f.Extern = cf.Support
	}
	f.Unwinds, f.Dots, f.Blocking = cf.Unwinds, cf.Dots, cf.Blocking
	// The blocks of the file say where its calls may stand, not what it holds.
	f.UnsafeBlocks = []source.Span{}
	dest := int32(len(f.Locals))
	if len(f.Results) == 1 {
		dest = f.Results[0]
	} else {
		f.Locals = append(f.Locals, mir.Local{Kind: mir.LocalTemp, Type: types.Int, Span: f.Span})
	}
	taken := []mir.Operand{}
	for _, param := range f.Params {
		if t := f.Locals[param].Type; !l.info.Types.IsCopy(t) {
			taken = append(taken, mir.Move(mir.LocalPlace(param), t))
		}
	}
	f.Blocks = []mir.Block{{
		Stmts: []mir.Stmt{{Kind: mir.StmtAssign, Rv: mir.RvExtern, Dest: mir.LocalPlace(dest), Args: taken, Span: f.Span}},
		Term:  mir.Term{Kind: mir.TermReturn, Span: f.Span},
	}}
	l.prog.Funcs[l.funcAt[fi]] = f
}

// stub gives a function that the program being lowered has for its signature alone a
// body that never returns: one block that goes on at itself. The program that is
// followed for the stand in instances has every other function so. What calls such a
// function is followed by what the signature says, as every call is. In the program that is
// built only a function that nothing reaches has one (see mir.Func.Unread).
func (l *lowerer) stub(fi int32) {
	f := l.prog.Funcs[l.funcAt[fi]]
	f.Blocks = []mir.Block{{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermGoto, Then: 0, Span: f.Span}}}
	l.prog.Funcs[l.funcAt[fi]] = f
}

// body is function with the results that are returned by name as answers has them.
func (l *lowerer) body(fi int32) {
	l.enter(fi)
	cf := l.self(fi)
	l.fn = fi
	l.f = l.prog.Funcs[l.funcAt[fi]]
	l.locals = map[int32]int32{}
	l.jumps = map[int32]jump{}
	l.through = -1
	l.scopes, l.gone = []scope{}, map[int32]bool{}
	l.caps = l.lits[fi]
	l.holders, l.order, l.loops, l.defers = map[int32]int32{}, []int32{}, 0, 0
	l.held = map[int32]int32{}
	l.taking, l.mates = []int32{}, map[int32][]int32{}
	for range l.late[fi] {
		l.taking = append(l.taking, -1)
	}
	l.received, l.single = []int32{}, map[int32]int32{}
	l.beside = map[int32]int32{}
	l.lentOut, l.lefts = map[int32][]handedOut{}, []leftAt{}
	l.ledOut, l.ahead = map[int32][]ledOut{}, map[int32][]int32{}
	l.carriers = map[int32]carried{}
	l.literals = map[int32]int32{}
	l.leads = map[int32]bool{}
	l.parts = map[int32][]mir.Operand{}
	l.outs = []int32{}
	l.sites = []int32{}
	l.telling = []telling{}
	at := len(l.caps)
	for i, c := range l.caps {
		if len(c.fields) == 0 {
			l.locals[c.obj] = l.f.Params[i]
		}
	}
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
	l.open(true)
	// These hold nothing before anything can panic: what a literal was given is unpacked with a
	// check.
	l.takesFirst(fi)
	l.receive(cf)
	for _, named := range l.info.Sources(cf) {
		src := named.Obj
		if !l.obj(src).Cut || l.passTo(cf, src) != mir.PassRef || l.info.Types.Under(l.obj(src).Type) != types.KindSlice {
			continue
		}
		// The place of the slice is the caller's, and what the function gives another window
		// is a variable of its own.
		o, at := l.obj(src), l.span(l.obj(src).Ident)
		window := l.windowOf(mir.Copy(mir.LocalPlace(l.locals[src]), o.Type), false, at)
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalVar, Name: o.Name, Type: o.Type, Dependent: true, Span: at})
		l.locals[src] = int32(len(l.f.Locals) - 1)
		l.use(mir.LocalPlace(l.locals[src]), window, at)
	}
	waiting := l.waitsAlready(cf)
	for _, node := range cf.Defers {
		// What a `defer` statement holds back is known by a local of its own, which
		// holds nothing until the statement runs, or, in the body of a loop over a function, what
		// earlier turns of the loop put off.
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: types.Int, Dependent: true, Span: l.span(node)})
		holder := int32(len(l.f.Locals) - 1)
		l.holders[node] = holder
		l.order = append(l.order, holder)
		l.use(mir.LocalPlace(holder), waiting, l.span(node))
	}
	l.waitsInBodies(fi, cf, waiting)
	for _, r := range declared {
		// A result with a name starts at its zero value, as a variable does, and one of
		// the type `! E` as success, which is what a function without values returns
		// when nothing failed (ruling of 2026-12-16). One of another type without a
		// zero value has no value until the body gives it one, and one without a name
		// is given its value by a `return`: the ownership checker sees to both on every
		// path to a `return`.
		if t := l.f.Locals[r].Type; l.f.Locals[r].Name != "" {
			switch {
			case l.info.Types.HasZero(t):
				l.use(mir.LocalPlace(r), mir.Zero(t), span)
			case l.info.Types.OnlyFails(t):
				l.build(mir.LocalPlace(r), mir.AltPresent, []mir.Operand{}, span)
			}
		}
		if cf.Fails {
			// A named result of a function that can fail is a variable of the body:
			// a `return` gathers the results, or leaves them behind.
			l.keep(r)
		}
	}
	l.empty(fi)
	if l.turns && !l.info.Packages[cf.Pkg].Held {
		l.check(mir.PanicInjected, mir.Operand{}, mir.Operand{}, span)
	}
	body := l.tree.Node(cf.Decl).C
	if cf.Loop {
		l.enterBody(cf, span)
	}
	for _, ret := range cf.Rets {
		// What holds the values of a `return` in the body of a loop over a function
		// holds nothing until then.
		l.build(l.unseen(ret), mir.AltAbsent, []mir.Operand{}, span)
		l.f.Handed = append(l.f.Handed, l.unseen(ret).Root)
	}
	l.stmts(l.tree.Node(body).A)
	end := source.Span{Start: l.tree.Node(body).Span.End - 1, End: l.tree.Node(body).Span.End}
	if cf.Loop {
		// The end of the body is the end of a turn: the loop goes on.
		l.handBack(loopReady, true, end)
		if l.takesOut() {
			l.close(end) // the scope of the turn
		}
	}
	if cf.Fails && len(cf.Results) == 0 {
		// Reaching the end of a function that returns nothing but an error is success.
		l.succeed([]mir.Operand{}, end)
		l.leave(end)
	}
	l.runDefers(end, true)
	l.close(end)
	l.finish(len(l.f.Results) == 0, end)
	l.f.Scopes = l.scopesIn(body)
	l.neededLater()
	l.unwinds()
	if cf.Loop {
		l.onlyEntered()
	}
	l.prog.Funcs[l.funcAt[fi]] = l.f
}

// onlyEntered empties the blocks that control never comes to, as those behind a `return`. The function around a loop is told
// what the body of the loop writes, gives away and puts off, and none of that happens there. A call that is put off there
// leaves the function that would run it, and a loop over a function its body, which nothing names then: these are emptied
// as well.
func (l *lowerer) onlyEntered() {
	for b, entered := range l.f.Entered() {
		if entered {
			continue
		}
		for _, s := range l.f.Blocks[b].Stmts {
			l.f.Emptied = l.f.Emptied || s.Kind != mir.StmtEnd
		}
		l.noneOf(l.f.Blocks[b])
		l.f.Blocks[b] = never(l.f.Blocks[b])
	}
}

// noneOf empties the functions that the statements of a block name alone, where the block never runs.
func (l *lowerer) noneOf(block mir.Block) {
	for _, s := range block.Stmts {
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer && s.Rv != mir.RvClosure || s.Rv == mir.RvClosure && !l.prog.Funcs[s.Func].Loop {
			continue
		}
		f := l.prog.Funcs[s.Func]
		for _, within := range f.Blocks {
			l.noneOf(within)
		}
		f.Blocks = []mir.Block{never(f.Blocks[0])}
		f.Leads, f.Lends, f.Through, f.Undone, f.Later = []mir.Lead{}, []mir.Lead{}, []int32{}, []int32{}, 0
		l.prog.Funcs[s.Func] = f
	}
}

// never returns a block to which control does not come in the place of another.
func never(block mir.Block) mir.Block {
	return mir.Block{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermUnreachable, Span: block.Term.Span}}
}

// prefix returns what the symbols of a package start with: its import path, and the
// name `main` for the package that is built.
func (l *lowerer) prefix(pkg int32) string {
	if pkg == l.info.Target {
		if l.pkg == "runtime" {
			// A library of this name, which cb check checks, beside the package that
			// cb holds: the symbols of the two stay apart.
			return "%72untime"
		}
		return l.pkg
	}
	return mir.Prefix(l.info.Packages[pkg].Path)
}

// initializer builds the function that gives the variables of a package their values,
// in the order the checker found.
func (l *lowerer) initializer(at int32, pkg int32) {
	span := l.tree.Node(l.tree.Files[l.info.Packages[pkg].Files[0]].Root).Span
	l.fn = -1
	l.enter(-1)
	l.f = mir.Func{Pkg: pkg, File: int32(l.info.Packages[pkg].Files[0]), Name: l.prefix(pkg) + ".$init", Span: span, Params: []int32{}, Results: []int32{}, Locals: []mir.Local{}, Blocks: []mir.Block{}}
	l.locals = map[int32]int32{}
	l.jumps = map[int32]jump{}
	l.through = -1
	l.scopes, l.gone = []scope{}, map[int32]bool{}
	l.caps = []capture{}
	l.holders, l.order, l.loops, l.defers = map[int32]int32{}, []int32{}, 0, 0
	l.held = map[int32]int32{}
	l.taking, l.mates, l.telling = []int32{}, map[int32][]int32{}, []telling{}
	l.carriers = map[int32]carried{}
	l.literals = map[int32]int32{}
	l.leads = map[int32]bool{}
	l.parts = map[int32][]mir.Operand{}
	l.cur = l.block()
	placed := false
	for _, g := range l.info.Globals {
		spec := l.tree.Node(g.Spec)
		if g.Pkg != pkg || l.tree.ListLen(spec.C) == 0 {
			continue // of another package, or the variable keeps its zero value
		}
		if !placed {
			// A message about the function as a whole, as one about the room it needs
			// is, points at the first variable that is given a value.
			l.f.Span = spec.Span
			placed = true
		}
		// Each step is a statement: what it makes on the way lives until it ends.
		l.open(true)
		if g.Index >= 0 {
			l.declare(l.tree.ListAt(spec.A, int(g.Index)), l.tree.ListAt(spec.C, int(g.Index)))
		} else {
			value := l.tree.ListAt(spec.C, 0)
			results := l.call(value)
			for k := 0; k < l.tree.ListLen(spec.A); k++ {
				l.store(l.tree.ListAt(spec.A, k), l.part(value, k, results[k]))
			}
		}
		l.close(spec.Span)
	}
	l.finish(true, span)
	l.unwinds()
	l.prog.Funcs[at] = l.f
}

// namesResults reports whether a function gives its results names. Either all of them
// have one or none has.
func (l *lowerer) namesResults(cf check.Func) bool {
	return len(cf.Results) > 0 && l.obj(cf.Results[0]).Name != ""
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
	if t.Kind == mir.TermCall && l.prog.Funcs[t.Func].Recovers && len(t.Args) < len(l.prog.Funcs[t.Func].Params) {
		// Only a deferred call has a panic to hand on.
		t.Args = append(t.Args, mir.Arg{Value: mir.Zero(l.info.Types.Raw(types.Invalid)), Pass: mir.PassCopy})
	}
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
	l.gone[l.cur] = true
}

// ---- Scopes

// open starts a scope: a block, or a statement.
func (l *lowerer) open(block bool) {
	l.scopes = append(l.scopes, scope{block: block, locals: []int32{}})
}

// close ends the innermost scope where control leaves it at its end.
func (l *lowerer) close(span source.Span) {
	last := len(l.scopes) - 1
	l.ended(l.scopes[last].locals, span)
	open := []scope{}
	for i := 0; i < last; i++ {
		open = append(open, l.scopes[i])
	}
	l.scopes = open
}

// ends says that control leaves every scope from depth on, the innermost first, on a
// way other than their ends: a `return`, a `break`, a `continue`. The scopes stay
// open for the statements that follow.
func (l *lowerer) ends(depth int, span source.Span) {
	for i := len(l.scopes) - 1; i >= depth; i-- {
		l.ended(l.scopes[i].locals, span)
	}
}

// ended adds the statement that ends locals, the last made first. A local that owns
// nothing has no end: one that stands for a place, or holds the bits of a value that
// another owns. Nothing is added where control cannot come.
func (l *lowerer) ended(locals []int32, span source.Span) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone || l.gone[l.cur] {
		return
	}
	list := []int32{}
	for i := len(locals) - 1; i >= 0; i-- {
		if local := l.f.Locals[locals[i]]; (!local.Dependent || local.Pinned) && !local.Ref {
			list = append(list, locals[i])
		}
	}
	if len(list) > 0 {
		l.emit(mir.Stmt{Kind: mir.StmtEnd, Locals: list, Span: span})
	}
}

// keep puts a local in the innermost scope.
func (l *lowerer) keep(local int32) {
	last := len(l.scopes) - 1
	if last < 0 {
		return
	}
	locals := l.scopes[last].locals
	locals = append(locals, local)
	l.scopes[last].locals = locals
}

// declared puts a variable in the innermost block.
func (l *lowerer) declared(local int32) {
	for i := len(l.scopes) - 1; i >= 0; i-- {
		if l.scopes[i].block {
			locals := l.scopes[i].locals
			locals = append(locals, l.mates[local]...)
			locals = append(locals, local)
			l.scopes[i].locals = locals
			break
		}
	}
	for _, mate := range l.mates[local] {
		l.vacant(mate)
	}
}

// release takes a local out of its scope: its end is said by hand, with finish, on
// each way control takes from here.
func (l *lowerer) release(local int32) {
	for i := len(l.scopes) - 1; i >= 0; i-- {
		kept := []int32{}
		found := false
		for _, other := range l.scopes[i].locals {
			if other == local {
				found = true
				continue
			}
			kept = append(kept, other)
		}
		if found {
			l.scopes[i].locals = kept
			return
		}
	}
}

// over ends one local, here.
func (l *lowerer) over(local int32, span source.Span) {
	l.ended([]int32{local}, span)
}

// marked reports whether a temporary of a type gets an end. One that holds a number, a
// boolean or a member of a closed enum does not: it owns nothing, and nothing can refer
// to a part of it. One that is lent where it is has one all the same: see lentUntil.
func (l *lowerer) marked(t types.Type) bool {
	T := &l.info.Types
	if T.IsBorrow(t) {
		return T.NeedsDrop(t) // the error that may stand in the place of a borrow
	}
	u := T.Underlying(t)
	// A number with a cleanup method, as a `type Fd int`, owns what the method
	// stands for, and has an end like any other value of a move type.
	return !(T.IsNumeric(u) || T.IsBoolean(u) || T.IsEnum(t)) || !T.IsCopy(t)
}

// lentUntil gives a temporary whose address a call is lent an end, whatever it holds: what the
// call returns may refer to it, and it lives until the end of its statement, as every value does
// that is made for a call.
//
// An interface value that is lent what it shows owns nothing, and lasts as long as the function. In the body
// of a loop over a function that is one turn of the loop, and a call that the body puts off runs later, when
// the function around the loop returns. So there its end is said, where the body ends. A window that no
// variable holds is given an end where something refers to it, in every function: see emit.
func (l *lowerer) lentUntil(at mir.Place) mir.Place {
	if at.Global || l.f.Locals[at.Root].Kind != mir.LocalTemp {
		return at
	}
	for _, step := range at.Proj {
		if step.Kind == mir.ProjLent {
			return at // a place that the temporary only leads to
		}
	}
	if made := l.f.Locals[at.Root]; made.Dependent {
		if l.f.Loop && !made.Ref && !made.Pinned && l.info.Types.Under(made.Type) != types.KindSlice {
			l.release(at.Root)
			l.f.Locals[at.Root].Pinned = true
			locals := l.scopes[0].locals
			locals = append(locals, at.Root)
			l.scopes[0].locals = locals
		}
		return at
	} else if l.marked(made.Type) {
		return at
	}
	for _, open := range l.scopes {
		for _, local := range open.locals {
			if local == at.Root {
				return at
			}
		}
	}
	l.keep(at.Root)
	return at
}

// emit adds a statement to the current block.
func (l *lowerer) emit(s mir.Stmt) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	stmts := l.f.Blocks[l.cur].Stmts
	stmts = append(stmts, s)
	l.f.Blocks[l.cur].Stmts = stmts
	if (s.Kind == mir.StmtBorrow || s.Kind == mir.StmtHeld) && !s.Base.Global && len(s.Base.Proj) == 0 && l.f.Locals[s.Base.Root].Dependent {
		if at := mir.WindowIn(mir.Program{Types: l.info.Types}, l.f, s.Base, s.Dest.Root, s.Part); at >= 0 && l.f.Locals[at].Kind != mir.LocalParam {
			// What refers to the variable of a window, and not to the elements alone, is good
			// until the variable ends with its block. A window without a name owns nothing
			// that its statement would have to free, so it stays as long as one with a name.
			if l.f.Locals[at].Kind == mir.LocalTemp && !l.f.Locals[at].Pinned {
				l.release(at)
				l.declared(at)
			}
			l.f.Locals[at].Pinned = true
		}
	}
}

// temp adds a temporary and returns its local. It lives until the statement that
// made it ends.
func (l *lowerer) temp(t types.Type, span source.Span) int32 {
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Span: span})
	local := int32(len(l.f.Locals) - 1)
	if l.marked(t) {
		l.keep(local)
	}
	return local
}

// use adds `dest = value`: the value is stored in the place. A value of a move type
// has one owner, so it leaves the place it is read from. A local that is dependent
// owns nothing: it borrows what an owner holds, or takes the bits another dependent
// local has.
func (l *lowerer) use(dest mir.Place, value mir.Operand, span source.Span) {
	l.useAlone(dest, value, span)
	if at, ok := l.beside[dest.Root]; ok && !dest.Global && len(dest.Proj) == 0 {
		// The variable holds another function from here on, with a call of its own.
		l.useAlone(mir.LocalPlace(at), mir.Zero(l.f.Locals[at].Type), span)
	}
}

// useAlone is use for a place that no other local stands beside.
func (l *lowerer) useAlone(dest mir.Place, value mir.Operand, span source.Span) {
	if l.bits(dest) {
		if value.Kind == mir.OperandCopy && !l.info.Types.IsCopy(value.Type) && !l.bits(value.Place) {
			if value.Span.End > value.Span.Start {
				span = value.Span // where the program wrote the place
			}
			l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: dest, Base: value.Place, Span: span})
			return
		}
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: dest, A: value, Span: span})
		return
	}
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: dest, A: l.give(value), Span: span})
}

// bits reports whether a place is a local that holds the bits of a value it does not
// own: a parameter a value of a move type is lent to, a window, a temporary that
// borrows.
func (l *lowerer) bits(p mir.Place) bool {
	return !p.Global && len(p.Proj) == 0 && l.f.Locals[p.Root].Dependent && !l.f.Locals[p.Root].Ref
}

// fill stores the first value of a place: a part of a value that is being built, a new
// element of a slice, the value of an entry of a map that was given up, a package
// variable where it is initialized. Nothing is freed there.
func (l *lowerer) fill(dest mir.Place, value mir.Operand, span source.Span) {
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvUse, Dest: dest, A: l.give(value), Span: span, Fresh: true})
}

// set gives a variable a value: its first one where a package variable is
// initialized, and one in place of another anywhere else.
func (l *lowerer) set(dest mir.Place, value mir.Operand, span source.Span) {
	if dest.Global && l.fn < 0 {
		l.fill(dest, value, span)
		return
	}
	l.use(dest, value, span)
}

// give returns an operand as it is where its value is stored: in a place, in a value
// with alternatives, in an interface value, or in a parameter that takes it over. A
// value of a copy type is copied. A value of a move type leaves the place it is read
// from, which holds nothing afterwards.
//
// The bits of a dependent local are not its own to give: they go on as they are, and
// the verifier sees to where.
func (l *lowerer) give(o mir.Operand) mir.Operand {
	if c, ok := l.carriedBy(o); ok {
		// A function value that borrows is given away by its owner: the carrier
		// that was read is left behind.
		moved := mir.Move(mir.LocalPlace(c.owner), o.Type)
		moved.Span = o.Span
		return moved
	}
	if o.Kind != mir.OperandCopy || l.info.Types.IsCopy(o.Type) || l.bits(o.Place) {
		return o
	}
	if len(o.Place.Proj) > 0 && o.Place.Proj[0].Kind == mir.ProjConcrete {
		// The whole of what an interface value holds leaves it, and the interface
		// value is used up with it. One that is only lent keeps what it holds.
		if root := l.f.Locals[o.Place.Root]; len(o.Place.Proj) > 1 || root.Ref || root.Dependent {
			return o
		}
	}
	moved := mir.Move(l.takenFrom(o), o.Type)
	moved.Span = o.Span
	return moved
}

// gives returns the operands of a list as they are where they are stored.
func (l *lowerer) gives(list []mir.Operand) []mir.Operand {
	out := []mir.Operand{}
	for _, o := range list {
		out = append(out, l.give(o))
	}
	return out
}

// isTemp reports whether an operand reads a whole temporary of the compiler, which no
// statement of the program can name.
func (l *lowerer) isTemp(o mir.Operand) bool {
	return o.Reads() && !o.Place.Global && len(o.Place.Proj) == 0 && l.f.Locals[o.Place.Root].Kind == mir.LocalTemp && l.f.Locals[o.Place.Root].Holder == mir.NotHolder && !l.f.Locals[o.Place.Root].Ref
}

// stand returns a temporary that stands for a place: it holds the address, and what
// is done to it is done to the place. write is set when the place is lent to be
// written.
func (l *lowerer) stand(p mir.Place, t types.Type, write bool, span source.Span) int32 {
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Ref: true, Dependent: true, Span: span})
	local := int32(len(l.f.Locals) - 1)
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(local), Base: p, Mut: write, Span: span})
	return local
}

// standFor is stand for what the function value that a call returns borrows from. written is set
// where the call is lent the place for writing: the function value may have its address then.
func (l *lowerer) standFor(p mir.Place, t types.Type, write bool, written bool, span source.Span) int32 {
	local := l.stand(p, t, write, span)
	if written {
		at := l.f.Locals[local]
		at.Borrow = mir.BorrowWrite
		l.f.Locals[local] = at
	}
	return local
}

// windowOf returns the value a variable that holds a window is given: the bits of
// another window as they are, and for a slice that is where it is (an owner, or a
// parameter that the caller lent for writing) a window of it, to write through when the
// function writes through the variable.
func (l *lowerer) windowOf(v mir.Operand, write bool, span source.Span) mir.Operand {
	if v.Kind != mir.OperandCopy || l.info.Types.IsCopy(v.Type) || l.bits(v.Place) {
		return v
	}
	if v.Span.End > v.Span.Start {
		span = v.Span
	}
	return l.bitsOf(v.Place, v.Type, write, span)
}

// bitsOf returns a temporary that holds the bits of the slice in a place, a window of all its
// elements, to write through where write is set.
func (l *lowerer) bitsOf(p mir.Place, t types.Type, write bool, span source.Span) mir.Operand {
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Dependent: true, Span: span})
	local := int32(len(l.f.Locals) - 1)
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(local), Base: p, Mut: write, Span: span})
	return mir.Copy(mir.LocalPlace(local), t)
}

// compute adds an assignment of an rvalue to a new temporary and returns the
// temporary as an operand.
func (l *lowerer) compute(t types.Type, s mir.Stmt, span source.Span) mir.Operand {
	local := l.temp(t, span)
	s.Kind, s.Dest, s.Span = mir.StmtAssign, mir.LocalPlace(local), span
	l.emit(s)
	return mir.Copy(mir.LocalPlace(local), t)
}

// Four helpers put a value where no later statement can change it. Two are for a value
// that is used up: stored, unwrapped, given away. Two are for a value that is only
// read: compared, measured, printed, lent.
//
//	           a place      an operand
//	used up    hold         fix
//	read       view         read
//
// The difference is in what happens to a value of a move type that a place of the
// program holds. Used up, it moves into the temporary, and the place holds nothing
// afterwards. Read, it stays where it is: the temporary borrows it and holds its bits,
// and the ownership checker sees to it that the place is left alone meanwhile. A value
// of a copy type is copied in both cases.

// hold returns a place that holds the value of an operand and nothing else does: the
// temporary itself when the operand is one, a new temporary otherwise. A variable of
// the program is never handed out: what is done to the value of an expression must
// not be done to the variable it was read from, and what is done to the variable
// later must not change the value.
func (l *lowerer) hold(o mir.Operand, span source.Span) mir.Place {
	if l.isTemp(o) {
		return o.Place
	}
	if o.Kind == mir.OperandCopy && l.bits(o.Place) && l.info.Types.HoldsCell(o.Type) {
		// What is only lent stays lent, and a value that holds a cell stays where it
		// is as long as it is lent: see view.
		return mir.LocalPlace(l.stand(o.Place, o.Type, false, span))
	}
	local := l.temp(o.Type, span)
	if o.Kind == mir.OperandCopy && l.bits(o.Place) && !l.info.Types.IsCopy(o.Type) {
		// What is only lent stays lent in the temporary.
		l.f.Locals[local].Dependent = true
	}
	l.use(mir.LocalPlace(local), o, span)
	return mir.LocalPlace(local)
}

// fix returns an operand whose value no later statement can change: a constant as it
// is, anything else put in a temporary.
func (l *lowerer) fix(o mir.Operand, span source.Span) mir.Operand {
	if !o.Reads() || l.isTemp(o) {
		return o
	}
	if _, ok := l.carriedBy(o); ok || (!o.Place.Global && len(o.Place.Proj) == 0 && l.f.Locals[o.Place.Root].Carried) {
		// The carrier of a function value that borrows, or the parameter that an
		// adapter takes over: a variable that holds one is never given another
		// value, and a copy of it would be no carrier and no owner.
		return o
	}
	return mir.Copy(l.hold(o, span), o.Type)
}

// view returns a place to read the value of an operand from, which no later statement
// can change.
func (l *lowerer) view(o mir.Operand, span source.Span) mir.Place {
	if l.isTemp(o) {
		return o.Place
	}
	if o.Kind == mir.OperandCopy && l.info.Types.HoldsCell(o.Type) {
		// A value that holds a cell is never copied while it is only looked at: a
		// cell may be written while it is lent for reading, so a copy would be read
		// while another writes, and would then go its own way. The temporary stands
		// for the place instead.
		return mir.LocalPlace(l.stand(o.Place, o.Type, false, span))
	}
	local := l.temp(o.Type, span)
	if o.Kind == mir.OperandCopy && !l.info.Types.IsCopy(o.Type) {
		l.f.Locals[local].Dependent = true
	}
	l.use(mir.LocalPlace(local), o, span)
	return mir.LocalPlace(local)
}

// read returns an operand to read a value from, which no later statement can change.
func (l *lowerer) read(o mir.Operand, span source.Span) mir.Operand {
	if !o.Reads() || l.isTemp(o) {
		return o
	}
	return mir.Copy(l.view(o, span), o.Type)
}

// operand returns an operand of an operator as what it is made of. A number, a string
// or a bool of a type with a cleanup method is a value of a move type, and an operator
// only looks at it: the right side of `x += d`, the count of `1 << c`, the sides of
// `a && b`, the count of `for range c`. Read as its underlying type, as under the
// conversion `int(c)`, it stays where it is: storing it in a temporary would take it
// away from its variable, and from an element or a field it cannot be taken at all.
func (l *lowerer) operand(o mir.Operand) mir.Operand {
	T := &l.info.Types
	if o.Reads() && !T.IsCopy(o.Type) && T.IsBasic(o.Type) {
		o.Type = T.Underlying(o.Type)
	}
	return o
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
	return l.info.Types.Default(l.nodeType(node))
}

func (l *lowerer) under(t types.Type) types.Kind {
	return l.info.Types.Under(t)
}

// strip returns an expression without the parentheses around it.
func (l *lowerer) strip(node int32) int32 {
	for {
		n := l.tree.Node(node)
		if n.Kind != syntax.NodeParen {
			return node
		}
		node = n.A
	}
}

// borrowOf returns what `&x` borrows, x without its parentheses, and whether the
// expression is such a borrow.
func (l *lowerer) borrowOf(node int32) (int32, bool) {
	n := l.tree.Node(l.strip(node))
	if n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		return l.strip(n.A), true
	}
	return 0, false
}

// blank reports whether a node is the blank name `_`.
func (l *lowerer) blank(node int32) bool {
	return l.tree.Node(node).Kind == syntax.NodeIdent && l.tree.Name(node) == "_"
}

// lendsReceiver reports whether a variable holds a method value that is only called or lent, and so
// borrows its receiver.
func (l *lowerer) lendsReceiver(o check.Object) bool {
	return o.Bound != 0 && l.info.Aux[o.Bound-1] == check.ValueLent
}

// known returns the place of a variable that this function has met. It is false for one that is declared further on, and for
// a variable of another function that a literal captured in parts or not at all.
func (l *lowerer) known(obj int32) (mir.Place, bool) {
	if l.foreign(obj) {
		for i, c := range l.caps {
			if c.obj == obj && c.led != 0 {
				return mir.LocalPlace(l.received[i]), true
			}
		}
		return mir.Place{}, false
	}
	if g, ok := l.globals[obj]; ok {
		return mir.GlobalPlace(g), true
	}
	if local, ok := l.locals[obj]; ok {
		return mir.LocalPlace(local), true
	}
	return mir.Place{}, false
}

// variable returns the place of the variable an object is.
func (l *lowerer) variable(obj int32) mir.Place {
	if l.foreign(obj) {
		for i, c := range l.caps {
			if c.obj == obj && c.led != 0 {
				return mir.LocalPlace(l.received[i])
			}
		}
		broken("a variable of another function that the literal did not capture whole")
	}
	if g, ok := l.globals[obj]; ok {
		return mir.GlobalPlace(g)
	}
	if local, ok := l.locals[obj]; ok {
		return mir.LocalPlace(local)
	}
	// A variable declared in the body: it gets its local when it is first met.
	o := l.obj(obj)
	local := mir.Local{Kind: mir.LocalVar, Name: o.Name, Type: o.Type, Out: o.Ret != 0, Span: l.f.Span}
	if o.Ident != 0 {
		local.Span = l.span(o.Ident)
	}
	// A borrow stands for a place that something else owns: it holds the address. A
	// window holds the bits of a slice, whose elements something else owns, and so does a borrow
	// that is given the handle of a map.
	local.Ref = addresses(o)
	local.Dependent = (windows(o) || o.Handle) && !l.info.Types.IsCopy(o.Type)
	if o.Lit != 0 && !l.info.Funcs[o.Lit-1].Escapes {
		// A literal that is only called or lent borrows what it captured, and the
		// variable holds it without owning anything.
		local.Dependent = true
	}
	if l.lendsReceiver(o) {
		local.Dependent = true
	}
	if l.carries(o) {
		// A function value that borrows: the variable holds the carrier, and an
		// owner without a name beside it holds the value (see carryInto).
		local.Dependent = true
	}
	// A literal reaches what it captures by address. The variable of a window or of a
	// function value owns nothing, and still ends with its block: a literal that runs
	// later would find the next turn's value in it, or nothing.
	local.Pinned = local.Dependent && !local.Ref && l.pins[obj]
	mates := l.takesLater(obj, []int32{}, local.Span)
	l.f.Locals = append(l.f.Locals, local)
	l.locals[obj] = int32(len(l.f.Locals) - 1)
	l.mates[l.locals[obj]] = mates
	if !l.loose {
		l.declared(l.locals[obj])
	}
	if holder := l.locals[obj]; l.calledOnce(obj) {
		at := l.oneCallOf(obj, holder)
		l.declared(at)
		l.beside[holder] = at
	}
	return mir.LocalPlace(l.locals[obj])
}

// early returns a variable that is given its value before the block it belongs to is
// reached, as the variable of a case is on the way to the case. adopt puts it in the
// innermost scope once that is open.
func (l *lowerer) early(obj int32) mir.Place {
	l.loose = true
	p := l.variable(obj)
	l.loose = false
	return p
}

func (l *lowerer) adopt(obj int32) mir.Place {
	p := l.early(obj)
	l.declared(p.Root)
	return p
}

// one returns the constant 1 of a numeric type.
func one(t types.Type) mir.Operand {
	return mir.Const(constant.MakeInt(constant.FromInt64(1)), t)
}
