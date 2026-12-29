package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// What the messages say about the types of the packages `sync` and `sync/atomic`. Programs reach
// for them with the habits of Go, where a lock stands beside what it guards.

// lockNote is what every message about a lock says of it.
const lockNote = "a lock holds what it guards, and lends it to a function that is called while the lock is held: so nothing reaches the value without the lock, and the lock is given back when the function returns, also where that panics"

// syncType returns the name of the type of package `sync` or `sync/atomic` that a type is, or that
// it leads to through `shared` or a pointer, with the package in front as in `sync.Mutex`, and the
// type without what leads to it. The name is empty for any other type.
func (c *checker) syncType(t types.Type) (string, types.Type) {
	T := &c.info.Types
	for t != types.Invalid && (T.IsShared(t) || T.Kind(t) == types.KindPointer) {
		t = T.Elem(T.Underlying(t))
	}
	if t == types.Invalid || T.Kind(t) != types.KindNamed || T.Decl(t) == 0 {
		return "", t
	}
	pkg := T.Package(t)
	if pkg < 0 || !c.isSync(pkg) {
		return "", t
	}
	path := c.info.Packages[pkg].Path
	return path[strings.LastIndex(path, "/")+1:] + "." + c.tree.Name(c.tree.Node(T.Decl(t)).A), t
}

// isSync reports whether a package is `sync` or `sync/atomic`.
func (c *checker) isSync(pkg int32) bool {
	p := c.info.Packages[pkg]
	return p.Held && (p.Path == "sync" || p.Path == "sync/atomic")
}

// isLock reports whether a name that syncType returned is that of a lock.
func isLock(name string) bool { return name == "sync.Mutex" || name == "sync.RWMutex" }

// guarded returns what a lock of the type t holds.
func (c *checker) guarded(t types.Type) types.Type {
	if args := c.info.Types.TypeArgs(t); len(args) == 1 {
		return args[0]
	}
	return types.Invalid
}

// underLock writes the use of what a lock holds with one of its methods, as in
// `hits.Lock(func(v inout map[string]int) { ... })`.
func (c *checker) underLock(lock string, method string, t types.Type) string {
	held, mode, result := "...", "inout ", ""
	if of := c.guarded(t); of != types.Invalid {
		held = c.typeName(of)
	}
	if strings.HasPrefix(method, "R") {
		mode = "" // it lends the value for reading
	}
	if strings.HasSuffix(method, "Get") {
		result = " R"
	}
	return "`" + lock + "." + method + "(func(v " + mode + held + ")" + result + " { ... })`"
}

// bareLock completes the message on `sync.Mutex` without type arguments, which is how Go writes
// it: beside what it guards.
func (c *checker) bareLock(d *diag.Diagnostic, node int32, obj int32) {
	o := c.info.Objects[obj]
	written := c.text(node)
	made := strings.TrimSuffix(written, o.Name) + "New" + o.Name
	d.Notes = append(d.Notes, lockNote)
	d.Help = []string{"write the type of what it guards in brackets, as in `" + written + "[map[string]int]`, and make one with `" + made + "(map[string]int{})`"}
	name, next, typ := c.fieldBeside(node)
	if next == "" {
		return
	}
	d.Help = []string{"where `" + name + "` guards `" + next + "`, the two are one field: `" + next + " " + written + "[" + typ + "]`, used as in `x." + next + ".Lock(func(v inout " + typ + ") { ... })`; where it guards several fields, give them a struct of their own"}
}

// fieldBeside returns the name of the field of a struct whose type is the node, and the name and the
// type of the field that is declared after it.
func (c *checker) fieldBeside(node int32) (string, string, string) {
	for _, n := range c.tree.Nodes {
		if n.Kind != syntax.NodeStructType {
			continue
		}
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			f := c.tree.Node(c.tree.ListAt(n.A, i))
			if f.Kind != syntax.NodeField || f.B != node || c.tree.ListLen(f.A) == 0 || i+1 == c.tree.ListLen(n.A) {
				continue
			}
			next := c.tree.Node(c.tree.ListAt(n.A, i+1))
			if next.Kind != syntax.NodeField || c.tree.ListLen(next.A) == 0 {
				return "", "", ""
			}
			return c.tree.Name(c.tree.ListAt(f.A, 0)), c.tree.Name(c.tree.ListAt(next.A, 0)), c.text(next.B)
		}
	}
	return "", "", ""
}

// lockAlone completes the message on `mu.Lock()`, which is given no function.
func (c *checker) lockAlone(d *diag.Diagnostic, call syntax.Node) {
	sel := c.tree.Node(c.strip(call.A))
	if sel.Kind != syntax.NodeSelector || c.tree.ListLen(call.B) != 0 {
		return
	}
	name, t := c.syncType(c.info.TypeOf[c.strip(sel.A)])
	if !isLock(name) {
		return
	}
	d.Notes = append(d.Notes, lockNote)
	d.Help = append(d.Help, "write what needs the lock as that function: "+c.underLock(c.text(sel.A), c.tree.Name(sel.B), t))
}

// notOfSync completes the message on a name that a type of these packages does not have, and
// reports whether it did. of is the node of the value, and at that of the name.
func (c *checker) notOfSync(d *diag.Diagnostic, of int32, t types.Type, name string) bool {
	T := &c.info.Types
	known, t := c.syncType(t)
	if !isLock(known) {
		return false
	}
	switch {
	case name == "Unlock" || name == "RUnlock":
		d.Primary.Text = "a lock is given back by itself"
		d.Notes = append(d.Notes, lockNote)
		d.Help = []string{"write what needs the lock as a function, and leave this call out: " + c.underLock(c.text(of), strings.Replace(name, "Unlock", "Lock", 1), t)}
		return true
	case known == "sync.Mutex" && (name == "RLock" || name == "RLockGet"):
		d.Primary.Text = "a `Mutex` has one user at a time, also for reading"
		d.Help = []string{"use `" + name[1:] + "`, or make the value a `sync.RWMutex`, with `sync.NewRWMutex`, which many goroutines may read at a time"}
		return true
	}
	held := c.guarded(t)
	if held == types.Invalid || T.LookupFrom(held, name, c.at).Kind == types.NotFound {
		return false
	}
	d.Primary.Text = "what the lock holds has this name, and is reached under the lock"
	d.Notes = append(d.Notes, lockNote)
	d.Help = []string{"use it in a function that has the lock: " + c.underLock(c.text(of), "Lock", t)}
	return true
}

// onlyUnderLock adds, to a message on a use of a lock as what it holds, how that is reached.
func (c *checker) onlyUnderLock(d *diag.Diagnostic, node int32, t types.Type) {
	if known, t := c.syncType(t); isLock(known) {
		d.Notes = append(d.Notes, lockNote)
		d.Help = []string{"use what the lock holds in a function that has the lock: " + c.underLock(c.text(node), "Lock", t)}
	}
}

// allTypes is for a message that says itself which types are meant.
func allTypes(_ types.Type) bool { return true }

// readAtomic adds, to a message on an operator or a function that wants a number or a flag, how an
// atomic one is read, and reports whether node is one. One that C has at any address is read by a method as well.
// takes says what such a value has to be.
func (c *checker) readAtomic(d *diag.Diagnostic, node int32, t types.Type, takes func(value types.Type) bool) bool {
	if c.readPacked(d, node, t, takes) {
		return true
	}
	known, _ := c.syncType(t)
	if !strings.HasPrefix(known, "atomic.") {
		return false
	}
	end := c.span(node).End
	d.Notes = append(d.Notes, "an `"+known+"` is read and changed by its methods, each of which is one step that other goroutines see done or not begun")
	d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: ".Load()", Text: "read it"}}
	return true
}

// changedByMethods reports a change of an atomic variable by an operator or an assignment, and
// says whether t is of such a type.
func (c *checker) changedByMethods(node int32, t types.Type, action string) bool {
	known, _ := c.syncType(t)
	if !strings.HasPrefix(known, "atomic.") {
		return false
	}
	text := c.text(node)
	help := []string{"`" + text + ".Store(v)` gives it another value, and `" + text + ".Swap(v)` says what it was before"}
	if by := c.addedTo(node, strings.HasPrefix(known, "atomic.U")); by != "" {
		help = []string{"write `" + text + ".Add(" + by + ")`, which changes it in one step, and returns the sum"}
	} else if known != "atomic.Bool" {
		help = append(help, "a new value that depends on the old one is worked out from `x := "+text+".Load()`, and stored by `"+text+".CompareAndSwap(x, y)`, which says whether it still held `x`")
	}
	c.report(diag.Diagnostic{
		Code:    diag.WrongType,
		Message: action + ", but an `" + known + "` is changed by its methods only",
		Primary: diag.Label{Span: c.span(node), Text: "this is an `" + known + "`"},
		Notes:   []string{"other goroutines may read and change the value at the same time: each of its methods is one step, which they see done or not begun, and no operator is"},
		Help:    help,
	})
	return true
}

// addedTo returns what a statement adds to the variable at node, as in `n += 2` and `n--`, or
// nothing where it does something else. A step down has no such form where the type has no sign.
func (c *checker) addedTo(node int32, unsigned bool) string {
	node = c.strip(node)
	for _, n := range c.tree.Nodes {
		switch {
		case n.Kind == syntax.NodeIncDec && c.strip(n.A) == node && n.Op == syntax.Inc:
			return "1"
		case n.Kind == syntax.NodeIncDec && c.strip(n.A) == node && !unsigned:
			return "-1"
		case n.Kind == syntax.NodeAssign && c.tree.ListLen(n.A) == 1 && c.strip(c.tree.ListAt(n.A, 0)) == node:
			by := c.text(c.tree.ListAt(n.B, 0))
			if n.Op == syntax.AddAssign {
				return by
			}
			if n.Op == syntax.SubAssign && !unsigned {
				return "-(" + by + ")"
			}
		}
	}
	return ""
}

// yieldsNothing completes the message on a call of `Lock` whose result is used, or whose function
// returns one: `LockGet` returns what its function returns.
func (c *checker) yieldsNothing(d *diag.Diagnostic, call syntax.Node) {
	sel := c.tree.Node(c.strip(call.A))
	if call.Kind != syntax.NodeCall || sel.Kind != syntax.NodeSelector || c.tree.ListLen(call.B) != 1 {
		return
	}
	known, _ := c.syncType(c.info.TypeOf[c.strip(sel.A)])
	name := c.tree.Name(sel.B)
	lit := c.info.TypeOf[c.strip(c.tree.ListAt(call.B, 0))]
	if T := &c.info.Types; !isLock(known) || name != "Lock" && name != "RLock" || lit == types.Invalid || T.Under(lit) != types.KindFunc || T.Count(T.Results(T.Underlying(lit))) == 0 {
		return
	}
	end := c.span(sel.B).End
	d.Help = []string{}
	d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "Get", Text: "`" + name + "Get` returns what its function returns"}}
}

// givenToSync completes the message on a function literal of the wrong type, for the parameter
// that is declared at the node decl, where that is one of a method of a lock. It returns true where
// nothing else is to be said.
func (c *checker) givenToSync(d *diag.Diagnostic, node int32, target types.Type, decl int32) bool {
	T := &c.info.Types
	if known, _ := c.syncType(target); strings.HasPrefix(known, "atomic.") && T.IsUntyped(c.info.TypeOf[node]) {
		starts := "starts at 0"
		if known == "atomic.Bool" {
			starts = "starts as `false`"
		}
		d.Help = append(d.Help, "an `"+known+"` "+starts+", and its method `Store` gives it another value: `"+c.storedIn(decl)+".Store("+c.text(node)+")`")
		return false
	}
	if known, _ := c.syncType(c.info.TypeOf[c.strip(node)]); known != "" {
		c.lentToAll(d, target, decl)
		return false
	}
	lit := c.info.TypeOf[c.strip(node)]
	p := c.parameterOf(decl)
	if g := c.tree.Node(c.strip(node)); p != 0 && (g.Kind == syntax.NodeGoValue || g.Kind == syntax.NodeCall) && c.isSync(c.info.Funcs[c.info.Objects[p].Func].Pkg) && c.info.Funcs[c.info.Objects[p].Func].Name == "Go" {
		// `wg.Go(go load(url))`, or `wg.Go(load(url))`: the method starts the goroutine.
		does, yields := c.text(node), lit
		if g.Kind == syntax.NodeGoValue {
			does, yields = c.text(g.A), T.Elem(T.Underlying(lit))
		}
		if T.Under(yields) == types.KindResult {
			does += " or { ... }"
		}
		d.Notes = append(d.Notes, "`Go` starts a goroutine itself, and is given the function that this one runs")
		d.Help = append(d.Help, "give it a function literal that makes the call: `func() { "+does+" }`")
		return true
	}
	if p == 0 || !c.isSync(c.info.Funcs[c.info.Objects[p].Func].Pkg) || lit == types.Invalid || T.Under(lit) != types.KindFunc {
		return false
	}
	name := c.info.Funcs[c.info.Objects[p].Func].Name
	if (name == "Lock" || name == "RLock") && T.Count(T.Results(T.Underlying(lit))) > 0 {
		d.Help = append(d.Help, "`"+name+"Get` returns what its function returns: `"+name+"` takes a function without a result")
	}
	return false
}

// storedIn returns the name of what is declared at the node decl, or `x` for something without one.
func (c *checker) storedIn(decl int32) string {
	if decl == 0 || c.tree.Node(decl).Kind != syntax.NodeIdent {
		return "x"
	}
	return c.tree.Name(decl)
}

// lentToAll says, for a parameter whose type is a pointer to a type of these packages, as Go
// declares it, how comeback does: d is the message on what the parameter was given.
func (c *checker) lentToAll(d *diag.Diagnostic, t types.Type, decl int32) {
	T := &c.info.Types
	if decl == 0 || t == types.Invalid || T.Kind(t) != types.KindPointer {
		return
	}
	if known, of := c.syncType(t); known != "" {
		d.Fixes = []diag.Fix{}
		d.Help = append(d.Help, "declare the parameter `"+c.text(decl)+" "+c.typeName(of)+"`, and give it the value without an `&`: a parameter borrows what it is given, and the methods of a `"+known+"` need no more than that")
	}
}

// parameterOf returns the parameter of a function whose name is the node decl, or 0.
func (c *checker) parameterOf(decl int32) int32 {
	for i, o := range c.info.Objects {
		if decl != 0 && o.Ident == decl && o.Param && o.Func >= 0 {
			return int32(i)
		}
	}
	return 0
}

// startedBy reports whether a function that is given for the parameter param is run by a goroutine
// of its own, as with `go`: it is the one of the method `Go` of a `sync.WaitGroup`.
func (c *checker) startedBy(param int32) bool {
	if param == 0 || c.info.Objects[param].Func < 0 {
		return false
	}
	f := c.info.Funcs[c.info.Objects[param].Func]
	return f.Method && f.Name == "Go" && c.isSync(f.Pkg)
}

// modeWritten offers the mode that a parameter of a function literal is missing: parameter i of
// its type a, which the type b that is asked for passes by `inout`.
func (c *checker) modeWritten(d *diag.Diagnostic, node int32, a types.Type, b types.Type, i int) bool {
	T := &c.info.Types
	lit := c.tree.Node(c.strip(node))
	if lit.Kind != syntax.NodeFuncLit || i < 0 || T.ParamMode(a, i) != types.ModeDefault || T.ParamMode(b, i) != types.ModeInout {
		return false
	}
	sig := c.tree.Node(lit.B)
	for g, at := 0, 0; g < c.tree.ListLen(sig.A); g++ {
		p := c.tree.Node(c.tree.ListAt(sig.A, g))
		names := c.tree.ListLen(p.A)
		if names == 1 && at == i {
			mode := "inout "
			if T.ParamWhole(b, i) {
				mode = "inout var "
			}
			start := c.span(p.B).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: mode, Text: "declare the parameter `" + strings.TrimSpace(mode) + "`, as the type asks"}}
			return true
		}
		at += max(names, 1)
	}
	return false
}

// lockedItself adds, to the message on a change of a package variable while the program runs,
// the types of `sync` whose values many goroutines change, where the program uses that package.
func (c *checker) lockedItself(d *diag.Diagnostic, o Object) {
	T := &c.info.Types
	uses := false
	for i := range c.info.Packages {
		uses = uses || c.isSync(int32(i))
	}
	if !uses || o.Type == types.Invalid {
		return
	}
	is := c.typeName(o.Type)
	if c.fn >= 0 && c.inOnce(c.fn) {
		d.Help = []string{"a `sync.Lazy` holds a value that is made when it is asked for the first time: write `var " + o.Name + " = sync.NewLazy(func() " + is + " { ... })`, and read it with `" + o.Name + ".Get()`"}
		return
	}
	help := "for a value that goroutines change while the program runs, let the variable lock itself: `var " + o.Name + " = sync.NewMutex(...)`, changed with `" + o.Name + ".Lock(func(v inout " + is + ") { ... })`"
	if T.IsInteger(o.Type) || T.IsBoolean(o.Type) {
		kind := "Int64"
		if T.IsBoolean(o.Type) {
			kind = "Bool"
		}
		help = "for a value that goroutines change while the program runs, declare it `var " + o.Name + " atomic." + kind + "`, a type of the package `sync/atomic` whose methods change it in one step"
	}
	d.Help = append(d.Help, help)
}

// sharedByCalls reports a function literal that changes what it captured where it is given for a
// parameter of the type `sync.Turn`, and says whether it was that.
func (c *checker) sharedByCalls(x operand, target types.Type, decl int32) bool {
	if known, _ := c.syncType(target); known != "sync.Turn" {
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`sync.Each` calls its function on several goroutines at once, and this one changes what it captured",
		Primary: diag.Label{Span: c.span(x.node), Text: "several goroutines call this at once"},
		Related: c.firstChange(c.bare(x.node)),
		Notes:   []string{"two goroutines that change one variable at once may lose what one of them wrote, so the function that `sync.Each` calls changes nothing but the element that it is lent"},
		Help: []string{
			"count in a value that changes in one step: `n := atomic.Int64{}`, then `n.Add(1)` in the function and `n.Load()` after the loop",
			"or let each call write a result into its own element, and put the results together afterwards",
		},
	}
	for _, f := range c.info.Funcs {
		if f.Lit && f.Decl == c.bare(x.node) && f.MutatesAt != 0 && f.MutatesHow == changeByOne {
			d.Message = "`sync.Each` calls its function on several goroutines at once, and this one uses a value that one goroutine at a time may reach"
			d.Notes = []string{"the methods of a type with the marker `" + c.markerName() + "` may write where they only read their receiver, and take no lock, so the function that `sync.Each` calls uses no such value"}
			d.Help = []string{
				"read what the function needs before the call, into a variable of its own: a number or a string may be read by several goroutines at once",
				"or let a lock hold the value, which lends it to one goroutine at a time: `sync.NewMutex(...)`",
			}
			break
		}
		if !f.Lit || f.Decl != c.bare(x.node) || f.MutatesAt == 0 || f.MutatesHow != changeCall && f.MutatesHow != changePass {
			continue
		}
		// What it calls may have been declared without the word: a parameter that is only called
		// takes a function that changes what it captured as well.
		o := c.info.Objects[f.MutatesWhat]
		d.Message = "`sync.Each` calls its function on several goroutines at once, and this one calls a function that may change what it captured"
		if T := &c.info.Types; T.Under(o.Type) == types.KindFunc {
			d.Notes = append(d.Notes, "a parameter whose type is written `func(...)` is lent to be called, and takes a function that changes what it captured as well")
			d.Help = []string{"give the type a name, as in `type Step func(...)`, and declare `" + o.Name + " Step`: a type with a name that is declared without `mutating` promises that a call changes nothing"}
		}
	}
	c.report(d)
	return true
}

// lentByLock returns the method of a lock that a function literal is given to, and nothing for
// another function. `Lock` lends the variable whole, so that a parameter of the literal may be
// declared `inout var`; `RLock` lends it for reading.
func (c *checker) lentByLock(fi int32) string {
	f := c.info.Funcs[fi]
	if !f.Lit || f.Decl == 0 {
		return ""
	}
	for _, n := range c.tree.Nodes {
		if n.Kind != syntax.NodeCall || c.tree.ListLen(n.B) == 0 || c.strip(c.tree.ListAt(n.B, 0)) != f.Decl {
			continue
		}
		if sel := c.tree.Node(c.strip(n.A)); sel.Kind == syntax.NodeSelector {
			if known, _ := c.syncType(c.info.TypeOf[c.strip(sel.A)]); isLock(known) {
				return c.tree.Name(sel.B)
			}
		}
	}
	return ""
}

// readsUnderLock returns the method of a lock that lends its value for reading and declares the
// parameter whose name is the node decl, or nothing.
func (c *checker) readsUnderLock(decl int32) string {
	p := c.parameterOf(decl)
	if p == 0 {
		return ""
	}
	f := c.info.Funcs[c.info.Objects[p].Func]
	if !c.isSync(f.Pkg) || f.Name != "RLock" && f.Name != "RLockGet" {
		return ""
	}
	return f.Name
}

// inOnce reports whether a function literal is given to the method `Do` of a `sync.Once`.
func (c *checker) inOnce(fi int32) bool {
	f := c.info.Funcs[fi]
	for _, n := range c.tree.Nodes {
		if !f.Lit || f.Decl == 0 || n.Kind != syntax.NodeCall || c.tree.ListLen(n.B) != 1 || c.strip(c.tree.ListAt(n.B, 0)) != f.Decl {
			continue
		}
		if sel := c.tree.Node(c.strip(n.A)); sel.Kind == syntax.NodeSelector {
			known, _ := c.syncType(c.info.TypeOf[c.strip(sel.A)])
			return known == "sync.Once" && c.tree.Name(sel.B) == "Do"
		}
	}
	return false
}

// kindsOfAtomics are the ends of the names of Go's atomic functions.
var kindsOfAtomics = []string{"Int32", "Int64", "Uint32", "Uint64"}

// notInSync completes the message on a name of Go's packages `sync` and `sync/atomic` that the
// package does not have, and reports whether it did.
func (c *checker) notInSync(d *diag.Diagnostic, path string, name string) bool {
	say := func(note string, help string) bool {
		d.Primary.Text = "Go has this name, and comeback does not"
		d.Notes, d.Help = append(d.Notes, note), []string{help}
		return true
	}
	if path == "sync" {
		switch name {
		case "Map":
			return say("a map is shared behind a lock, as any other value is", "for a map that many goroutines read, make a `sync.RWMutex` with `sync.NewRWMutex(map[string]int{})`, with the types of the keys and the values")
		case "Cond", "NewCond":
			return say("a goroutine that waits for something to happen receives from a channel", "send on a channel, or close it, where Go calls `Signal` or `Broadcast`")
		case "Pool":
			return say("a pool spares a garbage collector work, and comeback has none: what a value owns is freed when its owner ends", "make the value where it is used, or keep it in a variable that outlives the loop")
		case "OnceFunc", "OnceValue", "OnceValues":
			return say("a `sync.Lazy` holds a value that is made when it is asked for the first time", "write `v := sync.NewLazy(f)`, and `v.Get()` where the value is read")
		case "Locker":
			return say("a lock lends what it guards to a function, so a function is given that and not the lock", "take what the lock holds as an `inout` parameter, and call the function under the lock")
		}
		return false
	}
	switch name {
	case "Value", "Pointer":
		return say("a value that goroutines exchange as a whole lies behind a lock", "make a `sync.RWMutex` with `sync.NewRWMutex(v)`: many goroutines read it at a time, and `Lock` puts another value there")
	}
	for _, does := range []string{"Add", "And", "CompareAndSwap", "Load", "Or", "Store", "Swap"} {
		for _, kind := range kindsOfAtomics {
			if name == does+kind {
				return say("what goroutines change at once is declared so, and is then never read or written in another way", "declare the variable as an `atomic."+kind+"`, and call the method `"+does+"` on it")
			}
		}
	}
	return false
}
