package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- The packages of a program

// Package is one package of a program, as the checker is told of it.
type Package struct {
	Path  string // its import path; the name of the package where there is no module
	Name  string // the name in its package clause
	Files []int  // its files, as indices into the files of the tree
	// Builtin is set for a package that cb holds itself, `unsafe` or `c`: it has no
	// files, and the checker declares what it holds (see holdPackages).
	Builtin bool
	// Held is set for a package that comes with cb and has files: `runtime`. Nobody who
	// writes a program can change it.
	Held bool
	// OnDemand is set for a package that is Held and whose functions are read where the program reaches
	// them: see needs.
	OnDemand bool
	// Header is the path of a header of C, as the program writes it, whose declarations are the package,
	// and else empty. Of says what else the header has.
	Header string
	Of     header.Made
	Beside int32 // 1 and the number of the package in whose folder the header lies, or 0
}

// Import is one import of a file: At is the offset where its path is written, and
// Package the package it names, an index into the packages of the program.
type Import struct {
	At      int
	Package int
}

// setUp makes the scopes of the program: one for each package, and below it one for
// each of its files, where the imports of the file are.
func (c *checker) setUp(packages []Package, imports []Import, target int) {
	c.info.Packages, c.info.Target = packages, int32(target)
	c.imports, c.goal = imports, int32(target)
	c.filePkg = make([]int32, len(c.tree.Files))
	c.fileScopes = make([]int32, len(c.tree.Files))
	c.walked = make([]bool, len(c.tree.Nodes))
	count := map[string]int{}
	for _, p := range packages {
		count[p.Name]++
	}
	shown := []string{}
	for i, p := range packages {
		scope := c.push(c.universe)
		c.pkgScopes = append(c.pkgScopes, scope)
		for _, f := range p.Files {
			c.filePkg[f] = int32(i)
			c.fileScopes[f] = c.push(scope)
		}
		// A type of another package is written with the name of its package, and
		// with its path where two packages of the program have one name.
		name := p.Name
		if count[p.Name] > 1 {
			name = p.Path
		}
		shown = append(shown, name)
	}
	c.info.Types.SetPackages(shown)
	open := []bool{}
	for _, p := range packages {
		open = append(open, p.Header != "")
	}
	c.info.Types.SetOpen(open)
	c.shownAll = shown
	c.holdPackages()
	c.offered = map[string]bool{}
	c.enterFile(c.firstFile(c.goal))
	c.current = c.pkg
}

// firstFile returns the first file of a package.
func (c *checker) firstFile(pkg int32) int32 {
	if files := c.info.Packages[pkg].Files; len(files) > 0 {
		return int32(files[0])
	}
	return 0
}

// enterFile makes a file the place that names are looked up from: its package is the
// one whose names are written bare, in the program and in messages.
func (c *checker) enterFile(file int32) {
	c.file, c.at = file, c.filePkg[file]
	c.pkg = c.pkgScopes[c.at]
	c.info.Types.View(c.at)
	if int(file) < len(c.shownIn) {
		// A type of another package is written as the file writes it.
		c.info.Types.SetPackages(c.shownIn[file])
	}
}

// home returns the scope that a declaration of the file being checked is looked at
// from: the scope of the file, which holds its imports and lies below its package.
func (c *checker) home() int32 {
	return c.fileScopes[c.file]
}

// fileOf returns the file that holds a node.
func (c *checker) fileOf(node int32) int32 {
	return int32(c.tree.File.Index(c.span(node).Start))
}

// clause returns the name in the package clause of the first file of a package, a
// node, or 0.
func (c *checker) clause(pkg int32) int32 {
	return c.tree.Files[c.firstFile(pkg)].Package
}

// ---- Imports

// collectImports declares, in the scope of each file, the packages the file imports.
// It runs when every package has its names, since an import is known by the name in
// the package clause of what it imports.
func (c *checker) collectImports() {
	at := map[int]int{}
	for _, im := range c.imports {
		at[im.At] = im.Package
	}
	for fi, file := range c.tree.Files {
		c.enterFile(int32(fi))
		root := c.tree.Node(file.Root)
		for i := 0; i < c.tree.ListLen(root.A); i++ {
			decl := c.tree.Node(c.tree.ListAt(root.A, i))
			if decl.Kind != syntax.NodeImportDecl {
				continue
			}
			for j := 0; j < c.tree.ListLen(decl.A); j++ {
				spec := c.tree.ListAt(decl.A, j)
				if pkg, known := at[c.span(c.tree.Node(spec).B).Start]; known {
					c.importSpec(spec, int32(pkg))
				}
			}
		}
	}
	// The name each file knows each package by: its messages write a type of another
	// package with it. A package the file does not import keeps its own name.
	shownIn := [][]string{}
	for fi := range c.tree.Files {
		names := make([]string, len(c.shownAll))
		copy(names, c.shownAll)
		scope := c.scopes[c.fileScopes[fi]]
		for _, name := range sortedNames(scope.names) {
			if o := c.info.Objects[scope.names[name]]; o.Kind == ObjPackage && int(o.Imported) < len(names) {
				names[o.Imported] = name
			}
		}
		shownIn = append(shownIn, names)
	}
	c.shownIn = shownIn
	c.enterFile(c.firstFile(c.goal))
	c.current = c.pkg
}

// importSpec declares one import of the file being checked.
func (c *checker) importSpec(spec int32, pkg int32) {
	s := c.tree.Node(spec)
	p := c.info.Packages[pkg]
	name, ident := p.Name, s.B
	if s.A != 0 {
		name, ident = c.tree.Name(s.A), s.A
	}
	if s.Flag&syntax.FlagDot != 0 {
		// The import is known by the name of the package, so that what the file
		// took from it without a qualifier is found and reported here once.
		dot := source.Span{Start: s.Span.Start, End: s.Span.Start + 1}
		c.report(diag.Diagnostic{
			Code:    diag.DotImport,
			Message: "comeback has no dot import",
			Primary: diag.Label{Span: dot, Text: "`import . " + c.text(s.B) + "` would put the names of `" + p.Name + "` in this file without a qualifier"},
			Notes:   []string{"every name of another package is written with the package before it, `" + p.Name + ".Name`, so that a reader of the file sees where each name comes from, and so does every message of the compiler"},
			Help:    []string{"remove the dot, and write `" + p.Name + ".` before each name of the package that this file uses"},
		})
		c.dots = append(c.dots, dotImport{file: c.file, pkg: pkg})
		name, ident = p.Name, s.B
	}
	if s.A == 0 && p.Name == "_" {
		// The package has no name, which is reported where it says so. What the file
		// takes from it is found under the name of its directory.
		if dir := dirName(p.Path); dir != "" {
			name = dir
		}
	}
	if name == "_" {
		return // imported for what its `init` functions do
	}
	if name == "init" {
		c.report(diag.Diagnostic{
			Code:    diag.BadEntrySignature,
			Message: "an import cannot be known as `init`",
			Primary: diag.Label{Span: c.span(ident), Text: "the package `" + p.Path + "` is known as `init` in this file"},
			Notes:   []string{initNote},
			Help:    []string{"give the import another name in this file: `import " + c.freshName(name) + " " + c.text(s.B) + "`"},
		})
		obj := c.add(Object{Kind: ObjPackage, Name: name, Ident: ident, Func: -1, Imported: pkg, Pkg: c.at, state: resolved, Used: true})
		c.importOf[obj] = spec
		c.clashes = append(c.clashes, clash{file: c.file, name: name, obj: obj})
		return
	}
	obj := c.add(Object{Kind: ObjPackage, Name: name, Ident: ident, Func: -1, Imported: pkg, Pkg: c.at, state: resolved, Used: s.Flag&syntax.FlagDot != 0})
	c.importOf[obj] = spec
	if first, declared := c.scopes[c.pkg].names[name]; declared {
		o := c.info.Objects[first]
		d := diag.Diagnostic{
			Code:    diag.Redeclared,
			Message: "`" + name + "` is the name of an import and of a " + c.what(first) + " of the package",
			Primary: diag.Label{Span: c.span(ident), Text: "the package `" + p.Path + "` is known as `" + name + "` in this file"},
			Notes:   []string{"a file sees the names of its package and the names of its imports together, so one name cannot be both"},
			Help:    []string{"give the import another name in this file: `import " + c.freshName(name) + " " + c.text(s.B) + "`"},
		}
		if o.Ident != 0 {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "the " + c.what(first) + " `" + name + "` is declared here"}}
		}
		c.report(d)
		c.info.Objects[obj].Used = true // one mistake, one message
		c.clashes = append(c.clashes, clash{file: c.file, name: name, obj: obj})
		return
	}
	if first, declared := c.scopes[c.home()].names[name]; declared {
		o := c.info.Objects[first]
		d := diag.Diagnostic{
			Code:    diag.Redeclared,
			Message: "two imports of this file are known as `" + name + "`",
			Primary: diag.Label{Span: c.span(ident), Text: "the package `" + p.Path + "` is known as `" + name + "`"},
			Related: []diag.Label{{Span: c.span(o.Ident), Text: "and so is the package `" + c.info.Packages[o.Imported].Path + "`"}},
			Notes:   []string{"an import is known by the name in the package clause of the package, unless the import gives it another"},
		}
		if o.Imported == pkg {
			d.Message = "the package `" + p.Path + "` is imported twice"
			d.Primary.Text = "imported again here"
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "first imported here"}}
			d.Notes = []string{"one import makes the package known in all of the file"}
			d.Fixes = []diag.Fix{{Span: c.wholeLines(c.importSpan(spec)), Replacement: "", Text: "remove the second import"}}
		} else {
			d.Help = []string{"give one of them another name in this file: `import " + c.freshName(name) + " " + c.text(s.B) + "`"}
			// Which of the two a use of the name means is not known: a name that
			// only one of them declares is taken from that one.
			c.unsure[first] = true
			c.clashes = append(c.clashes, clash{file: c.file, name: name, obj: obj})
		}
		c.report(d)
		c.info.Objects[obj].Used = true // one mistake, one message
		return
	}
	c.scopes[c.home()].names[name] = obj
}

// freshName returns a name to offer for an import of the file being checked that
// cannot keep its own: one the file does not have yet, and that no earlier message on
// the file offered.
func (c *checker) freshName(name string) string {
	for n := 2; ; n++ {
		fresh := name + strconv.Itoa(n)
		key := strconv.Itoa(int(c.file)) + " " + fresh
		_, inPackage := c.scopes[c.pkg].names[fresh]
		_, inFile := c.scopes[c.home()].names[fresh]
		if !inPackage && !inFile && !c.offered[key] {
			c.offered[key] = true
			return fresh
		}
	}
}

// initNote says why nothing but a function is named `init`.
const initNote = "the functions named `init` run by themselves before `main` starts; so that the name always means that, a package declares nothing else with it"

// dirName returns the last element of an import path when it can be written as the
// name of a package, and "" when it cannot.
func dirName(path string) string {
	name := path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		name = path[i+1:]
	}
	if name == "" || name == "_" || name == "init" || syntax.IsKeyword(name) {
		return ""
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		letter := b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
		if !letter && (i == 0 || b < '0' || b > '9') {
			return ""
		}
	}
	return name
}

// reservedNames reports, when the names of every package are collected, a package
// that is named `_` and a name `init` that is not a function. The function `init` is
// not a name of its package, so whatever the package scope holds under it is another
// kind of declaration.
func (c *checker) reservedNames() {
	file := c.file
	for pi, p := range c.info.Packages {
		if obj, declared := c.scopes[c.pkgScopes[pi]].names["init"]; declared && c.info.Objects[obj].Ident != 0 {
			o := c.info.Objects[obj]
			c.from(o.Ident)
			c.report(diag.Diagnostic{
				Code:    diag.BadEntrySignature,
				Message: "`init` is declared as a " + c.what(obj),
				Primary: diag.Label{Span: c.span(o.Ident), Text: "only a function can be named `init`"},
				Notes:   []string{initNote},
				Help:    []string{"give the " + c.what(obj) + " another name"},
			})
		}
		if p.Name != "_" || int32(pi) == c.goal {
			continue // the package that is built is told to be `package main`
		}
		clause := c.clause(int32(pi))
		if clause == 0 {
			continue
		}
		c.from(clause)
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a package cannot be named `_`",
			Primary: diag.Label{Span: c.span(clause), Text: "the blank name is not a name: nothing can be reached through it"},
			Notes:   []string{"the files that import a package reach what it exports through the name in its package clause, as in `name.Exported`"},
		}
		if dir := dirName(p.Path); dir != "" {
			d.Fixes = []diag.Fix{{Span: c.span(clause), Replacement: dir, Text: "name the package after its directory"}}
		} else {
			d.Help = []string{"give the package a name, by convention the name of its directory"}
		}
		c.report(d)
	}
	c.enterFile(file)
}

// clash is an import whose name the file could not give it, because the name was
// taken: by a name of the package, or by another import. It was reported, and what the
// file takes from the package is still found, so that the one mistake has one message.
type clash struct {
	file int32
	name string
	obj  int32
}

// clashing returns the imports of the file being checked that were refused a name.
func (c *checker) clashing(name string) []int32 {
	out := []int32{}
	for _, x := range c.clashes {
		if x.file == c.file && x.name == name {
			out = append(out, x.obj)
		}
	}
	return out
}

// declares reports whether the package behind an import declares a name.
func (c *checker) declares(q int32, name string) bool {
	_, found := c.scopes[c.pkgScopes[c.info.Objects[q].Imported]].names[name]
	return found
}

// dotImport is a dot import that was reported: the names of the package that the file
// uses without a qualifier are part of that one mistake.
type dotImport struct {
	file int32
	pkg  int32
}

// byDot reports whether a name that nothing declares is one that a dot import of the
// file, which was reported, would have put there.
func (c *checker) byDot(name string) bool {
	for _, d := range c.dots {
		if d.file != c.file {
			continue
		}
		if _, found := c.scopes[c.pkgScopes[d.pkg]].names[name]; found && types.Exported(name) {
			return true
		}
	}
	return false
}

// importSpan returns what an import takes in its file: the specification, or the whole
// declaration when it is the only one in it.
func (c *checker) importSpan(spec int32) source.Span {
	file := c.tree.Files[c.fileOf(spec)]
	root := c.tree.Node(file.Root)
	for i := 0; i < c.tree.ListLen(root.A); i++ {
		index := c.tree.ListAt(root.A, i)
		decl := c.tree.Node(index)
		if decl.Kind != syntax.NodeImportDecl || c.tree.ListLen(decl.A) != 1 {
			continue
		}
		if c.tree.ListAt(decl.A, 0) == spec {
			return decl.Span
		}
	}
	return c.span(spec)
}

// wholeLines widens a span to the lines it stands on, with the line break that ends
// them, when nothing else is written on those lines; a blank line that follows the
// last one goes too when the line before the span is blank as well.
func (c *checker) wholeLines(span source.Span) source.Span {
	text := c.tree.File.Text
	start, end := span.Start, span.End
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
		start--
	}
	for end < len(text) && (text[end] == ' ' || text[end] == '\t' || text[end] == '\r') {
		end++
	}
	if (start > 0 && text[start-1] != '\n') || (end < len(text) && text[end] != '\n') {
		return span
	}
	if end < len(text) {
		end++
	}
	if start >= 2 && text[start-2] == '\n' && end < len(text) && text[end] == '\n' {
		end++
	}
	return source.Span{Start: start, End: end}
}

// startsItself reports whether a package has an `init` function, for which it can be imported alone.
func (c *checker) startsItself(pkg int32) bool {
	for _, fi := range c.info.Inits {
		if c.info.Funcs[fi].Pkg == pkg {
			return true
		}
	}
	return false
}

// unusedImports reports every import that its file does not use.
func (c *checker) unusedImports() {
	if c.tree.Broken {
		return
	}
	for obj := int32(1); obj < int32(len(c.info.Objects)); obj++ {
		o := c.info.Objects[obj]
		if o.Kind != ObjPackage || o.Used || c.onDemand(o.Pkg) {
			continue // or the body that uses it was not read
		}
		spec := c.importOf[obj]
		if len(c.tree.DirectivesOf(spec)) > 0 {
			// It names a library of C, whose functions the file may declare with other types than those of
			// package `c`.
			continue
		}
		if c.usedInRefused(spec, o.Name) {
			continue
		}
		p := c.info.Packages[o.Imported]
		if p.Header != "" && c.namedByHeader(o.Pkg, o.Imported) {
			continue // the import says that the header means the function of this package
		}
		s := c.tree.Node(spec)
		d := diag.Diagnostic{
			Code:    diag.UnusedImport,
			Message: "`" + p.Path + "` is imported and not used",
			Primary: diag.Label{Span: c.span(s.B), Text: "nothing in this file uses `" + o.Name + "`"},
			Notes:   []string{"an import that nothing uses is a mistake more often than not: a name that was removed, or a package that was meant"},
			Fixes:   []diag.Fix{{Span: c.wholeLines(c.importSpan(spec)), Replacement: "", Text: "remove the import"}},
		}
		if !p.Builtin && !p.Held && c.startsItself(o.Imported) {
			// A package that is part of cb has no `init` function that a program could want.
			d.Help = []string{"to import a package only for what its `init` functions do, name it `_`: `import _ " + c.text(s.B) + "`"}
		}
		if p.Header != "" {
			d.Message = "the header `" + p.Header + "` is imported and not used"
			d.Notes = []string{"cb asks clang for the names that the program takes from a header, and for nothing else of it"}
		}
		c.report(d)
	}
}

// ---- Qualified names

// qualify finds, below a node, the names of other packages, `shapes.Area`, and turns
// each into a name of its own: the node becomes an identifier that is written
// `shapes.Area`, so that everything which asks whether an expression is a name, or
// what a name refers to, treats a name of another package as it treats one of its
// own. It runs where a statement or an expression is first looked at, with the scope
// of that place: a local variable may have the name of an import, and `x.f` is then a
// field. A function literal has a scope of its own and is left to its own statements.
func (c *checker) qualify(node int32) {
	if node == 0 || len(c.imports) == 0 || c.walked[node] {
		return
	}
	c.walked[node] = true
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeFuncLit, syntax.NodeBlock:
		return // their statements are looked at one by one, each in its scope
	case syntax.NodeOr:
		// The handler names the error, `err` unless it says otherwise, which no
		// package of the file stands for there.
		c.qualify(n.A)
		return
	case syntax.NodeSelector:
		if c.tree.Node(n.A).Kind == syntax.NodeIdent {
			name := c.tree.Name(n.A)
			q := c.lookup(name)
			if q != 0 && c.info.Objects[q].Kind == ObjPackage {
				c.member(node, q)
				return
			}
			if q == 0 || c.scopes[c.pkg].names[name] == q {
				// A name of the package that an import of the file was to have
				// too, or a name no import can have: that was reported, and what
				// the import declares is meant.
				for _, imp := range c.clashing(name) {
					if c.declares(imp, c.tree.Name(n.B)) {
						c.member(node, imp)
						return
					}
				}
			}
		}
	}
	for _, child := range c.tree.Children(node) {
		c.qualify(child)
	}
}

// qualifier reports whether a name is followed by a dot: it is written where the name
// of a package may stand.
func (c *checker) qualifier(span source.Span) bool {
	text := c.tree.File.Text
	return int(span.End) < len(text) && text[span.End] == '.'
}

// bare returns a name without the package it is qualified with: `Circle` for
// `shapes.Circle`.
func bare(name string) string {
	return name[strings.LastIndexByte(name, '.')+1:]
}

// hidden reports whether a field or a method of that name, declared in a package, is
// out of reach of the package being checked.
func (c *checker) hidden(name string, pkg int32) bool {
	return !c.info.Types.Reaches(c.at, name, pkg)
}

// member resolves `q.Name` for a package q of the file: the name must be one that the
// package declares and exports.
func (c *checker) member(node int32, q int32) {
	n := c.tree.Node(node)
	pkg := c.info.Objects[q].Imported
	c.info.Objects[q].Used = true
	c.info.Ref[n.A] = q
	name := c.nameInC(pkg, c.tree.Name(n.B))
	obj, declared := c.scopes[c.pkgScopes[pkg]].names[name]
	if !declared && c.unsure[q] {
		// Two imports of the file have this name: the other one may declare it.
		for _, imp := range c.clashing(c.tree.Name(n.A)) {
			if c.declares(imp, name) {
				c.member(node, imp)
				return
			}
		}
	}
	switch {
	case !declared && c.unsure[q]:
		c.refusedName[node] = true
		return
	case declared && !types.Exported(name) && c.info.Packages[pkg].Held && c.info.Packages[c.at].Held:
		// The packages that come with cb are made together, and one uses what another keeps
		// from programs.
	case !declared, c.info.Packages[pkg].Held && !c.exports(pkg, name):
		// What a package that comes with cb keeps to itself is no business of a
		// program: to the program it does not exist.
		c.refusedName[node] = true
		c.notInPackage(node, q)
		return
	case !c.exports(pkg, name):
		c.refusedName[node] = true
		c.notExported(node, q, obj)
		return
	}
	id := c.tree.Names.Intern(c.tree.Name(n.A) + "." + name)
	c.tree.Nodes[node] = syntax.Node{Kind: syntax.NodeIdent, Span: n.Span, Name: id}
}

// exports reports whether other packages can use a name that a package declares: one that starts
// with an upper case letter, and in package `c` each type of C, which has the name that C gives
// it. Those types stand in no file; what the file of package `c` declares follows the rule.
func (c *checker) exports(pkg int32, name string) bool {
	if types.Exported(name) || c.info.Packages[pkg].Header != "" {
		return true
	}
	o := c.info.Objects[c.scopes[c.pkgScopes[pkg]].names[name]]
	return c.info.Packages[pkg].Path == "c" && o.Kind == ObjType && o.Ident == 0 && c.info.Types.OfC(o.Type) != types.NotOfC
}

// notInPackage reports `q.Name` for a name the package does not declare.
func (c *checker) notInPackage(node int32, q int32) {
	n := c.tree.Node(node)
	o := c.info.Objects[q]
	p := c.info.Packages[o.Imported]
	name := c.tree.Name(n.B)
	if p.Header != "" {
		c.notInHeader(node, q)
		return
	}
	if c.leftOut[c.leftKey(o.Imported, name)] {
		// A function or a type with type parameters: reported where it is declared.
		if g := c.gAt[c.leftKey(o.Imported, name)]; g != 0 && !types.Exported(name) {
			d := c.gdecls[g-1]
			what := pick(d.isType, "type", "function")
			c.report(diag.Diagnostic{
				Code:    diag.NotExported,
				Message: "`" + name + "` is not exported by package `" + o.Name + "`",
				Primary: diag.Label{Span: c.span(n.B), Text: "this " + what + " can be used inside `" + p.Path + "` only"},
				Related: []diag.Label{{Span: c.span(c.tree.Node(d.node).A), Text: "`" + name + "` is declared here: a name that starts with a lower case letter belongs to its package"}},
				Notes:   []string{"a package decides what the rest of the program may use by the first letter of each name: upper case is exported, lower case is not"},
				Help:    []string{c.exportHelp(o.Imported, "the package", what, name)},
			})
			return
		}
		c.leftSel[node] = true
		c.gSel[node] = c.gAt[c.leftKey(o.Imported, name)]
		return
	}
	if p.Held && p.Path == "iter" && name == "Pull" {
		c.notYet(c.span(n.B), "sequences that are pulled one value at a time, with `iter.Pull`,", []string{"`iter.Pull` runs a sequence on a stack of its own, which this version of cb does not have; until then a sequence is used by a loop, or handed on to another function"})
		return
	}
	if p.Held && p.Path == "arena" && name == "New" {
		c.report(diag.Diagnostic{
			Code:    diag.NotInPackage,
			Message: "package `" + o.Name + "` has no `New`",
			Primary: diag.Label{Span: c.span(n.B), Text: "an arena needs no function that makes it"},
			Notes:   []string{"the zero value of an `" + o.Name + ".Arena[T]` is an arena with no values, ready to use"},
			Help:    []string{"declare a variable: `var nodes " + o.Name + ".Arena[T]`, with the type of the values for `T`"},
		})
		return
	}
	d := diag.Diagnostic{
		Code:    diag.NotInPackage,
		Message: "package `" + o.Name + "` has no `" + name + "`",
		Primary: diag.Label{Span: c.span(n.B), Text: "nothing in `" + p.Path + "` is declared with this name"},
	}
	if p.Held {
		d.Primary.Text = "`" + p.Path + "` exports nothing with this name"
	}
	if c.isSync(o.Imported) && c.notInSync(&d, p.Path, name) {
		c.report(d)
		return
	}
	if p.Held && p.Path == "runtime" && c.notInRuntime(&d, name, c.span(n.B)) {
		c.report(d)
		return
	}
	if p.Path == "c" && c.notInC(&d, name, c.span(n.B), c.span(node)) {
		c.report(d)
		return
	}
	names := c.scopes[c.pkgScopes[o.Imported]].names
	best, nearest := "", 3
	sorted := sortedNames(names)
	exports := func(candidate string) bool {
		return c.exports(o.Imported, candidate)
	}
	for _, candidate := range sorted {
		if !exports(candidate) {
			continue
		}
		if dist := distance(strings.ToLower(name), strings.ToLower(candidate)); dist < nearest && len(name) > 2 {
			best, nearest = candidate, dist
		}
	}
	lower := ""
	for _, candidate := range sorted {
		if !p.Held && !exports(candidate) && strings.EqualFold(candidate, name) {
			lower = candidate
		}
	}
	switch {
	case best != "":
		what := c.what(names[best])
		if what == "builtin" {
			what = "function" // of a package that cb holds itself
		}
		d.Fixes = []diag.Fix{{Span: c.span(n.B), Replacement: best, Text: "the package has a " + what + " with a similar name", Choice: true}}
	case lower != "":
		at := c.info.Objects[names[lower]]
		d.Related = []diag.Label{{Span: c.span(at.Ident), Text: "`" + lower + "` is declared here, and it is not exported: its name starts with a lower case letter"}}
		d.Help = []string{"use what the package exports; to use `" + lower + "` from other packages, give it a name that starts with an upper case letter where it is declared"}
	case p.Path == "c" && c.functionOfC(&d, name, c.span(n.B)):
	default:
		exported := []string{}
		for _, candidate := range sorted {
			if exports(candidate) {
				exported = append(exported, candidate)
			}
		}
		if p.Builtin || p.Held {
			d.Notes = []string{"package `" + o.Name + "` is part of cb, and holds " + nameList(exported)}
		} else if len(exported) == 0 {
			d.Notes = []string{"package `" + o.Name + "` exports nothing: none of its names starts with an upper case letter"}
		} else {
			d.Notes = []string{"package `" + o.Name + "` exports " + nameList(exported)}
		}
	}
	c.report(d)
}

// notExported reports `q.name` for a name the package declares and does not export.
func (c *checker) notExported(node int32, q int32, obj int32) {
	n := c.tree.Node(node)
	p := c.info.Packages[c.info.Objects[q].Imported]
	o := c.info.Objects[obj]
	name := c.tree.Name(n.B)
	c.report(diag.Diagnostic{
		Code:    diag.NotExported,
		Message: "`" + name + "` is not exported by package `" + c.info.Objects[q].Name + "`",
		Primary: diag.Label{Span: c.span(n.B), Text: "this " + c.what(obj) + " can be used inside `" + p.Path + "` only"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + name + "` is declared here: a name that starts with a lower case letter belongs to its package"}},
		Notes:   []string{"a package decides what the rest of the program may use by the first letter of each name: upper case is exported, lower case is not"},
		Help:    []string{c.exportHelp(c.info.Objects[q].Imported, "the package", c.what(obj), name)},
	})
}

// upperFirst returns a name with its first letter in upper case.
func upperFirst(name string) string {
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// nameList writes some names for a message: `A`, `B` and `C`, with a count for those
// past the sixth.
func nameList(names []string) string {
	shown := []string{}
	for i, name := range names {
		if i == 6 {
			break
		}
		shown = append(shown, "`"+name+"`")
	}
	switch rest := len(names) - len(shown); {
	case rest > 0:
		return strings.Join(shown, ", ") + " and " + plural(rest, "other name")
	case len(shown) > 1:
		return strings.Join(shown[:len(shown)-1], ", ") + " and " + shown[len(shown)-1]
	}
	return strings.Join(shown, "")
}

// packageAsValue reports a package that is used where a value is expected.
func (c *checker) packageAsValue(node int32, obj int32) {
	o := c.info.Objects[obj]
	c.info.Objects[obj].Used = true
	c.report(diag.Diagnostic{
		Code:    diag.PackageNotAValue,
		Message: "`" + o.Name + "` is a package, not a value",
		Primary: diag.Label{Span: c.span(node), Text: "a package is used through the names it exports: `" + o.Name + ".Name`"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is imported here"}},
		Notes:   []string{"a package cannot be stored, passed or compared; only what it declares can"},
	})
}

// exportHelp says what a program does instead of using a name that a package keeps to itself.
// from is what exports others, and what the kind of the name. A package that comes with cb
// is not the program's to change.
func (c *checker) exportHelp(pkg int32, from string, what string, name string) string {
	help := "use what " + from + " exports"
	if !c.info.Packages[pkg].Held {
		help += "; to use this " + what + " from other packages, name it `" + upperFirst(name) + "` where it is declared"
	}
	return help
}

// hiddenMember reports a field or a method that is selected from another package and
// is not exported. what says what the name is: "field", "method".
func (c *checker) hiddenMember(at int32, name string, of types.Type, pkg int32, what string, decl int32) {
	p := c.info.Packages[pkg]
	if what == "embedded field" {
		// The field has no name of its own: it is named after its type.
		d := diag.Diagnostic{
			Code:    diag.NotExported,
			Message: "the embedded field `" + name + "` of `" + c.typeName(of) + "` is not exported",
			Primary: diag.Label{Span: c.span(at), Text: "this field can be used inside `" + p.Path + "` only"},
			Notes:   []string{"an embedded field is named after its type, and a name that starts with a lower case letter belongs to its package. What the embedded type exports is still reached through the outer value, without the name of the field"},
			Help:    []string{"use what `" + c.typeName(of) + "` exports"},
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: "the field is embedded here, under the name of its type"}}
		}
		c.report(d)
		return
	}
	d := diag.Diagnostic{
		Code:    diag.NotExported,
		Message: "the " + what + " `" + name + "` of `" + c.typeName(of) + "` is not exported",
		Primary: diag.Label{Span: c.span(at), Text: "this " + what + " can be used inside `" + p.Path + "` only"},
		Notes:   []string{"a package decides what the rest of the program may use by the first letter of each name: upper case is exported, lower case is not. That holds for fields and methods as for the names of the package"},
		Help:    []string{c.exportHelp(pkg, "the type", what, name)},
	}
	switch sel := c.info.Types.LookupFrom(of, upperFirst(name), c.at); {
	case sel.Kind == types.MethodSel && c.getsValue(c.span(at)):
		// A method gives a value, and here a place is meant.
	case sel.Kind == types.MethodSel:
		sig := c.methodSig(sel)
		if sig == types.Invalid || c.info.Types.Count(sig) > 0 && !c.called(c.span(at)) {
			break
		}
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: upperFirst(name) + pick(c.called(c.span(at)), "", "()"), Text: "the type exports a method with this name"}}
	case sel.Kind == types.FieldSel:
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: upperFirst(name), Text: "the type exports a field with this name"}}
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + name + "` is declared here: a name that starts with a lower case letter belongs to its package"}}
	}
	c.report(d)
}

// Library has the import paths of the packages that come with cb and that a program has to
// import: what the loader finds without a file on the disk.
var Library = []string{"arena", "c", "iter", "sync", "sync/atomic"}

// inLibrary reports whether an import path is one of those.
func inLibrary(path string) bool {
	for _, p := range Library {
		if p == path {
			return true
		}
	}
	return false
}

// importFix returns the edit that adds an import to the file being checked.
func (c *checker) importFix(path string) []diag.Fix {
	file := c.tree.Files[c.file]
	root := c.tree.Node(file.Root)
	last := int32(0)
	for j := 0; j < c.tree.ListLen(root.A); j++ {
		if index := c.tree.ListAt(root.A, j); c.tree.Node(index).Kind == syntax.NodeImportDecl {
			last = index
		}
	}
	switch {
	case last != 0:
		end := c.span(last).End
		return []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "\nimport \"" + path + "\"", Text: "import the package"}}
	case file.Package != 0:
		end := c.span(file.Package).End
		return []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "\n\nimport \"" + path + "\"", Text: "import the package"}}
	}
	return []diag.Fix{}
}

// unknownPackage adds, to the message on a name that nothing declares, that a package
// of the program, or one that comes with cb, has that name and is not imported by the file.
func (c *checker) unknownPackage(d *diag.Diagnostic, name string) bool {
	if c.knownOtherwise(d, name) {
		return true
	}
	for i, p := range c.info.Packages {
		if p.Name != name || int32(i) == c.at || p.Name == "main" || p.Builtin || inLibrary(p.Path) {
			continue
		}
		d.Primary.Text = "this file does not import a package `" + name + "`"
		d.Notes = []string{"the program has a package `" + p.Path + "`, and a file uses a package only when the file itself imports it"}
		d.Fixes = c.importFix(p.Path)
		return true
	}
	path := pick(name == "unsafe", name, "")
	for _, p := range Library {
		if path == "" && (p == name || strings.HasSuffix(p, "/"+name)) {
			path = p
		}
	}
	if path == "" {
		return false
	}
	if path == "c" && !c.exportedByC(c.behindDot(d.Primary.Span)) {
		// A variable of this name is as common as the package.
		return false
	}
	d.Primary.Text = "this file does not import the package `" + path + "`"
	d.Notes = []string{"`" + path + "` is a package that comes with cb, and a file uses a package only when the file itself imports it"}
	d.Fixes = c.importFix(path)
	return true
}

// knownOtherwise completes the message on a name that stands where a package is
// expected, when the file does import the package that is meant: under another name,
// or for its initialization only.
func (c *checker) knownOtherwise(d *diag.Diagnostic, name string) bool {
	at := map[int]int{}
	for _, im := range c.imports {
		at[im.At] = im.Package
	}
	root := c.tree.Node(c.tree.Files[c.file].Root)
	for i := 0; i < c.tree.ListLen(root.A); i++ {
		decl := c.tree.Node(c.tree.ListAt(root.A, i))
		if decl.Kind != syntax.NodeImportDecl {
			continue
		}
		for j := 0; j < c.tree.ListLen(decl.A); j++ {
			spec := c.tree.ListAt(decl.A, j)
			s := c.tree.Node(spec)
			pkg, found := at[c.span(s.B).Start]
			if !found || s.Flag&syntax.FlagDot != 0 {
				continue
			}
			p := c.info.Packages[pkg]
			if p.Name != name && dirName(p.Path) != name {
				continue
			}
			known := p.Name
			if s.A != 0 {
				known = c.tree.Name(s.A)
			}
			switch {
			case known == name:
				continue // the name is the import's, and something else is wrong
			case known == "_":
				d.Primary.Text = "this file imports `" + p.Path + "` for its initialization only"
				d.Related = append(d.Related, diag.Label{Span: c.span(s.A), Text: "the name `_` says that nothing of the package is used here"})
				d.Notes = []string{"an import that is named `_` runs the `init` functions of the package and gives the file no name for it"}
				d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(s.A).Start, End: c.span(s.B).Start}, Replacement: "", Text: "import the package under its name"}}
				if p.Name != name {
					// Named after its directory, which is not the name of the package.
					d.Fixes = []diag.Fix{}
					d.Help = []string{"import the package without the `_`, and write `" + p.Name + "`, the name in its package clause"}
				}
			default:
				d.Primary.Text = "this file knows the package `" + p.Path + "` as `" + known + "`"
				d.Related = append(d.Related, diag.Label{Span: c.span(s.B), Text: "imported here" + pick(s.A != 0, ", under the name `"+known+"`", "; its package clause names it `"+known+"`")})
				d.Notes = []string{"an import is known by the name in the package clause of the package, unless the import gives it another; the directory it lives in is not its name"}
				d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: known, Text: "use the name the file knows it by"}}
				// The import is of use: the one mistake has this one message.
				if q := c.scopes[c.home()].names[known]; q != 0 && c.info.Objects[q].Kind == ObjPackage {
					c.info.Objects[q].Used = true
				}
			}
			return true
		}
	}
	return false
}

// methodElsewhere reports a method whose receiver is a type of another package.
func (c *checker) methodElsewhere(fi int32, base int32, q int32) {
	decl := c.tree.Node(c.info.Funcs[fi].Decl)
	recv := c.tree.Node(decl.D)
	written := c.text(base)
	c.qualify(base)
	if c.refusedName[base] {
		return // the package has no such name, or does not export it
	}
	obj := c.lookup(c.tree.Name(base))
	o := c.info.Objects[obj]
	if o.Kind != ObjType {
		c.notAType(base, obj)
		return
	}
	p := c.info.Packages[c.info.Objects[q].Imported]
	name := c.tree.Name(decl.A)
	param := "x"
	if recv.A != 0 && c.tree.Name(recv.A) != "_" {
		param = c.tree.Name(recv.A)
	}
	own := "My" + o.Name
	// For a type with type parameters, a function or a type over it declares them
	// as the type does.
	list, taken := c.asDeclared(obj, written)
	d := diag.Diagnostic{
		Code:    diag.MethodOnOtherPackage,
		Message: "a method cannot be declared on `" + written + "`, a type of another package",
		Primary: diag.Label{Span: c.span(base), Text: "`" + o.Name + "` is declared in package `" + p.Path + "`"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here, and its methods are declared in the same package"}},
		Notes:   []string{"if a package could add methods to the types of another, it could change what those types do in all of the program, and two packages could give one type two methods of one name"},
		Help: []string{
			"write a function that takes the value: `func " + name + list + "(" + param + " " + taken + ", ...)`",
			"or declare a type of this package over it, `type " + own + list + " " + taken + "`, and declare the method on `" + own + "`; a value converts between the two where the conversion is written",
		},
	}
	if o.Ident == 0 {
		// A type that the compiler puts into its package: there is no declaration to show.
		own = "My" + strings.ToUpper(o.Name[:1]) + o.Name[1:]
		d.Primary.Text = "`" + o.Name + "` is a type of package `" + p.Path + "`, which is part of cb"
		d.Related = []diag.Label{}
		d.Help[1] = "or declare a type of this package over it, `type " + own + " " + written + "`, and declare the method on `" + own + "`; a value converts between the two where the conversion is written"
	}
	c.report(d)
}

// methodThroughAlias reports a method whose receiver is a name of this package, declared
// with `=`, for a type of another package: the method would be one of that type.
func (c *checker) methodThroughAlias(fi int32, base int32, alias int32, named types.Type) {
	T := &c.info.Types
	decl := c.tree.Node(c.info.Funcs[fi].Decl)
	recv := c.tree.Node(decl.D)
	a := c.info.Objects[alias]
	real := c.typeName(named)
	p := c.info.Packages[T.Package(named)]
	name := c.tree.Name(decl.A)
	param := "x"
	if recv.A != 0 && c.tree.Name(recv.A) != "_" {
		param = c.tree.Name(recv.A)
	}
	d := diag.Diagnostic{
		Code:    diag.MethodOnOtherPackage,
		Message: "a method cannot be declared on `" + a.Name + "`, which is another name for `" + real + "`, a type of another package",
		Primary: diag.Label{Span: c.span(base), Text: "`" + real + "` is declared in package `" + p.Path + "`"},
		Related: []diag.Label{{Span: c.span(a.Ident), Text: "declared here with `=`: `" + a.Name + "` is `" + real + "` itself, not a type of this package"}},
		Notes:   []string{"if a package could add methods to the types of another, it could change what those types do in all of the program, and two packages could give one type two methods of one name"},
		Help: []string{
			"write a function that takes the value: `func " + name + "(" + param + " " + a.Name + ", ...)`",
			"or make `" + a.Name + "` a type of this package: declare it without the `=`, as `type " + a.Name + " " + real + "`, and the method is its own; a value converts between the two where the conversion is written",
		},
	}
	if at := T.Decl(named); at != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(at).A), Text: "`" + real + "` is declared here, and its methods are declared in the same package"})
	}
	c.report(d)
}

// asWritten returns the name of an object as the file being checked writes it: a name of
// another package comes with the name the file knows that package by.
func (c *checker) asWritten(obj int32) string {
	o := c.info.Objects[obj]
	if o.Ident == 0 || o.Pkg == c.at || len(c.fileScopes) == 0 {
		return o.Name
	}
	names := c.scopes[c.home()].names
	for _, name := range sortedNames(names) {
		if q := c.info.Objects[names[name]]; q.Kind == ObjPackage && q.Imported == o.Pkg {
			return name + "." + o.Name
		}
	}
	return c.info.Packages[o.Pkg].Name + "." + o.Name
}

// foreign reports whether an object is declared by another package than the one
// being checked.
func (c *checker) foreign(obj int32) bool {
	o := c.info.Objects[obj]
	return o.Ident != 0 && o.Pkg != c.at
}

// from makes the file of a node the one that messages are written for: the checks that
// run when every function was looked at report what they find in any file of the
// program, and name types and places as that file does.
func (c *checker) from(node int32) {
	if node != 0 && len(c.fileScopes) > 0 {
		c.enterFile(c.fileOf(node))
	}
}

// twins adds, to a message on a value of the wrong type, that the two types have one
// name and are declared by two packages: read without their packages they look like
// one type. passed says that the value is an argument and no function literal: one
// that is written there takes what the type of the parameter says (see shapeLit).
func (c *checker) twins(d *diag.Diagnostic, found types.Type, target types.Type, passed bool) bool {
	T := &c.info.Types
	if found != types.Invalid && target != types.Invalid {
		if at, apart := T.ReadsApart(found, target); apart && at >= 0 {
			// The parameter of an instance that its template writes with a type
			// parameter: lent for reading, which no type says in so many words.
			sig := T.Underlying(target)
			if T.Kind(sig) == types.KindOptional {
				sig = T.Underlying(T.Elem(sig))
			}
			held := "`" + c.typeName(T.At(sig, at)) + "`"
			d.Notes = append(d.Notes,
				"the two types are written alike, and they are two types: a function of the type that is expected only reads the "+held+" it is given, and never calls it; a function of the type that was found may call it",
				"the type that is expected comes from a function with type parameters, which declares this parameter with a type parameter: code that is written for every type calls no value of such a type, and holds every function it is given to the same",
			)
			if passed {
				d.Help = append(d.Help, "a function that only reads the "+held+" it is given is written as a function literal where it is passed: there it is of the type that is expected")
			}
			d.Help = append(d.Help, "a function that calls the "+held+" it is given is used where the code is written for "+held+" itself, without a type parameter")
			return true
		}
	}
	// An instance of a type is told from another by its type arguments, as a type
	// without a name is by its parts.
	unnamed := found != types.Invalid && target != types.Invalid && (T.Kind(found) != types.KindNamed || T.Origin(found) != types.Invalid) && (T.Kind(target) != types.KindNamed || T.Origin(target) != types.Invalid)
	if unnamed && found != target && c.typeName(found) == c.typeName(target) {
		if a, b := c.heldPair(found, target); T.Kind(T.Underlying(a)) == types.KindFunc && T.Kind(T.Underlying(b)) == types.KindFunc && !T.SameLending(T.Underlying(a), T.Underlying(b)) {
			// A function with type parameters lends the place that holds the value,
			// whatever its type is, which no type that a program writes says.
			i, how := c.apartAt(T.Underlying(a), T.Underlying(b))
			if how&types.LendsPlace != 0 {
				note, help := c.placeApart(T.Underlying(a), T.Underlying(b), i, "a function of the type that was found", "a function of the type that is expected")
				d.Notes = append(d.Notes, note)
				d.Help = append(d.Help, help)
				return true
			}
			held := "`" + c.typeName(c.info.lentValue(T.Underlying(b), i)) + "`"
			d.Notes = append(d.Notes,
				"the two types are written alike, and they are two types: where the result is declared with a type parameter, the function lends the place that holds the whole "+held+", which can be given another value there",
				"a function whose result is declared as "+held+" lends no such place: "+c.lentInstead(c.info.lentValue(T.Underlying(b), i)),
			)
			if T.Lends(T.Underlying(b), i)&types.LendsWhole != 0 {
				d.Help = append(d.Help, "a function that declares its result with a type parameter lends such a place for every type: `func pick[E any](xs []E, i int) E from xs { return xs[i] }`, passed as `pick["+c.typeName(c.info.lentValue(T.Underlying(b), i))+"]`")
			} else {
				d.Help = append(d.Help, "a function that is declared for "+held+" itself, without a type parameter, is of the type that is written")
			}
			return true
		}
		// Two types without a name that are written alike: what tells them apart is
		// a name in them that is not exported, which belongs to the package that
		// wrote it.
		if name, a, b := c.toldApart(found, target); name != "" {
			d.Notes = append(d.Notes, "the two types are written alike, and they are two types: `"+name+"` is not exported, so it is one name in package `"+c.info.Packages[a].Path+"` and another in package `"+c.info.Packages[b].Path+"`")
			d.Help = append(d.Help, "give the type a name in one package, export it, and use that name in both")
			return true
		}
		if T.HoldsReading(found) != T.HoldsReading(target) || T.HoldsReading(target) {
			// The mark of a parameter that an instance only reads, deeper in the
			// types than the function type that is compared.
			d.Notes = append(d.Notes,
				"the two types are written alike, and they are two types: in one of them a function type has a parameter that the function only reads and never calls, and in the other the function may call it",
				"a function type gets such a parameter from a function with type parameters that writes the parameter with a type parameter: code that is written for every type calls no value of such a type; no type that a program writes says so",
			)
			return true
		}
		return false
	}
	if found == types.Invalid || target == types.Invalid || T.Kind(found) != types.KindNamed || T.Kind(target) != types.KindNamed {
		return false
	}
	a, b := T.Package(found), T.Package(target)
	if a < 0 || b < 0 || a == b || T.Name(found) != T.Name(target) {
		return false
	}
	name := T.Name(found)
	d.Notes = append(d.Notes, "both types are named `"+name+"`, and they are two types: one is declared by package `"+c.info.Packages[a].Path+"`, the other by package `"+c.info.Packages[b].Path+"`")
	for _, t := range []types.Type{found, target} {
		if decl := T.Decl(t); decl != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(decl).A), Text: "`" + c.typeName(t) + "` is declared here"})
		}
	}
	return true
}

// toldApart finds, in two types without a name that are written alike, a name that is not
// exported and belongs to one package in the first and to another in the second: the
// name, and the two packages. It looks at the fields of structs and at the methods of
// interfaces, and through the types that are built from one type.
func (c *checker) toldApart(x types.Type, y types.Type) (string, int32, int32) {
	T := &c.info.Types
	for depth := 0; depth < 8; depth++ {
		if T.Kind(x) != T.Kind(y) || T.Kind(x) == types.KindNamed {
			return "", 0, 0
		}
		switch T.Kind(x) {
		case types.KindStruct:
			if T.NumFields(x) != T.NumFields(y) {
				return "", 0, 0
			}
			for i := 0; i < T.NumFields(x); i++ {
				f, g := T.Field(x, i), T.Field(y, i)
				if f.Name == g.Name && !types.Exported(f.Name) && f.Pkg != g.Pkg {
					return f.Name, f.Pkg, g.Pkg
				}
			}
			return "", 0, 0
		case types.KindInterface:
			if T.NumIMethods(x) != T.NumIMethods(y) {
				return "", 0, 0
			}
			for i := 0; i < T.NumIMethods(x); i++ {
				f, g := T.IMethod(x, i), T.IMethod(y, i)
				if f.Name == g.Name && !types.Exported(f.Name) && f.Pkg != g.Pkg {
					return f.Name, f.Pkg, g.Pkg
				}
			}
			return "", 0, 0
		case types.KindSlice, types.KindArray, types.KindPointer, types.KindShared, types.KindOptional, types.KindChan:
			x, y = T.Elem(x), T.Elem(y)
		default:
			return "", 0, 0
		}
	}
	return "", 0, 0
}

// fieldDecl returns where a field that a selection found is declared, a node, or 0.
func (c *checker) fieldDecl(t types.Type, sel types.Selection, name string) int32 {
	T := &c.info.Types
	for i := 0; i+1 < len(sel.Path); i++ {
		t = T.Field(t, int(sel.Path[i])).Type
		if T.Points(t) {
			t = T.Elem(t)
		}
	}
	if T.Kind(t) != types.KindNamed || T.Decl(t) == 0 {
		return 0
	}
	body := c.tree.Node(T.Decl(t)).B
	if c.tree.Node(body).Kind != syntax.NodeStructType {
		return 0
	}
	fields := c.tree.Node(body).A
	for i := 0; i < c.tree.ListLen(fields); i++ {
		f := c.tree.Node(c.tree.ListAt(fields, i))
		for k := 0; k < c.tree.ListLen(f.A); k++ {
			if ident := c.tree.ListAt(f.A, k); c.tree.Name(ident) == name {
				return ident
			}
		}
	}
	return 0
}
