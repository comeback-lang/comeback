package build

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
)

// forOtherTargets adds to the messages about a name that was not found where a file
// declares it that is not built for the target: the name is there, only not on this
// target, and a name that happens to be spelled like it is no help then. It looks at
// every package of the build, for a name by itself in the package that uses it, for a
// name of an imported package in that package, and for a method in all of them.
func forOtherTargets(prog load.Program, diags []diag.Diagnostic, on target.Target) []diag.Diagnostic {
	some := false
	for _, pkg := range prog.Packages {
		some = some || len(pkg.Left) > 0
	}
	if !some {
		return diags
	}
	out := []diag.Diagnostic{}
	for _, d := range diags {
		if d.Unlocated {
			out = append(out, d)
			continue
		}
		name := prog.File.Slice(d.Primary.Span)
		at := prog.PackageOf(prog.File.Index(d.Primary.Span.Start))
		files := []string{}
		what := "`" + name + "`"
		switch d.Code {
		case diag.Undefined:
			files = leftFiles(prog, at, name)
		case diag.MissingMain:
			name, what = "main", "`main`"
			files = leftFiles(prog, at, name)
		case diag.NotInPackage:
			files = leftFiles(prog, importedAs(prog, d.Primary.Span.Start), name)
		case diag.NoFieldOrMethod:
			// The message starts with the type that has no such name.
			parts := strings.SplitN(d.Message, "`", 3)
			if len(parts) < 3 {
				break
			}
			receiver := strings.TrimPrefix(parts[1], "*")
			receiver = receiver[strings.LastIndex(receiver, ".")+1:]
			what = "the method `" + receiver + "." + name + "`"
			for i := range prog.Packages {
				files = append(files, leftFiles(prog, i, receiver+"."+name)...)
			}
		}
		if len(files) == 0 {
			out = append(out, d)
			continue
		}
		are := "which is not built for " + on.Shown()
		if len(files) > 1 {
			are = "which are not built for " + on.Shown()
		}
		system, _ := on.BuildNames()
		d.Notes = []string{what + " is declared in " + quoted(files) + ", " + are}
		d.Help = []string{"declare it for this target too, in a file for `" + system + "` or in one that is built for every target"}
		d.Fixes = []diag.Fix{}
		out = append(out, d)
	}
	return out
}

// leftFiles returns the files that a package leaves out on the target of the build and
// that declare a name at package level, or a method, written with the name of its type
// before it.
func leftFiles(prog load.Program, at int, name string) []string {
	files := []string{}
	if at < 0 || at >= len(prog.Packages) {
		return files
	}
	pkg := prog.Packages[at]
	for _, f := range pkg.Left {
		text, err := host.ReadSource(filepath.Join(pkg.Dir, f.Name))
		if err != nil {
			continue
		}
		file := source.New(f.Name, text)
		names := topLevelNames(file, pkg.Name)
		if strings.Contains(name, ".") {
			names = methodNames(file, pkg.Name)
		}
		for _, n := range names {
			if n == name {
				files = append(files, f.Name)
				break
			}
		}
	}
	return files
}

// importedAs returns the package that a name of another package is looked for in, given
// where the name starts: after the name of the package and a period.
func importedAs(prog load.Program, at int) int {
	text := prog.File.Text
	end := at
	for end > 0 && (text[end-1] == '.' || text[end-1] == ' ' || text[end-1] == '\t') {
		end--
	}
	start := wordBefore(text, end)
	file := prog.File.Index(at)
	from := prog.PackageOf(file)
	if from < 0 {
		return -1
	}
	for _, imp := range prog.Packages[from].Imports {
		if imp.File != file || imp.Package < 0 {
			continue
		}
		known := prog.Packages[imp.Package].Name
		stop := imp.Span.Start
		for stop > 0 && (text[stop-1] == ' ' || text[stop-1] == '\t') {
			stop--
		}
		if given := text[wordBefore(text, stop):stop]; given != "" && given != "import" {
			known = given
		}
		if known == text[start:end] {
			return imp.Package
		}
	}
	return -1
}

// wordBefore returns where the name that ends at an offset starts.
func wordBefore(text string, end int) int {
	start := end
	for start > 0 && !strings.ContainsRune(" \t\r\n.(){}[],;:=+-*/%&|^!<>\"'`", rune(text[start-1])) {
		start--
	}
	return start
}

// methodNames returns the methods that a file declares, when it is a file of the
// package, each as the name of its type and its own with a period between them.
func methodNames(file source.File, pkg string) []string {
	names := []string{}
	toks, _ := syntax.Lex(file)
	tree, _ := syntax.Parse(file, toks)
	if tree.Package == 0 || tree.Name(tree.Package) != pkg {
		return names
	}
	root := tree.Node(tree.Root)
	for i := 0; i < tree.ListLen(root.A); i++ {
		decl := tree.Node(tree.ListAt(root.A, i))
		if decl.Kind != syntax.NodeFuncDecl || decl.D == 0 || decl.A == 0 {
			continue
		}
		receiver := tree.Node(decl.D).B
		if receiver != 0 && tree.Node(receiver).Kind == syntax.NodeInstance {
			receiver = tree.Node(receiver).A
		}
		if receiver != 0 && tree.Node(receiver).Kind == syntax.NodeIdent {
			names = append(names, tree.Name(receiver)+"."+tree.Name(decl.A))
		}
	}
	return names
}
