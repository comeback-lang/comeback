package build

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/hint"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
)

// neighbor is a file as it is seen from another one of its directory.
type neighbor struct {
	declares map[string]bool // at package level
	writes   map[string]bool // every name in it
	counts   bool            // whether it is a file of the program, or can be built with one
	test     bool
	tree     syntax.Tree
}

// outside returns what the hints have to know of the files that lie in the directories of the program's packages and
// are no part of it: files for another target, tests, and files that were not named.
//
// A file counts only when it can be built into one program with a file of its package, and one of the two names
// something that the other declares. Two files that declare the same name are never built into one: so of a directory in
// which each file is a program of its own no file counts, and a file that several programs are built with does. Of a
// package that is imported every file for another target counts, and no test, which is never built with the program.
func outside(prog load.Program, on target.Target) hint.Outside {
	out := hint.Outside{Names: map[string]bool{}, Varies: map[string]bool{}}
	known := map[string]bool{}
	for _, pkg := range prog.Packages {
		known[pkg.Path] = pkg.Header == ""
	}
	parts := prog.File.Parts()
	for i, pkg := range prog.Packages {
		if pkg.Held || pkg.Builtin || pkg.Header != "" || len(pkg.Files) == 0 {
			continue
		}
		entries, err := prog.Texts.List(pkg.Dir)
		if err != nil {
			continue
		}
		files, built, declared := []neighbor{}, map[string]bool{}, map[string]bool{}
		for _, f := range pkg.Files {
			if f >= 0 && f < len(parts) {
				built[filepath.Base(parts[f].Path)] = true
				file := neighborOf(source.New(parts[f].Path, parts[f].Text), pkg.Name)
				file.counts = true
				files = append(files, file)
				for n := range file.declares {
					declared[n] = true
				}
			}
		}
		for _, e := range entries {
			if e.Dir || !strings.HasSuffix(e.Name, Extension) || built[e.Name] || isHidden(e.Name) || i != prog.Target && isTest(e.Name) {
				continue
			}
			if text, err := prog.Texts.Read(filepath.Join(pkg.Dir, e.Name)); err == nil {
				file := neighborOf(source.New(e.Name, text), pkg.Name)
				file.test, file.counts = isTest(e.Name), i != prog.Target
				files = append(files, file)
			}
		}
		for more := true; more; {
			more = false
			for a := len(built); a < len(files); a++ {
				for b := range files {
					if !files[a].counts && files[b].counts && related(files[a], files[b]) {
						files[a].counts, more = true, true
					}
				}
			}
		}
		for _, file := range files[len(built):] {
			if !file.counts {
				continue
			}
			for n := range file.writes {
				out.Names[n] = true
			}
			for n := range file.declares {
				if declared[n] {
					out.Varies[n] = true
				}
			}
			// A method makes another type of the one it belongs to: with a cleanup it is moved, for one.
			for _, n := range file.tree.Nodes {
				if n.Kind == syntax.NodeFuncDecl && n.D != 0 {
					of := firstName(file.tree, file.tree.Node(n.D).B)
					out.Varies[of] = out.Varies[of] || declared[of]
				}
			}
			if file.test {
				continue
			}
			out.Others = true
			for _, n := range file.tree.Nodes {
				raw := n.Kind == syntax.NodeUnsafe || n.Kind == syntax.NodeFuncDecl && n.Flag&(syntax.FlagExtern|syntax.FlagUnsafe) != 0
				if n.Kind == syntax.NodeImportSpec {
					path := strings.Trim(file.tree.Text(n.B), "\"`")
					raw = path == "unsafe" || !known[path] && !load.IsHeld(path)
				}
				if raw {
					out.Raw, out.RawOwn = true, out.RawOwn || i == prog.Target
				}
			}
		}
	}
	return out
}

// neighborOf reads what a file declares and names.
func neighborOf(file source.File, pkg string) neighbor {
	toks, _ := syntax.Lex(file)
	tree, _ := syntax.Parse(file, toks)
	b := neighbor{declares: setOf(topLevelNames(file, pkg)), writes: map[string]bool{}, tree: tree}
	for _, t := range toks {
		if t.Kind == syntax.Ident && (tree.Package == 0 || t.Span != tree.Node(tree.Package).Span) {
			b.writes[file.Slice(t.Span)] = true
		}
	}
	return b
}

// firstName returns the first name in a part of the text: that of the type in `Pair[A, B]`.
func firstName(tree syntax.Tree, node int32) string {
	if tree.Node(node).Kind == syntax.NodeIdent {
		return tree.Name(node)
	}
	for _, child := range tree.Children(node) {
		if name := firstName(tree, child); name != "" {
			return name
		}
	}
	return ""
}

// related reports whether two files can be built into one program and one names what the other declares.
func related(a neighbor, b neighbor) bool {
	return !share(a.declares, b.declares) && (share(a.declares, b.writes) || share(a.writes, b.declares))
}
