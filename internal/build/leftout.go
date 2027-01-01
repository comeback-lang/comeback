package build

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
)

// leftOut looks, when the checker found names that nothing declares, at the files of
// the directory that are no part of the build: the files of the package that the
// command line did not name, its tests, and the files whose names take them out of the
// package. Where one of them declares such a name, the mistake is not in the program's
// text but in what was built, and one message says so for all the names: where the
// first of them is used, which file declares it, and what to do. The same is said of
// a program without `main` when a file that was not named has it.
//
// A file of another target is not looked at here: forOtherTargets has seen to it where
// the build is the directory, and where it is the files that were named, the name or the
// line of such a file says that it was left out on purpose.
func leftOut(prog load.Program, diags []diag.Diagnostic, on target.Target) []diag.Diagnostic {
	if prog.Target < 0 || prog.Target >= len(prog.Packages) {
		return diags
	}
	undefined := false
	for _, d := range diags {
		if (d.Code == diag.Undefined || d.Code == diag.MissingMain) && !d.Unlocated {
			undefined = true
		}
	}
	if !undefined {
		return diags
	}
	pkg := prog.Packages[prog.Target]
	parts := prog.File.Parts()
	built := map[string]bool{}
	names := []string{}
	for _, f := range pkg.Files {
		if f >= 0 && f < len(parts) {
			built[filepath.Base(parts[f].Path)] = true
			names = append(names, filepath.Base(parts[f].Path))
		}
	}
	declared := declaredOutside(prog, pkg, built, on)
	if len(declared) == 0 {
		return diags
	}

	// One message for each file that was left out: the first name it declares is
	// shown where it is used, and the others are listed.
	out := []diag.Diagnostic{}
	at := map[string]int{}
	files := []string{}
	more := map[string][]string{}
	seen := map[string]bool{}
	for _, d := range diags {
		name := ""
		if where, found := declared["main"]; found && d.Code == diag.MissingMain && !isTest(where) && !isHidden(where) {
			// The function the program starts in is in a file that was not named.
			d.Notes = append(d.Notes, "`main` is declared in `"+where+"`, "+whyOutside(where, names))
			d.Help = []string{"a package is every file of its directory: name the directory, `" + pkg.Dir + "`, in place of the files"}
			out = append(out, d)
			continue
		}
		if d.Code == diag.Undefined && !d.Unlocated {
			name = prog.File.Slice(d.Primary.Span)
		}
		where, found := declared[name]
		if !found {
			out = append(out, d)
			continue
		}
		if _, known := at[where]; !known {
			at[where] = len(out)
			files = append(files, where)
			seen[name] = true
			help := "a package is every file of its directory: name the directory, `" + pkg.Dir + "`, in place of the files"
			switch {
			case isTest(where):
				help = "move the declaration to a file of the program, or keep its use in the tests"
			case isHidden(where):
				help = "give the file a name that starts with a letter, or move the declaration to a file of the package"
			}
			out = append(out, diag.Diagnostic{
				Code:    diag.Undefined,
				Message: d.Message,
				Primary: diag.Label{Span: d.Primary.Span, Text: "no file of this build declares `" + name + "`"},
				Notes:   []string{"`" + name + "` is declared in `" + where + "`, " + whyOutside(where, names)},
				Help:    []string{help},
			})
			continue
		}
		if !seen[name] {
			seen[name] = true
			list := more[where]
			list = append(list, name)
			more[where] = list
		}
	}
	for _, where := range files {
		list := more[where]
		if len(list) == 0 {
			continue
		}
		d := out[at[where]]
		d.Notes = append(d.Notes, "the same goes for "+countOf(len(list), "more name")+" that `"+where+"` declares: "+quoted(list))
		out[at[where]] = d
	}
	return out
}

// declaredOutside returns, for every package level name that a file of the directory
// outside the build declares, the name of that file. A file with another package
// clause, and one that cannot be read, declares nothing here.
//
// The files of the package that were not named count only when the directory is one
// package: when no name is declared by two of its files, those of the build included.
// A directory of programs that have nothing to do with each other, each in a file of
// its own, is built file by file, and a name that one of them lacks is not explained
// by what another one happens to declare.
func declaredOutside(prog load.Program, pkg load.Package, built map[string]bool, on target.Target) map[string]string {
	declared := map[string]string{}
	entries, err := host.ListDir(pkg.Dir)
	if err != nil {
		return declared
	}
	files := []string{}
	for _, e := range entries {
		if !e.Dir && strings.HasSuffix(e.Name, Extension) && !built[e.Name] {
			files = append(files, e.Name)
		}
	}
	sort.Strings(files)

	// The names of the build itself, to tell a package from files that only share
	// a directory.
	owner := map[string]string{}
	onePackage := true
	parts := prog.File.Parts()
	for _, f := range pkg.Files {
		if f < 0 || f >= len(parts) {
			continue
		}
		part := source.New(parts[f].Path, parts[f].Text)
		for _, n := range topLevelNames(part, pkg.Name) {
			owner[n] = filepath.Base(part.Path)
		}
	}
	plain := map[string]string{}
	for _, name := range files {
		if !onePackage && !isTest(name) && !isHidden(name) {
			continue // what the files that were not named declare explains nothing
		}
		text, err := prog.Texts.Read(filepath.Join(pkg.Dir, name))
		if err != nil {
			continue
		}
		if load.WhyLeftOut(name, text, on) != "" {
			continue
		}
		for _, n := range topLevelNames(source.New(name, text), pkg.Name) {
			if isTest(name) || isHidden(name) {
				if _, known := declared[n]; !known {
					declared[n] = name
				}
				continue
			}
			if _, twice := owner[n]; twice {
				onePackage = false
			}
			owner[n] = name
			plain[n] = name
		}
	}
	if onePackage {
		// A name of a file that was not named explains more than one of a test.
		for n, where := range plain {
			declared[n] = where
		}
	}
	return declared
}

func setOf(list []string) map[string]bool {
	names := map[string]bool{}
	for _, n := range list {
		names[n] = true
	}
	return names
}

// share reports whether two sets have a name in common.
func share(a map[string]bool, b map[string]bool) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for n := range a {
		if b[n] {
			return true
		}
	}
	return false
}

// topLevelNames returns the names that a file declares at package level, when it is a
// file of the package: constants, variables, types, the members of enums, and
// functions, `main` included.
func topLevelNames(file source.File, pkg string) []string {
	toks, _ := syntax.Lex(file)
	tree, _ := syntax.Parse(file, toks)
	return namesAtTop(tree, pkg)
}

// namesAtTop returns the names that topLevelNames returns, of a file that was parsed.
func namesAtTop(tree syntax.Tree, pkg string) []string {
	names := []string{}
	if tree.Package == 0 || tree.Name(tree.Package) != pkg {
		return names
	}
	root := tree.Node(tree.Root)
	for i := 0; i < tree.ListLen(root.A); i++ {
		decl := tree.Node(tree.ListAt(root.A, i))
		switch decl.Kind {
		case syntax.NodeConstDecl, syntax.NodeVarDecl:
			for j := 0; j < tree.ListLen(decl.A); j++ {
				spec := tree.Node(tree.ListAt(decl.A, j))
				for k := 0; k < tree.ListLen(spec.A); k++ {
					names = append(names, tree.Name(tree.ListAt(spec.A, k)))
				}
			}
		case syntax.NodeTypeDecl:
			for j := 0; j < tree.ListLen(decl.A); j++ {
				spec := tree.Node(tree.ListAt(decl.A, j))
				names = append(names, tree.Name(spec.A))
				if of := tree.Node(spec.B); of.Kind == syntax.NodeEnumType {
					for k := 0; k < tree.ListLen(of.B); k++ {
						member := tree.Node(tree.ListAt(of.B, k))
						for m := 0; m < tree.ListLen(member.A); m++ {
							names = append(names, tree.Name(tree.ListAt(member.A, m)))
						}
					}
				}
			}
		case syntax.NodeFuncDecl:
			if decl.D == 0 && decl.A != 0 && tree.Name(decl.A) != "init" {
				names = append(names, tree.Name(decl.A))
			}
		}
	}
	kept := []string{}
	for _, n := range names {
		if n != "_" && n != "" {
			kept = append(kept, n)
		}
	}
	return kept
}

// whyOutside says why a file of the directory is no part of the build.
func whyOutside(file string, built []string) string {
	switch {
	case isTest(file):
		return "a test of the package: a file that ends in `_test" + Extension + "` is built by `cb test` only, and the program cannot use what it declares"
	case isHidden(file):
		return "which is no part of the package: a file whose name starts with `_` or `.` is left out of every build"
	}
	return "a file of the same package that was not named: the build is made of " + quoted(built) + " only"
}

func isTest(file string) bool {
	return strings.HasSuffix(file, "_test"+Extension)
}

func isHidden(file string) bool {
	return strings.HasPrefix(file, "_") || strings.HasPrefix(file, ".")
}

// quoted writes a list of names for a message: `a`, `b` and `c`, and a count for what
// is past the fourth.
func quoted(names []string) string {
	shown := []string{}
	for i, name := range names {
		if i == 4 {
			break
		}
		shown = append(shown, "`"+name+"`")
	}
	rest := len(names) - len(shown)
	switch {
	case rest > 0:
		return strings.Join(shown, ", ") + " and " + strconv.Itoa(rest) + " more"
	case len(shown) > 1:
		return strings.Join(shown[:len(shown)-1], ", ") + " and " + shown[len(shown)-1]
	}
	return strings.Join(shown, "")
}

func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}
