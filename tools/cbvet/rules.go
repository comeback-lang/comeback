package main

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"
)

// Finding is one violation of a Convertible Go rule.
type Finding struct {
	Pos     token.Position
	Rule    string
	Message string
}

// Config describes the package being analyzed.
type Config struct {
	ModulePath  string // import path prefix of the module's own packages
	HostPackage bool   // the one package that may import os, os/exec and runtime
}

// allowedImports are the standard library packages any compiler package may use: the
// packages comeback ports from Go, plus fmt. Everything the compiler needs from the
// operating system goes through internal/host instead.
var allowedImports = map[string]bool{
	"bufio": true, "bytes": true, "errors": true, "fmt": true, "io": true, "maps": true,
	"math": true, "path": true, "path/filepath": true, "slices": true, "sort": true,
	"strconv": true, "strings": true, "unicode": true, "unicode/utf8": true,
}

// hostImports are allowed in internal/host only.
var hostImports = map[string]bool{"os": true, "os/exec": true, "os/signal": true, "runtime": true, "runtime/debug": true, "syscall": true, "time": true}

// embedImport holds the text of files in a program, as the comeback of the standard
// library will. Only the packages in carried import it: each is source in comeback that
// cb carries, or, in `lldb`, what it gives a debugger.
const embedImport = "embed"

var carried = map[string]bool{"runtime": true, "iter": true, "arena": true, "c": true, "sync": true, "sync/atomic": true, "lldb": true}

// forbiddenImports get a message of their own, because the reason is not the allowlist.
var forbiddenImports = map[string]string{
	"unsafe":      "unsafe is not Convertible Go",
	"reflect":     "reflect is not Convertible Go",
	"C":           "cgo is not Convertible Go",
	"sync":        "the compiler is single threaded: sync is not allowed",
	"sync/atomic": "the compiler is single threaded: sync/atomic is not allowed",
}

var errorType = types.Universe.Lookup("error").Type()

// Analyze checks one type checked package against every rule.
func Analyze(fset *token.FileSet, files []*ast.File, pkg *types.Package, info *types.Info, cfg Config) []Finding {
	c := &checker{fset: fset, path: pkg.Path(), pkg: pkg, info: info, cfg: cfg, blessed: map[*ast.CallExpr]bool{}}
	for _, file := range files {
		c.checkComments(file)
		c.checkPackageVars(file)
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				c.stack = c.stack[:len(c.stack)-1]
				return false
			}
			c.visit(n)
			c.stack = append(c.stack, n)
			return true
		})
	}
	return c.findings
}

// CheckImports applies the import rule alone. It is for files that cannot be type checked
// here: those that use cgo, and those that build constraints exclude on this platform. The
// package is known by its import path alone.
func CheckImports(fset *token.FileSet, file *ast.File, path string, cfg Config) []Finding {
	c := &checker{fset: fset, path: path, cfg: cfg}
	for _, spec := range file.Imports {
		c.checkImport(spec)
	}
	return c.findings
}

type checker struct {
	fset     *token.FileSet
	path     string // the import path of the package
	pkg      *types.Package
	info     *types.Info
	cfg      Config
	findings []Finding
	stack    []ast.Node             // ancestors of the node being visited, outermost first
	blessed  map[*ast.CallExpr]bool // append calls already seen in the form x = append(x, ...)
}

func (c *checker) report(pos token.Pos, rule, message string) {
	c.findings = append(c.findings, Finding{Pos: c.fset.Position(pos), Rule: rule, Message: message})
}

// ancestor returns the i-th enclosing node of the one being visited, 0 being the parent.
// Parentheses are skipped: they never change what an expression means here.
func (c *checker) ancestor(i int) ast.Node {
	for k := len(c.stack) - 1; k >= 0; k-- {
		if _, paren := c.stack[k].(*ast.ParenExpr); paren {
			continue
		}
		if i == 0 {
			return c.stack[k]
		}
		i--
	}
	return nil
}

// enclosingSignature returns the signature of the innermost function around the node being
// visited, or nil at package level.
func (c *checker) enclosingSignature() *types.Signature {
	for k := len(c.stack) - 1; k >= 0; k-- {
		switch fn := c.stack[k].(type) {
		case *ast.FuncLit:
			sig, _ := c.info.TypeOf(fn).(*types.Signature)
			return sig
		case *ast.FuncDecl:
			if obj := c.info.Defs[fn.Name]; obj != nil {
				sig, _ := obj.Type().(*types.Signature)
				return sig
			}
			return nil
		}
	}
	return nil
}

func (c *checker) visit(n ast.Node) {
	switch n := n.(type) {
	case *ast.ImportSpec:
		c.checkImport(n)
	case *ast.GoStmt:
		c.report(n.Pos(), "CG02", "go statement: the compiler is single threaded")
	case *ast.SelectStmt:
		c.report(n.Pos(), "CG02", "select statement: the compiler uses no channels")
	case *ast.SendStmt:
		c.report(n.Pos(), "CG02", "channel send: the compiler uses no channels")
	case *ast.ChanType:
		c.report(n.Pos(), "CG02", "channel type: the compiler uses no channels")
	case *ast.UnaryExpr:
		switch n.Op {
		case token.ARROW:
			c.report(n.Pos(), "CG02", "channel receive: the compiler uses no channels")
		case token.AND:
			c.checkMutation(n.X, "has its address taken")
		}
	case *ast.TypeSpec:
		if _, star := ast.Unparen(n.Type).(*ast.StarExpr); star {
			c.report(n.Type.Pos(), "CG03", "type "+n.Name.Name+" is declared as a pointer type")
		}
	case *ast.StructType:
		c.checkStruct(n)
	case *ast.ArrayType:
		if c.isPointer(n.Elt) {
			c.report(n.Elt.Pos(), "CG03", "slice or array of pointers: use values or integer indices")
		}
	case *ast.MapType:
		if c.isPointer(n.Key) {
			c.report(n.Key.Pos(), "CG03", "map with pointer keys: use values or integer indices")
		}
		if c.isPointer(n.Value) {
			c.report(n.Value.Pos(), "CG03", "map with pointer values: use values or integer indices")
		}
	case *ast.FuncType:
		c.checkErrorResults(n)
	case *ast.FuncDecl:
		if n.Recv == nil && n.Name.Name == "init" {
			c.report(n.Pos(), "CG12", "init function: initialize explicitly from main")
		}
	case *ast.FuncLit:
		c.checkFuncLit(n)
	case *ast.AssignStmt:
		c.checkAssign(n)
	case *ast.IncDecStmt:
		c.checkMutation(n.X, "is modified")
	case *ast.RangeStmt:
		c.checkRange(n)
	case *ast.CallExpr:
		c.checkCall(n)
	case *ast.ReturnStmt:
		c.checkReturn(n)
	case *ast.CompositeLit:
		for _, elt := range n.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				elt = kv.Value
			}
			if c.isSliceOfSlice(elt) {
				c.report(elt.Pos(), "CG06", "slice expression stored in a composite literal")
			}
			if c.isLocalFuncVar(elt) {
				c.report(elt.Pos(), "CG11", "function value stored in a composite literal")
			}
		}
	case *ast.BranchStmt:
		if n.Tok == token.GOTO {
			c.report(n.Pos(), "CG12", "goto is not Convertible Go")
		}
	case *ast.Ident:
		c.checkIdent(n)
	}
}

// ---- CG01

func (c *checker) checkImport(spec *ast.ImportSpec) {
	path, err := strconv.Unquote(spec.Path.Value)
	if err != nil {
		return
	}
	if reason, bad := forbiddenImports[path]; bad {
		c.report(spec.Pos(), "CG01", "import "+strconv.Quote(path)+": "+reason)
		return
	}
	if allowedImports[path] {
		return
	}
	if path == c.cfg.ModulePath || strings.HasPrefix(path, c.cfg.ModulePath+"/") {
		return
	}
	if rest, inside := strings.CutPrefix(c.path, c.cfg.ModulePath+"/"); path == embedImport && inside && carried[rest] {
		return
	}
	if hostImports[path] {
		if !c.cfg.HostPackage {
			c.report(spec.Pos(), "CG01", "import "+strconv.Quote(path)+": only internal/host may use it")
		}
		return
	}
	c.report(spec.Pos(), "CG01", "import "+strconv.Quote(path)+": not in the Convertible Go allowlist")
}

// ---- CG03, CG07

// isPointer reports whether a type expression denotes a pointer type. Named types are not
// looked into: a named type is checked where it is declared.
func (c *checker) isPointer(expr ast.Expr) bool {
	t := c.info.TypeOf(expr)
	if t == nil {
		return false
	}
	_, ok := types.Unalias(t).(*types.Pointer)
	return ok
}

func (c *checker) checkStruct(st *ast.StructType) {
	for _, field := range st.Fields.List {
		if len(field.Names) == 0 {
			c.report(field.Pos(), "CG07", "embedded field: name the field and forward explicitly")
		}
		if c.isPointer(field.Type) {
			c.report(field.Type.Pos(), "CG03", "pointer in a struct field: use a value or an integer index")
		}
	}
}

func (c *checker) checkPackageVars(file *ast.File) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				obj := c.info.Defs[name]
				if obj == nil {
					continue
				}
				if _, ptr := types.Unalias(obj.Type()).(*types.Pointer); ptr {
					c.report(name.Pos(), "CG03", "package variable "+name.Name+" is a pointer")
				}
			}
		}
	}
}

// ---- CG04

// packageVar returns the package level variable an expression is rooted in, if any:
// v, v.f, v[i], pkg.V and so on.
func (c *checker) packageVar(expr ast.Expr) *types.Var {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.SliceExpr:
			expr = e.X
		case *ast.StarExpr:
			expr = e.X
		case *ast.SelectorExpr:
			if id, ok := e.X.(*ast.Ident); ok {
				if _, isPkg := c.info.Uses[id].(*types.PkgName); isPkg {
					return asPackageVar(c.info.Uses[e.Sel])
				}
			}
			expr = e.X
		case *ast.Ident:
			return asPackageVar(c.info.Uses[e])
		default:
			return nil
		}
	}
}

func asPackageVar(obj types.Object) *types.Var {
	v, ok := obj.(*types.Var)
	if !ok || v.IsField() || v.Pkg() == nil || v.Parent() != v.Pkg().Scope() {
		return nil
	}
	return v
}

func (c *checker) checkMutation(expr ast.Expr, what string) {
	if v := c.packageVar(expr); v != nil {
		c.report(expr.Pos(), "CG04", "package variable "+v.Name()+" "+what+" after its declaration")
	}
}

// ---- CG05, CG06, assignments

func (c *checker) isBuiltin(fun ast.Expr, name string) bool {
	id, ok := ast.Unparen(fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := c.info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}

// isSliceOfSlice reports whether an expression is a slice expression over a slice or an
// array. Slicing a string is not included: a substring is an ordinary string in comeback.
func (c *checker) isSliceOfSlice(expr ast.Expr) bool {
	se, ok := ast.Unparen(expr).(*ast.SliceExpr)
	if !ok {
		return false
	}
	t := c.info.TypeOf(se.X)
	if t == nil {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Slice, *types.Array:
		return true
	case *types.Pointer:
		_, isArray := u.Elem().Underlying().(*types.Array)
		return isArray
	}
	return false
}

func sameExpr(a, b ast.Expr) bool {
	return types.ExprString(ast.Unparen(a)) == types.ExprString(ast.Unparen(b))
}

func (c *checker) checkAssign(n *ast.AssignStmt) {
	if n.Tok != token.DEFINE {
		for _, lhs := range n.Lhs {
			c.checkMutation(lhs, "is assigned")
		}
	}
	if len(n.Lhs) != len(n.Rhs) {
		return
	}
	for i, rhs := range n.Rhs {
		lhs := n.Lhs[i]
		if call, ok := ast.Unparen(rhs).(*ast.CallExpr); ok && c.isBuiltin(call.Fun, "append") {
			if n.Tok == token.ASSIGN && len(call.Args) > 0 && sameExpr(lhs, call.Args[0]) {
				c.blessed[call] = true
			}
		}
		if c.isLocalFuncVar(rhs) && !c.isLocalIdent(lhs) {
			c.report(rhs.Pos(), "CG11", "function value stored outside a local variable")
		}
		if !c.isSliceOfSlice(rhs) {
			continue
		}
		se := ast.Unparen(rhs).(*ast.SliceExpr)
		switch {
		case sameExpr(lhs, se.X):
			c.report(rhs.Pos(), "CG06", "reslicing in place: keep the slice and move an index cursor")
		case !c.isLocalIdent(lhs):
			c.report(rhs.Pos(), "CG06", "slice expression stored outside a local variable")
		}
	}
}

// isLocalIdent reports whether an assignment target is a plain local variable.
func (c *checker) isLocalIdent(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	if id.Name == "_" {
		return true
	}
	obj := c.info.Defs[id]
	if obj == nil {
		obj = c.info.Uses[id]
	}
	v, ok := obj.(*types.Var)
	return ok && asPackageVar(v) == nil
}

// ---- CG14 and range targets

func (c *checker) checkRange(n *ast.RangeStmt) {
	if n.Tok == token.ASSIGN {
		if n.Key != nil {
			c.checkMutation(n.Key, "is assigned")
		}
		if n.Value != nil {
			c.checkMutation(n.Value, "is assigned")
		}
	}
	t := c.info.TypeOf(n.X)
	if t == nil {
		return
	}
	if _, isMap := t.Underlying().(*types.Map); !isMap {
		return
	}
	if keys := c.collectedKeys(n); keys != nil {
		if !c.sortedNext(n, keys) {
			c.report(n.Pos(), "CG14", "keys collected from a map must be sorted by the next statement")
		}
		return
	}
	if !c.orderIndependent(n) {
		c.report(n.Pos(), "CG14", "range over a map: the result must not depend on the order; collect and sort the keys, or keep the loop to integer counting, constant flags, writes under the loop key and constant returns")
	}
}

// A loop over a map is order independent when running its iterations in any order leaves
// the same state behind. The check below accepts only loops built from statements for which
// that is evident, and rejects everything else:
//
//   - integer accumulation: x += e, x++, counts[e]++ and the like (not floats or strings,
//     whose sums depend on the order)
//   - a write or delete under the loop key: dst[k] = e, delete(dst, k)
//   - assigning one constant to a variable: found = true
//   - if, continue, and declarations of variables local to one iteration
//   - break, or a return of constants, provided the loop accumulates and writes nothing,
//     every way out of it is the same (the same flags set, the same statement), and no flag
//     is set anywhere else
//
// On top of that, no expression may call anything but a few pure functions, and none may
// read a variable the loop writes, since its value would depend on how far the loop has got.
type mapLoop struct {
	c       *checker
	key     types.Object          // the loop's key variable, nil if it has none
	locals  map[types.Object]bool // variables that live for one iteration
	written map[types.Object]bool // variables from outside that the loop writes
	kinds   map[string]int        // how each written place is written
	consts  map[string]string     // the constant assigned to each flag
	reads   []ast.Expr            // every expression the loop evaluates
	flagAt  map[ast.Stmt]string   // statements that set a flag, with what they set
	exitAt  map[ast.Stmt]string   // break and return statements, with what they return
	flags   int                   // how many statements set a flag
	covered int                   // how many of them sit right before a way out
	exit    string                // what every way out does
	exits   bool
}

// The ways a loop may write a place. One place must be written in one way only.
const (
	writeConst = 1 << iota
	writeFold
	writeKeyed
)

func (c *checker) orderIndependent(n *ast.RangeStmt) bool {
	l := &mapLoop{
		c: c, locals: map[types.Object]bool{}, written: map[types.Object]bool{},
		kinds: map[string]int{}, consts: map[string]string{},
		flagAt: map[ast.Stmt]string{}, exitAt: map[ast.Stmt]string{},
	}
	for _, e := range []ast.Expr{n.Key, n.Value} {
		if e == nil {
			continue
		}
		id, ok := e.(*ast.Ident)
		if !ok || n.Tok != token.DEFINE {
			return false // the loop variables outlive the loop and keep its last entry
		}
		if obj := c.info.Defs[id]; obj != nil {
			l.locals[obj] = true
		}
	}
	if id, ok := n.Key.(*ast.Ident); ok {
		l.key = c.info.Defs[id]
	}
	if !l.block(n.Body.List) {
		return false
	}
	folds := false
	for _, kind := range l.kinds {
		if kind != writeConst && kind != writeFold && kind != writeKeyed {
			return false // one place written in two ways
		}
		folds = folds || kind != writeConst
	}
	if l.exits && (folds || l.covered != l.flags) {
		return false // leaving early would keep a partial result
	}
	for _, e := range l.reads {
		if !l.pure(e) {
			return false
		}
	}
	return true
}

func (l *mapLoop) block(list []ast.Stmt) bool {
	for _, s := range list {
		if !l.stmt(s) {
			return false
		}
	}
	if len(list) == 0 {
		return true
	}
	how, leaves := l.exitAt[list[len(list)-1]]
	if !leaves {
		return true
	}
	// A way out of the loop: the flags this block sets, then how it leaves.
	var set []string
	for _, s := range list {
		if flag, ok := l.flagAt[s]; ok {
			set = append(set, flag)
			l.covered++
		}
	}
	sort.Strings(set)
	exit := strings.Join(set, "; ") + " | " + how
	if l.exits && exit != l.exit {
		return false // two ways out that leave different results
	}
	l.exits, l.exit = true, exit
	return true
}

func (l *mapLoop) stmt(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.BlockStmt:
		return l.block(s.List)
	case *ast.IfStmt:
		if s.Init != nil && !l.stmt(s.Init) {
			return false
		}
		l.reads = append(l.reads, s.Cond)
		if !l.block(s.Body.List) {
			return false
		}
		return s.Else == nil || l.stmt(s.Else)
	case *ast.BranchStmt:
		if s.Label != nil {
			return false
		}
		if s.Tok == token.BREAK {
			l.exitAt[s] = "break"
		}
		return s.Tok == token.BREAK || s.Tok == token.CONTINUE
	case *ast.ReturnStmt:
		sig := "return"
		for _, r := range s.Results {
			switch tv := l.c.info.Types[r]; {
			case tv.Value != nil:
				sig += " " + tv.Value.ExactString()
			case l.c.isNil(r):
				sig += " nil"
			default:
				return false
			}
		}
		l.exitAt[s] = sig
		return true
	case *ast.DeclStmt:
		gen, ok := s.Decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			return ok
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for _, name := range vs.Names {
				if obj := l.c.info.Defs[name]; obj != nil {
					l.locals[obj] = true
				}
			}
			l.reads = append(l.reads, vs.Values...)
		}
		return true
	case *ast.IncDecStmt:
		return l.accumulate(s.X)
	case *ast.AssignStmt:
		return l.assign(s)
	case *ast.ExprStmt:
		call, ok := s.X.(*ast.CallExpr)
		if !ok || !l.c.isBuiltin(call.Fun, "delete") || len(call.Args) != 2 || !l.isKey(call.Args[1]) {
			return false
		}
		return l.write(call.Args[0], types.ExprString(call.Args[0]), writeKeyed)
	}
	return false
}

func (l *mapLoop) assign(s *ast.AssignStmt) bool {
	switch s.Tok {
	case token.DEFINE:
		for _, lhs := range s.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok {
				return false
			}
			if obj := l.c.info.Defs[id]; obj != nil {
				l.locals[obj] = true
			} else if id.Name != "_" && !l.locals[l.c.info.Uses[id]] {
				return false // := that reuses a variable from outside the loop
			}
		}
		l.reads = append(l.reads, s.Rhs...)
		return true
	case token.ASSIGN:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			return false
		}
		lhs, rhs := ast.Unparen(s.Lhs[0]), s.Rhs[0]
		l.reads = append(l.reads, rhs)
		if l.isLocal(lhs) {
			return true
		}
		if ix, ok := lhs.(*ast.IndexExpr); ok {
			if !isMap(l.c.info.TypeOf(ix.X)) || !l.isKey(ix.Index) {
				return false
			}
			return l.write(ix.X, types.ExprString(ix.X), writeKeyed)
		}
		tv := l.c.info.Types[rhs]
		if tv.Value == nil {
			return false
		}
		name := types.ExprString(lhs)
		if old, seen := l.consts[name]; seen && old != tv.Value.ExactString() {
			return false
		}
		l.consts[name] = tv.Value.ExactString()
		l.flagAt[s] = name + " = " + tv.Value.ExactString()
		l.flags++
		return l.write(lhs, name, writeConst)
	case token.ADD_ASSIGN, token.SUB_ASSIGN, token.MUL_ASSIGN, token.AND_ASSIGN, token.OR_ASSIGN, token.XOR_ASSIGN:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			return false
		}
		l.reads = append(l.reads, s.Rhs[0])
		return l.accumulate(s.Lhs[0])
	}
	return false
}

// accumulate handles x++ and x += e, which commute only for integers.
func (l *mapLoop) accumulate(x ast.Expr) bool {
	x = ast.Unparen(x)
	basic, ok := l.c.info.TypeOf(x).Underlying().(*types.Basic)
	if !ok || basic.Info()&types.IsInteger == 0 {
		return false
	}
	if l.isLocal(x) {
		return true
	}
	if ix, ok := x.(*ast.IndexExpr); ok {
		if !isMap(l.c.info.TypeOf(ix.X)) {
			return false
		}
		l.reads = append(l.reads, ix.Index)
		return l.write(ix.X, types.ExprString(ix.X), writeFold)
	}
	return l.write(x, types.ExprString(x), writeFold)
}

// write records that the loop writes a place: a variable, or a chain of fields from one.
func (l *mapLoop) write(place ast.Expr, name string, kind int) bool {
	for {
		switch e := ast.Unparen(place).(type) {
		case *ast.SelectorExpr:
			if id, ok := e.X.(*ast.Ident); ok {
				if _, isPkg := l.c.info.Uses[id].(*types.PkgName); isPkg {
					place = e.Sel
					continue
				}
			}
			place = e.X
			continue
		case *ast.StarExpr:
			place = e.X
			continue
		case *ast.Ident:
			obj := l.c.info.Uses[e]
			if obj == nil {
				return false
			}
			l.written[obj] = true
			l.kinds[name] |= kind
			return true
		}
		return false
	}
}

func (l *mapLoop) isLocal(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	return ok && (id.Name == "_" || l.locals[l.c.info.Uses[id]])
}

func (l *mapLoop) isKey(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	return ok && l.key != nil && l.c.info.Uses[id] == l.key
}

func isMap(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Map)
	return ok
}

// pure reports whether evaluating an expression has no effect and does not see how far the
// loop has got.
func (l *mapLoop) pure(expr ast.Expr) bool {
	ok := true
	ast.Inspect(expr, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			ok = false
		case *ast.UnaryExpr:
			if n.Op == token.ARROW || n.Op == token.AND {
				ok = false
			}
		case *ast.CallExpr:
			if !l.pureCall(n) {
				ok = false
			}
		case *ast.Ident:
			if obj := l.c.info.Uses[n]; obj != nil && l.written[obj] {
				ok = false
			}
		}
		return ok
	})
	return ok
}

func (l *mapLoop) pureCall(call *ast.CallExpr) bool {
	if tv, found := l.c.info.Types[call.Fun]; found && tv.IsType() {
		return true // a conversion
	}
	for _, name := range []string{"len", "cap", "min", "max"} {
		if l.c.isBuiltin(call.Fun, name) {
			return true
		}
	}
	pkg, _ := l.c.callee(call)
	return pkg == "strings" || pkg == "unicode" || pkg == "unicode/utf8" || pkg == "math"
}

// collectedKeys returns the slice a range over a map appends each key to, when the loop does
// nothing else, and nil otherwise.
func (c *checker) collectedKeys(n *ast.RangeStmt) ast.Expr {
	key, ok := n.Key.(*ast.Ident)
	if !ok || key.Name == "_" {
		return nil
	}
	if n.Value != nil {
		if v, ok := n.Value.(*ast.Ident); !ok || v.Name != "_" {
			return nil
		}
	}
	if len(n.Body.List) != 1 {
		return nil
	}
	assign, ok := n.Body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !c.isBuiltin(call.Fun, "append") || len(call.Args) != 2 || call.Ellipsis.IsValid() {
		return nil
	}
	arg, ok := call.Args[1].(*ast.Ident)
	if !ok || arg.Name != key.Name || !sameExpr(assign.Lhs[0], call.Args[0]) {
		return nil
	}
	return assign.Lhs[0]
}

// sortFuncs are the functions that put a slice of collected keys in a deterministic order.
var sortFuncs = map[string]bool{
	"sort.Strings": true, "sort.Ints": true, "sort.Float64s": true, "sort.Slice": true,
	"sort.SliceStable": true, "slices.Sort": true, "slices.SortFunc": true,
	"slices.SortStableFunc": true,
}

// sortedNext reports whether the statement right after a range loop sorts the given slice.
func (c *checker) sortedNext(n *ast.RangeStmt, keys ast.Expr) bool {
	var list []ast.Stmt
	switch parent := c.ancestor(0).(type) {
	case *ast.BlockStmt:
		list = parent.List
	case *ast.CaseClause:
		list = parent.Body
	}
	for i, stmt := range list {
		if stmt != ast.Stmt(n) || i+1 >= len(list) {
			continue
		}
		expr, ok := list[i+1].(*ast.ExprStmt)
		if !ok {
			return false
		}
		call, ok := expr.X.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return false
		}
		pkg, name := c.callee(call)
		return sortFuncs[pkg+"."+name] && sameExpr(call.Args[0], keys)
	}
	return false
}

// callee returns the package path and the name of the package level function a call
// invokes, or two empty strings for anything else (methods, builtins, function values).
func (c *checker) callee(call *ast.CallExpr) (string, string) {
	fun := ast.Unparen(call.Fun)
	if ix, ok := fun.(*ast.IndexExpr); ok {
		fun = ix.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || c.info.Selections[sel] != nil {
		return "", ""
	}
	fn, ok := c.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return "", ""
	}
	return fn.Pkg().Path(), fn.Name()
}

// ---- calls: CG04, CG05, CG13

func (c *checker) checkCall(n *ast.CallExpr) {
	switch {
	case c.isBuiltin(n.Fun, "append"):
		if !c.blessed[n] {
			c.report(n.Pos(), "CG05", "append must be written x = append(x, ...) with the same x on both sides")
		}
		if !n.Ellipsis.IsValid() {
			for i := 1; i < len(n.Args); i++ {
				if c.isSliceOfSlice(n.Args[i]) {
					c.report(n.Args[i].Pos(), "CG06", "slice expression stored as an element of a slice")
				}
			}
		}
	case c.isBuiltin(n.Fun, "delete"), c.isBuiltin(n.Fun, "clear"), c.isBuiltin(n.Fun, "copy"):
		if len(n.Args) > 0 {
			c.checkMutation(n.Args[0], "is modified")
		}
	}
	switch pkg, name := c.callee(n); pkg {
	case "fmt":
		c.checkFmt(n, name)
	case "maps":
		c.checkMapsIterator(n, name)
	}
	sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	// A method with a pointer receiver, called on a package variable, mutates it.
	if s := c.info.Selections[sel]; s != nil && s.Kind() == types.MethodVal {
		if fn, ok := s.Obj().(*types.Func); ok {
			recv := fn.Type().(*types.Signature).Recv()
			_, ptrRecv := recv.Type().(*types.Pointer)
			_, ptrOperand := c.info.TypeOf(sel.X).Underlying().(*types.Pointer)
			if ptrRecv && !ptrOperand {
				c.checkMutation(sel.X, "is modified through a pointer receiver")
			}
		}
	}
}

// checkMapsIterator rejects the maps functions that walk a map in its own order, unless
// their result goes straight into one of the slices functions that sort it.
func (c *checker) checkMapsIterator(n *ast.CallExpr, name string) {
	if name != "Keys" && name != "Values" && name != "All" {
		return
	}
	if outer, ok := c.ancestor(0).(*ast.CallExpr); ok && len(outer.Args) > 0 && ast.Unparen(outer.Args[0]) == ast.Expr(n) {
		pkg, fn := c.callee(outer)
		if pkg == "slices" && (fn == "Sorted" || fn == "SortedFunc" || fn == "SortedStableFunc") {
			return
		}
	}
	c.report(n.Pos(), "CG14", "maps."+name+" walks the map in its own order: pass it directly to slices.Sorted")
}

// fmtFormatted maps the fmt functions that take a format string to its argument index.
var fmtFormatted = map[string]int{"Printf": 0, "Sprintf": 0, "Errorf": 0, "Fprintf": 1, "Appendf": 1}

// fmtPlain maps the fmt functions that print operands in default format to the index of
// their first operand.
var fmtPlain = map[string]int{
	"Print": 0, "Println": 0, "Sprint": 0, "Sprintln": 0,
	"Fprint": 1, "Fprintln": 1, "Append": 1, "Appendln": 1,
}

func (c *checker) checkFmt(n *ast.CallExpr, name string) {
	first := 0
	if idx, ok := fmtFormatted[name]; ok {
		if len(n.Args) <= idx {
			return
		}
		format := n.Args[idx]
		tv := c.info.Types[format]
		if tv.Value == nil || tv.Value.Kind() != constant.String {
			c.report(format.Pos(), "CG13", "format string must be a constant")
		} else if bad := badVerb(constant.StringVal(tv.Value)); bad != "" {
			c.report(format.Pos(), "CG13", "format verb "+bad+": only %d %s %q %x %% are allowed")
		}
		first = idx + 1
	} else if idx, ok := fmtPlain[name]; ok {
		first = idx
	} else {
		c.report(n.Pos(), "CG13", "fmt."+name+" is not allowed: only the print and format functions are")
		return
	}
	if n.Ellipsis.IsValid() {
		c.report(n.Ellipsis, "CG13", "fmt operands must be listed one by one, not spread from a slice")
		return
	}
	for i := first; i < len(n.Args); i++ {
		t := c.info.TypeOf(n.Args[i])
		if t == nil {
			continue
		}
		if _, basic := t.Underlying().(*types.Basic); !basic {
			c.report(n.Args[i].Pos(), "CG13", "fmt operand of type "+t.String()+": only basic types are allowed")
		}
	}
}

// badVerb returns the first format verb outside the allowed set, or "" if there is none.
func badVerb(format string) string {
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		start := i
		i++
		for i < len(format) && strings.IndexByte("+-# 0123456789.", format[i]) >= 0 {
			i++
		}
		if i >= len(format) {
			return format[start:]
		}
		if strings.IndexByte("dsqx%", format[i]) < 0 {
			return format[start : i+1]
		}
	}
	return ""
}

// ---- CG08, returns

func (c *checker) checkErrorResults(ft *ast.FuncType) {
	if ft.Results == nil {
		return
	}
	var results []ast.Expr
	for _, field := range ft.Results.List {
		n := len(field.Names)
		if n == 0 {
			n = 1
		}
		for i := 0; i < n; i++ {
			results = append(results, field.Type)
		}
	}
	for i, r := range results {
		t := c.info.TypeOf(r)
		if t != nil && types.Identical(t, errorType) && i != len(results)-1 {
			c.report(r.Pos(), "CG08", "error must be the last result")
		}
	}
}

func (c *checker) checkReturn(n *ast.ReturnStmt) {
	for _, r := range n.Results {
		if c.isSliceOfSlice(r) {
			c.report(r.Pos(), "CG06", "slice expression returned: return an owned slice or a pair of indices")
		}
		if c.isLocalFuncVar(r) {
			c.report(r.Pos(), "CG11", "local function value returned: a closure must not outlive the function that made it")
		}
	}
	sig := c.enclosingSignature()
	if sig == nil || sig.Results().Len() < 2 {
		return
	}
	last := sig.Results().Len() - 1
	if !types.Identical(sig.Results().At(last).Type(), errorType) {
		return
	}
	if len(n.Results) == 0 {
		c.report(n.Pos(), "CG08", "bare return in a function that returns a value and an error: list the operands")
		return
	}
	if len(n.Results) != sig.Results().Len() || c.isNil(n.Results[last]) {
		return
	}
	for i := 0; i < last; i++ {
		if !c.isZeroValue(n.Results[i]) {
			c.report(n.Results[i].Pos(), "CG08", "a return that carries an error must return zero values for the other results")
		}
	}
}

func (c *checker) isNil(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	_, isNil := c.info.Uses[id].(*types.Nil)
	return isNil
}

func (c *checker) isZeroValue(expr ast.Expr) bool {
	expr = ast.Unparen(expr)
	if c.isNil(expr) {
		return true
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return len(lit.Elts) == 0
	}
	v := c.info.Types[expr].Value
	if v == nil {
		return false
	}
	switch v.Kind() {
	case constant.Bool:
		return !constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v) == ""
	case constant.Int, constant.Float, constant.Complex:
		return constant.Sign(v) == 0
	}
	return false
}

// ---- CG09, CG10

func (c *checker) checkIdent(id *ast.Ident) {
	switch obj := c.info.Uses[id].(type) {
	case *types.Builtin:
		if obj.Name() == "recover" {
			c.report(id.Pos(), "CG10", "recover: the wasm32 build of the compiler cannot unwind")
		}
	case *types.Nil:
		if !c.nilAllowed(id) {
			c.report(id.Pos(), "CG09", "nil is allowed only as a returned error or compared with an error")
		}
	}
}

func (c *checker) nilAllowed(id *ast.Ident) bool {
	switch parent := c.ancestor(0).(type) {
	case *ast.ReturnStmt:
		sig := c.enclosingSignature()
		if sig == nil || sig.Results().Len() == 0 || len(parent.Results) != sig.Results().Len() {
			return false
		}
		last := sig.Results().Len() - 1
		return ast.Unparen(parent.Results[last]) == ast.Expr(id) &&
			types.Identical(sig.Results().At(last).Type(), errorType)
	case *ast.BinaryExpr:
		if parent.Op != token.EQL && parent.Op != token.NEQ {
			return false
		}
		other := parent.X
		if ast.Unparen(other) == ast.Expr(id) {
			other = parent.Y
		}
		t := c.info.TypeOf(other)
		return t != nil && types.Identical(t, errorType)
	}
	return false
}

// ---- CG11

func (c *checker) checkFuncLit(lit *ast.FuncLit) {
	switch parent := c.ancestor(0).(type) {
	case *ast.CallExpr:
		// Called on the spot (which covers defer), or passed as an argument.
		if ast.Unparen(parent.Fun) == ast.Expr(lit) {
			return
		}
		for _, arg := range parent.Args {
			if ast.Unparen(arg) == ast.Expr(lit) {
				return
			}
		}
	case *ast.AssignStmt:
		// Bound to a local variable.
		if len(parent.Lhs) == len(parent.Rhs) {
			for i, rhs := range parent.Rhs {
				if ast.Unparen(rhs) == ast.Expr(lit) && c.isLocalIdent(parent.Lhs[i]) {
					return
				}
			}
		}
	case *ast.ValueSpec:
		// Declared with var inside a function.
		if c.enclosingSignature() != nil {
			return
		}
	}
	c.report(lit.Pos(), "CG11", "function literal must be called, passed as an argument, or bound to a local variable")
}

// isLocalFuncVar reports whether an expression names a local variable that holds a function.
// Such a variable may hold a closure, which must not outlive the function that made it.
func (c *checker) isLocalFuncVar(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := c.info.Uses[id].(*types.Var)
	if !ok || v.Kind() != types.LocalVar {
		return false
	}
	_, isFunc := v.Type().Underlying().(*types.Signature)
	return isFunc
}

// ---- CG12

func (c *checker) checkComments(file *ast.File) {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if strings.HasPrefix(comment.Text, "//go:linkname") {
				c.report(comment.Pos(), "CG12", "go:linkname is not Convertible Go")
			}
		}
	}
}
