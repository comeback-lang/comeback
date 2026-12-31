package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
)

// A message names a type as the file knows it, and a change that it offers often writes that name into the program: a
// conversion, or the type of a result. The name of a type cannot be written everywhere. Another package may not export it,
// the file may not import that package, and a variable with the same name may hide it. Such a change would not compile, so it
// is no change to apply: the help says what stands in the way.

// typesWritten sees to the changes that a diagnostic offers, and to the calls that its helps show, where they write the name
// of a type that means something else at that place, or nothing.
func (c *checker) typesWritten(d *diag.Diagnostic) {
	if c.current < 0 || len(c.fileScopes) == 0 || (len(d.Help) == 0 && len(d.Fixes) == 0) {
		return
	}
	said, fixes := []string{}, []diag.Fix{}
	say := func(why string) {
		if !listed(said, why) {
			said = append(said, why)
		}
	}
	for _, help := range d.Help {
		for i, code := range strings.Split(help, "`") {
			if i%2 == 0 {
				continue
			}
			for _, name := range namesIn(code) {
				if why, _ := c.outOfReach(name); why != "" && strings.Contains(code, name+"(") && !c.pointedAt(d, name) {
					say(why)
				}
			}
		}
	}
	for _, fix := range d.Fixes {
		there := namesIn(c.tree.File.Slice(fix.Span))
		found, shown := false, true
		for _, name := range namesIn(fix.Replacement) {
			if listed(there, name) {
				continue
			}
			if why, can := c.outOfReach(name); why != "" {
				found, shown = true, shown && can
				say(why)
			}
		}
		if !found {
			fixes = append(fixes, fix)
		} else if shown {
			d.Help = append(d.Help, fix.Text+": `"+fix.Replacement+"`")
		}
	}
	d.Fixes = fixes
	d.Help = append(d.Help, said...)
}

// pointedAt reports whether a name is in the parts of the program that a diagnostic points at: its helps may speak of that.
func (c *checker) pointedAt(d *diag.Diagnostic, name string) bool {
	if listed(namesIn(c.tree.File.Slice(d.Primary.Span)), name) {
		return true
	}
	for _, label := range d.Related {
		if listed(namesIn(c.tree.File.Slice(label.Span)), name) {
			return true
		}
	}
	return false
}

// outOfReach says why the name of a type cannot be written where the checker is, or nothing. A change that writes it can
// still be shown where the program can be made to know the name.
func (c *checker) outOfReach(name string) (string, bool) {
	of, member, qualified := strings.Cut(name, ".")
	if !qualified {
		meant, now := c.scopes[c.pkg].names[name], c.lookup(name)
		if meant == 0 {
			meant = c.scopes[c.universe].names[name]
		}
		if !c.isType(meant) || now == 0 || c.isType(now) {
			return "", true
		}
		return "the `" + name + "` that is meant is the type, which the " + c.hiddenBy(now) + " `" + name + "` hides here: give that another name first", true
	}
	for pkg, shown := range c.info.Types.Packages() {
		if shown != of || pkg >= len(c.pkgScopes) || int32(pkg) == c.at || !c.isType(c.scopes[c.pkgScopes[pkg]].names[member]) {
			continue
		}
		known := c.scopes[c.home()].names[of]
		imported := known != 0 && c.info.Objects[known].Kind == ObjPackage && c.info.Objects[known].Imported == int32(pkg)
		switch now := c.lookup(of); {
		case !c.exports(int32(pkg), member):
			return "`" + name + "` is not exported by its package, so no other package can write that name: use what package `" + c.info.Packages[pkg].Path + "` exports", false
		case !imported:
			return "this file does not import package `" + of + "` yet: add `import \"" + c.info.Packages[pkg].Path + "\"`", true
		case now != 0 && now != known:
			return "the `" + of + "` that is meant is the package, which the " + c.hiddenBy(now) + " `" + of + "` hides here: give that another name first", true
		}
		return "", true
	}
	return "", true
}

// isType reports whether an object is a type, one with type parameters too.
func (c *checker) isType(obj int32) bool {
	return obj != 0 && (c.info.Objects[obj].Kind == ObjType || c.info.Objects[obj].Kind == ObjGeneric)
}

// namesIn returns the names that a piece of code writes, one of a package with the package in front. What stands behind
// another dot is a member of something, and no name of its own.
func namesIn(code string) []string {
	out := []string{}
	for at := 0; at < len(code); {
		if !partOfName(code[at]) {
			at++
			continue
		}
		end := at
		for end < len(code) && partOfName(code[end]) {
			end++
		}
		if end+1 < len(code) && code[end] == '.' && partOfName(code[end+1]) {
			for end++; end < len(code) && partOfName(code[end]); end++ {
			}
		}
		if at == 0 || code[at-1] != '.' {
			out = append(out, code[at:end])
		}
		at = end
	}
	return out
}

// listed reports whether a list has a text.
func listed(list []string, text string) bool {
	for _, one := range list {
		if one == text {
			return true
		}
	}
	return false
}
