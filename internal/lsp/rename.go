package lsp

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/meaning"
	"github.com/comeback-lang/comeback/internal/repair"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// unnamable returns why a thing keeps its name, or nothing.
func (s *Server) unnamable(u unit, thing meaning.Thing) string {
	name := "`" + thing.Name + "`"
	switch {
	case diag.Failed(u.open.Diags):
		return "the program has errors, so `cb` cannot tell what a new name would do to it"
	case thing.Held:
		return name + " is declared in a package that comes with `cb`"
	case thing.Kind == meaning.Failure:
		return "`err` is the name that every such block has for the error"
	case thing.Kind == meaning.Predeclared || thing.Ident == 0:
		return name + " is no name of this program"
	case thing.Kind == meaning.Func && (thing.Name == "main" || thing.Name == "init"):
		return "`" + thing.Name + "` has its name from the language: a program begins there"
	case thing.Kind == meaning.Method && thing.Name == "cleanup":
		return "`cleanup` has its name from the language: it is called where a value ends"
	}
	return ""
}

// rename returns the changes that give a thing another name, or why there are none. What the change makes of the
// program is checked first: it has to be as right as before, and each name has to stand for what it stood for.
func (s *Server) rename(at int, thing int32, name string) (json.Value, string) {
	u := s.units[at]
	t := u.names.Things[thing]
	if why := s.unnamable(u, t); why != "" {
		return json.Nothing(), why
	}
	if why := unfit(name); why != "" {
		return json.Nothing(), why
	}
	if name == t.Name {
		return s.edit([]change{}), ""
	}
	uses, units := []use{}, []unit{}
	for _, one := range s.together(u, thing) {
		all := s.everywhere(at, one)
		if all.wrong != "" {
			return json.Nothing(), "`" + s.shown(all.wrong) + "` names it as well, and has errors of its own"
		}
		for _, use := range all.uses {
			uses = append(uses, use)
		}
		units = append(units, all.units...)
	}
	changes, texts := []change{}, s.texts()
	for _, use := range uses {
		c := change{path: use.path, where: use.where, span: use.span, text: name}
		known := false
		for _, have := range changes {
			known = known || have.path == c.path && have.span == c.span
		}
		if !known {
			changes = append(changes, c)
		}
	}
	edits := []repair.Edit{}
	for _, c := range changes {
		edits = append(edits, repair.Edit{Path: c.path, Span: c.span, Replacement: c.text})
	}
	step := []repair.Change{{Edits: edits}}
	for _, path := range repair.Files(step) {
		text, err := texts.Read(path)
		if err != nil {
			return json.Nothing(), "`" + s.shown(path) + "` cannot be read"
		}
		texts = texts.With(path, repair.Apply(path, text, step))
	}
	trial := Server{opts: s.opts, docs: []doc{}, units: []unit{}, published: []published{}, wide: s.wide}
	trial.opts.Texts = texts
	seen := map[string]bool{}
	for _, before := range units {
		if seen[before.key] {
			continue
		}
		seen[before.key] = true
		after := trial.checked(before)
		for _, d := range after.open.Diags {
			if !d.Warning {
				return json.Nothing(), "with the name `" + name + "` the program would not be right: " + d.Message
			}
		}
		if !sameNames(before.names, after.names) {
			return json.Nothing(), "with the name `" + name + "` something else in the program would be named by it, or by the name that it hides"
		}
	}
	return s.edit(changes), ""
}

// unfit returns why a text is no name that a thing can have.
func unfit(name string) string {
	file := source.New("", name)
	toks, diags := syntax.Lex(file)
	if len(diags) > 0 || len(toks) == 0 || toks[0].Kind != syntax.Ident || toks[0].Span != (source.Span{Start: 0, End: len(name)}) {
		return "`" + strings.ReplaceAll(name, "`", "") + "` is not a name: a name has letters, digits and `_`, begins with no digit, and is no word of the language"
	}
	if name == "_" {
		return "`_` names nothing: it stands where a value is not used"
	}
	return ""
}

// together returns the things that have one name by the rules of the language: a method, the methods that interfaces ask
// for which its type implements, and those of all other types that implement one of these.
func (s *Server) together(u unit, thing int32) []int32 {
	out := []int32{thing}
	t := u.names.Things[thing]
	if t.Kind != meaning.Method {
		return out
	}
	asked, had := []int32{}, []int32{} // methods of interfaces, and of types
	for i, one := range u.names.Things {
		if one.Kind == meaning.Method && one.Name == t.Name {
			if owner(u, one) == types.Invalid {
				asked = append(asked, int32(i))
			} else {
				had = append(had, int32(i))
			}
		}
	}
	in := map[int32]bool{thing: true}
	for more := true; more; {
		more = false
		for _, a := range asked {
			for _, h := range had {
				if in[a] == in[h] || !asks(u, u.names.Things[a], owner(u, u.names.Things[h])) {
					continue
				}
				for _, one := range []int32{a, h} {
					if !in[one] {
						in[one], more = true, true
						out = append(out, one)
					}
				}
			}
		}
	}
	return out
}

// owner returns the type that a method belongs to, or Invalid for one that an interface asks for.
func owner(u unit, t meaning.Thing) types.Type {
	if t.Object != 0 {
		if f := u.open.Info.Objects[t.Object].Func; f >= 0 {
			if recv := u.open.Info.Funcs[f].Recv; recv != 0 {
				return u.open.Info.Objects[recv].Type
			}
		}
	}
	return types.Invalid
}

// asks reports whether a type implements an interface that has a method which is declared at a place.
func asks(u unit, method meaning.Thing, of types.Type) bool {
	T := u.open.Info.Types
	for i := 0; i < T.NumTypes(); i++ {
		t := types.Type(i)
		if T.Kind(t) != types.KindInterface {
			continue
		}
		for k := 0; k < T.NumIMethods(t); k++ {
			f := T.IMethod(t, k).Func
			if f < 0 || int(f) >= len(u.open.Info.Funcs) {
				continue
			}
			if d := u.open.Info.Funcs[f].Decl; d != 0 && u.open.Tree.Node(d).A == method.Ident && T.Implements(of, t).Kind == types.NoFlaw {
				return true
			}
		}
	}
	return false
}

// sameNames reports whether the names of a program stand for the same things in the same places after a change that
// gave some of them another text.
func sameNames(before meaning.Table, after meaning.Table) bool {
	if len(before.Names) != len(after.Names) {
		return false
	}
	there, back := map[int32]int32{}, map[int32]int32{}
	for i, n := range before.Names {
		m := after.Names[i]
		to, known := there[n.Thing]
		from, reached := back[m.Thing]
		if known && to != m.Thing || reached && from != n.Thing {
			return false
		}
		there[n.Thing], back[m.Thing] = m.Thing, n.Thing
	}
	return true
}
