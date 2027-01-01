package lsp

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/meaning"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// longest is how many lines of a declaration are shown.
const longest = 16

// about returns what the editor shows of a name, in Markdown: the declaration of the thing, what is written above it,
// and what cb knows of its value at this place.
func (s *Server) about(u unit, n meaning.Name) string {
	thing := u.names.Things[n.Thing]
	code, line := declaration(u, thing, n)
	out := "```comeback\n" + code + "\n```"
	if line >= 0 {
		if doc := above(u.open.File.Part(thing.At.Start).Text, line); doc != "" {
			out += "\n\n" + doc
		}
	}
	for _, fact := range facts(u, thing, n) {
		out += "\n\n" + fact
	}
	return out
}

// declaration returns the text that declares a thing, as short as it can be said, and where it begins in its file, or
// -1 where no file of the program has it.
func declaration(u unit, thing meaning.Thing, n meaning.Name) (string, int) {
	tree, info := u.open.Tree, u.open.Info
	object, name := objectOf(u, thing, n), thing.Name
	at := -1
	if thing.Ident != 0 && !thing.Held {
		at = u.open.File.Local(thing.At).Start
	}
	switch thing.Kind {
	case meaning.Func, meaning.Method, meaning.Type:
		for _, d := range tree.Nodes {
			if d.A != thing.Ident || thing.Ident == 0 {
				continue
			}
			switch d.Kind {
			case syntax.NodeFuncDecl:
				end := d.Span.End
				if d.C != 0 {
					end = tree.Node(d.C).Span.Start
				}
				return strings.TrimSpace(tree.File.Text[d.Span.Start:end]), begins(u, d.Span.Start, thing.Held)
			case syntax.NodeMethodSpec:
				return tree.File.Slice(d.Span), begins(u, d.Span.Start, thing.Held)
			case syntax.NodeTypeSpec:
				return "type " + shortened(tree.File.Slice(d.Span)), begins(u, d.Span.Start, thing.Held)
			}
		}
	case meaning.TypeParam:
		return name + " " + info.Types.String(info.Types.ParamConstraint(object.Type)), -1
	case meaning.Const:
		return "const " + name + " " + info.Types.String(object.Type) + " = " + object.Value.String(), at
	case meaning.Field:
		for i, d := range tree.Nodes {
			if d.Kind != syntax.NodeField {
				continue
			}
			for k := 0; k < tree.ListLen(d.A); k++ {
				if tree.ListAt(d.A, k) == thing.Ident {
					return "field " + name + " " + shortened(tree.Text(tree.Node(int32(i)).B)), at
				}
			}
		}
		return "field " + name, at
	case meaning.Var:
		if thing.Type != 0 {
			return name + " " + tree.Text(thing.Type), at
		}
		shown := name + " " + mode(object) + info.Types.String(object.Type)
		if !object.Param {
			shown = "var " + shown
		}
		return shown, at
	case meaning.Failure:
		return "err " + info.Types.String(object.Type), -1
	case meaning.Label:
		return name + ":", -1
	case meaning.Package:
		if object.Imported >= 0 && int(object.Imported) < len(info.Packages) {
			return "import \"" + info.Packages[object.Imported].Path + "\"", -1
		}
	case meaning.Predeclared:
		switch object.Kind {
		case check.ObjType:
			return "type " + name, -1
		case check.ObjConst:
			return "const " + name + " = " + object.Value.String(), -1
		case check.ObjBuiltin:
			return "func " + name, -1
		}
	}
	return name, at
}

// begins returns where a declaration begins in its file, or -1 in a file that cb holds itself.
func begins(u unit, at int, held bool) int {
	if held {
		return -1
	}
	return at - u.open.File.Part(at).Start
}

func shortened(text string) string {
	list := strings.Split(text, "\n")
	if len(list) <= longest {
		return text
	}
	return strings.Join(list[:longest], "\n") + "\n    ..."
}

func objectOf(u unit, thing meaning.Thing, n meaning.Name) check.Object {
	at := n.Object
	if at == 0 {
		at = thing.Object
	}
	return u.open.Info.Objects[at]
}

// mode returns the words that stand between the name of a parameter and its type.
func mode(o check.Object) string {
	switch {
	case o.Param && o.Mode == types.ModeInout && o.Whole:
		return "inout var "
	case o.Param && o.Mode == types.ModeInout:
		return "inout "
	case o.Param && o.Mode == types.ModeSink:
		return "sink "
	}
	return ""
}

// above returns the comment that stands on the lines above a declaration, without its marks.
func above(text string, at int) string {
	list := []string{}
	start := strings.LastIndex(text[:at], "\n") + 1
	for start > 0 {
		before := strings.LastIndex(text[:start-1], "\n") + 1
		line := strings.TrimSpace(text[before : start-1])
		if !strings.HasPrefix(line, "//") || strings.HasPrefix(line, "//cb:") {
			break
		}
		list = append(list, strings.TrimPrefix(strings.TrimPrefix(line, "//"), " "))
		start = before
	}
	out := []string{}
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, list[i])
	}
	return strings.Join(out, "\n")
}

// facts returns what is worth knowing of a value at a place: how it is lent or owned, and what happens to it there.
func facts(u unit, thing meaning.Thing, n meaning.Name) []string {
	out := []string{}
	object, T := objectOf(u, thing, n), u.open.Info.Types
	switch {
	case thing.Kind == meaning.Type && object.Type != types.Invalid && !T.Mentions(object.Type):
		if T.IsCopy(object.Type) {
			return []string{"A value of this type is copied where it is assigned or passed."}
		}
		return []string{"A value of this type has one owner: it is moved where it is assigned or given away, and freed where its owner ends."}
	case thing.Kind != meaning.Var || thing.Object == 0 || object.Type == types.Invalid:
		return out
	}
	copied, name := T.IsCopy(object.Type), "`"+thing.Name+"`"
	switch {
	case object.Param && object.Mode == types.ModeInout && object.Whole:
		out = append(out, "Lent for writing, the variable of the caller itself: the function may also give it another value.")
	case object.Param && object.Mode == types.ModeInout:
		out = append(out, "Lent for writing: what the function writes here is written in the place of the caller.")
	case object.Param && object.Mode == types.ModeSink:
		out = append(out, "Given to the function, which owns it from here on.")
	case object.Param && !copied && !T.Mentions(object.Type):
		out = append(out, "Lent for reading: it belongs to the caller, and the function neither changes it nor gives it away.")
	case object.Borrow:
		out = append(out, "A borrow: "+name+" stands for a place that something else owns.")
	case object.Window:
		out = append(out, "A part of a slice that something else owns.")
	case !copied && !object.Param && object.Func >= 0:
		out = append(out, "Owns its value, which is freed where "+name+" ends, unless it is given away before.")
	}
	out = append(out, happens(u, thing, n)...)
	return out
}

// happens returns what the program does with a variable at one of the places that name it.
func happens(u unit, thing meaning.Thing, n meaning.Name) []string {
	for _, f := range u.open.Lowered.Funcs {
		if n.Span.Start < f.Span.Start || n.Span.Start >= f.Span.End {
			continue
		}
		for _, m := range moves(u, f) {
			if m.of == thing.At && m.span.Start == n.Span.Start {
				if m.part {
					return []string{"A part of it is given away here."}
				}
				return []string{"Given away here."}
			}
		}
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != mir.StmtBorrow || s.Base.Global || s.Dest.Global || f.Locals[s.Base.Root].Span != thing.At || s.Span.Start > n.Span.Start || s.Span.End < n.Span.End {
					continue
				}
				to := f.Locals[s.Dest.Root]
				if to.Name == "" {
					continue
				}
				how := "Lent for reading"
				if s.Mut {
					how = "Lent for writing"
				}
				if last := lastUse(u, to.Span); last > 0 {
					return []string{how + " to `" + to.Name + "`, until that is used for the last time in line " + strconv.Itoa(last) + "."}
				}
			}
			for _, a := range block.Term.Args {
				if a.Pass == mir.PassInout && !a.Value.Place.Global && a.Value.Reads() && f.Locals[a.Value.Place.Root].Span == thing.At && a.Value.Span.Start <= n.Span.Start && a.Value.Span.End >= n.Span.End {
					return []string{"Lent for writing until the call returns."}
				}
			}
		}
	}
	return []string{}
}

// lastUse returns the line of the last place that names what is declared at a place.
func lastUse(u unit, declared source.Span) int {
	for i, t := range u.names.Things {
		if t.At == declared && i > 0 {
			uses := u.names.Uses(int32(i))
			if len(uses) == 0 {
				return 0
			}
			_, line, _ := u.open.File.Where(uses[len(uses)-1].Span.Start)
			return line
		}
	}
	return 0
}

// gone is a value that is moved: the place that names it, and where the variable is declared.
type gone struct {
	span source.Span
	of   source.Span
	part bool
}

// moves returns the places where a function gives away what a variable of its own holds, or a part of it.
func moves(u unit, f mir.Func) []gone {
	out, T := []gone{}, u.open.Info.Types
	list := []mir.Operand{}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign {
				list = append(list, s.A, s.B)
				list = append(list, s.Args...)
			}
		}
		list = append(list, block.Term.A)
		for _, a := range block.Term.Args {
			list = append(list, a.Value)
		}
	}
	for _, o := range list {
		if o.Kind != mir.OperandMove || o.Place.Global || o.Span.End == 0 {
			continue
		}
		if local := f.Locals[o.Place.Root]; local.Name != "" && !local.Ref && !T.IsCopy(o.Type) {
			out = append(out, gone{span: o.Span, of: local.Span, part: len(o.Place.Proj) > 0})
		}
	}
	return out
}

// inlays says which hints the editor shows between the words of a program.
type inlays struct {
	moved bool
	freed bool
}

// inlay is one mark, and where it stands in its file.
type inlay struct {
	at    int
	value json.Value
}

// inlayHints returns the marks for a part of a file: `moved` behind what is given away, and at the end of a block, or
// behind a `return`, what is freed there.
func (s *Server) inlayHints(p place, part json.Value) json.Value {
	u, text := s.units[p.unit], s.docs[p.doc].text
	span, is := text.spanOf(part, s.wide)
	if !is {
		span = source.Span{Start: 0, End: len(text.text)}
	}
	// A hint may stand behind the last character of a line, which not every editor counts in.
	for span.End < len(text.text) && text.text[span.End] != '\n' {
		span.End++
	}
	found, seen := []inlay{}, map[int]bool{}
	add := func(at int, label string, tip string) {
		at -= p.start
		if at < span.Start || at > span.End || seen[at] {
			return
		}
		seen[at] = true
		found = append(found, inlay{at: at, value: json.New().
			With("position", text.point(at, s.wide)).
			With("label", json.Str(label)).
			With("tooltip", json.Str(tip)).
			With("paddingLeft", json.Flag(true))})
	}
	end := p.start + len(text.text)
	for _, f := range u.open.Lowered.Funcs {
		if f.Span.Start < p.start || f.Span.Start >= end || f.Made {
			continue
		}
		if s.inlay.moved {
			for _, m := range moves(u, f) {
				if !returned(text.text, m.span.Start-p.start) {
					add(m.span.End, "moved", "The value has another owner from here on.")
				}
			}
		}
		if s.inlay.freed {
			for _, block := range f.Blocks {
				names, at := []string{}, source.Span{}
				for _, stmt := range block.Stmts {
					if stmt.Kind != mir.StmtDrop || stmt.Base.Global || len(stmt.Base.Proj) > 0 || f.Locals[stmt.Base.Root].Name == "" {
						continue
					}
					word := text.text[min(max(stmt.Span.Start-p.start, 0), len(text.text)):]
					if !strings.HasPrefix(word, "}") && !strings.HasPrefix(word, "return") {
						continue // a value that is replaced, or what a panic frees on its way
					}
					names, at = append(names, f.Locals[stmt.Base.Root].Name), stmt.Span
				}
				if len(names) == 0 {
					continue
				}
				add(at.End, "frees "+strings.Join(names, ", "), "What these variables own is freed here, unless it was given away on the way.")
			}
		}
	}
	sort.Slice(found, func(i int, k int) bool { return found[i].at < found[k].at })
	list := []json.Value{}
	for _, one := range found {
		list = append(list, one.value)
	}
	return json.List(list)
}

// returned reports whether the statement that a place is in begins with `return`: what is returned is given away as
// the word says.
func returned(text string, at int) bool {
	line := strings.LastIndexAny(text[:at], "\n;{") + 1
	return strings.HasPrefix(strings.TrimLeft(text[line:at], " \t"), "return")
}

// What the tokens of a file can be. The first names are those that the protocol has, and the modifiers from `owner` on
// are of comeback.
var tokenTypes = []string{"namespace", "type", "typeParameter", "parameter", "variable", "property", "function", "method"}

var tokenModifiers = []string{"declaration", "readonly", "defaultLibrary", "owner", "borrow", "moved"}

// tokens returns what each name of a file is. The protocol writes a token as five numbers, its place counted from the
// one before.
func (s *Server) tokens(p place) json.Value {
	u, text := s.units[p.unit], s.docs[p.doc].text
	end, away := p.start+len(text.text), map[int]bool{}
	for _, f := range u.open.Lowered.Funcs {
		if f.Span.Start >= p.start && f.Span.Start < end {
			for _, m := range moves(u, f) {
				if !m.part {
					away[m.span.Start] = true
				}
			}
		}
	}
	data := []json.Value{}
	line, character := 0, 0
	for _, n := range u.names.Names {
		if n.Span.Start < p.start || n.Span.Start >= end {
			continue
		}
		kind, modifiers := tokenOf(u, n, away[n.Span.Start])
		if kind < 0 {
			continue
		}
		atLine, at := text.position(n.Span.Start-p.start, s.wide)
		_, behind := text.position(n.Span.End-p.start, s.wide)
		if atLine != line {
			character = 0
		}
		for _, number := range []int{atLine - line, at - character, behind - at, kind, modifiers} {
			data = append(data, json.Int(number))
		}
		line, character = atLine, at
	}
	return json.New().With("data", json.List(data))
}

func tokenOf(u unit, n meaning.Name, away bool) (int, int) {
	const declares, reads, known, owner, borrow, moved = 1, 2, 4, 8, 16, 32
	thing := u.names.Things[n.Thing]
	object, T, modifiers := objectOf(u, thing, n), u.open.Info.Types, 0
	if n.Declares {
		modifiers |= declares
	}
	if thing.Held {
		modifiers |= known
	}
	switch thing.Kind {
	case meaning.Package:
		return 0, modifiers
	case meaning.Type:
		return 1, modifiers
	case meaning.TypeParam:
		return 2, modifiers
	case meaning.Const:
		return 4, modifiers | reads
	case meaning.Field:
		return 5, modifiers
	case meaning.Func:
		return 6, modifiers
	case meaning.Method:
		return 7, modifiers
	case meaning.Var:
		kind := 4
		if object.Param || thing.Type != 0 {
			kind = 3
		}
		switch {
		case thing.Object == 0 || object.Type == types.Invalid:
		case object.Borrow || object.Window || object.Param && object.Mode == types.ModeInout:
			modifiers |= borrow
		case object.Param && object.Mode != types.ModeSink && !T.IsCopy(object.Type):
			modifiers |= borrow | reads
		case !T.IsCopy(object.Type) && !T.Mentions(object.Type):
			modifiers |= owner
		}
		if away {
			modifiers |= moved
		}
		return kind, modifiers
	case meaning.Predeclared:
		switch object.Kind {
		case check.ObjType:
			return 1, modifiers | known
		case check.ObjBuiltin:
			return 6, modifiers | known
		case check.ObjConst:
			return 4, modifiers | known | reads
		}
	}
	return -1, 0
}

// typeOf returns the declared type that the thing behind a name has, or the thing itself where that is a type.
func typeOf(u unit, n meaning.Name) meaning.Thing {
	thing := u.names.Things[n.Thing]
	if thing.Kind == meaning.Type {
		return thing
	}
	if thing.Object == 0 && n.Object == 0 || thing.Kind != meaning.Var && thing.Kind != meaning.Const && thing.Kind != meaning.Failure {
		return meaning.Thing{}
	}
	T := u.open.Info.Types
	t := objectOf(u, thing, n).Type
	for {
		switch T.Kind(t) {
		case types.KindOptional, types.KindPointer, types.KindShared, types.KindSlice, types.KindArray, types.KindChan, types.KindBorrow:
			t = T.Elem(t)
			continue
		}
		break
	}
	for _, one := range u.names.Things {
		if one.Kind == meaning.Type && one.Object != 0 && T.Origin(u.open.Info.Objects[one.Object].Type) == T.Origin(t) && T.Kind(t) == types.KindNamed {
			return one
		}
	}
	return meaning.Thing{}
}

// symbols returns the declarations of a file, read from its text alone.
func (s *Server) symbols(d doc) json.Value {
	file := source.New(d.path, d.text.text)
	toks, _ := syntax.Lex(file)
	tree, _ := syntax.Parse(file, toks)
	list := []json.Value{}
	add := func(into []json.Value, name string, kind int, whole source.Span, at source.Span, detail string, children []json.Value) []json.Value {
		if name == "" {
			return into
		}
		if !s.nested {
			where := json.New().With("uri", json.Str(d.uri)).With("range", d.text.rangeOf(whole, s.wide))
			into = append(into, json.New().With("name", json.Str(name)).With("kind", json.Int(kind)).With("location", where))
			into = append(into, children...)
			return into
		}
		v := json.New().With("name", json.Str(name))
		if detail != "" {
			v = v.With("detail", json.Str(detail))
		}
		v = v.With("kind", json.Int(kind)).With("range", d.text.rangeOf(whole, s.wide)).With("selectionRange", d.text.rangeOf(at, s.wide))
		if len(children) > 0 {
			v = v.With("children", json.List(children))
		}
		into = append(into, v)
		return into
	}
	const ofMethod, ofField, ofEnum, ofInterface, ofFunction, ofVariable, ofConstant, ofMember, ofStruct, ofType = 6, 8, 10, 11, 12, 13, 14, 22, 23, 26
	root := tree.Node(tree.Root)
	for i := 0; i < tree.ListLen(root.A); i++ {
		decl := tree.Node(tree.ListAt(root.A, i))
		switch decl.Kind {
		case syntax.NodeFuncDecl:
			if decl.A == 0 {
				continue
			}
			name, kind := tree.Name(decl.A), ofFunction
			if decl.D != 0 {
				name, kind = "("+tree.Text(tree.Node(decl.D).B)+") "+name, ofMethod
			}
			list = add(list, name, kind, decl.Span, tree.Node(decl.A).Span, "", []json.Value{})
		case syntax.NodeVarDecl, syntax.NodeConstDecl:
			kind := ofVariable
			if decl.Kind == syntax.NodeConstDecl {
				kind = ofConstant
			}
			for j := 0; j < tree.ListLen(decl.A); j++ {
				spec := tree.Node(tree.ListAt(decl.A, j))
				for k := 0; k < tree.ListLen(spec.A); k++ {
					ident := tree.ListAt(spec.A, k)
					if tree.Name(ident) != "_" {
						list = add(list, tree.Name(ident), kind, spec.Span, tree.Node(ident).Span, "", []json.Value{})
					}
				}
			}
		case syntax.NodeTypeDecl:
			for j := 0; j < tree.ListLen(decl.A); j++ {
				spec := tree.Node(tree.ListAt(decl.A, j))
				body, kind, children := tree.Node(spec.B), ofType, []json.Value{}
				member := func(ident int32, kind int, whole source.Span, detail string) {
					if ident != 0 {
						children = add(children, tree.Name(ident), kind, whole, tree.Node(ident).Span, detail, []json.Value{})
					}
				}
				switch body.Kind {
				case syntax.NodeStructType:
					kind = ofStruct
					for k := 0; k < tree.ListLen(body.A); k++ {
						field := tree.Node(tree.ListAt(body.A, k))
						for at := 0; at < tree.ListLen(field.A); at++ {
							member(tree.ListAt(field.A, at), ofField, field.Span, tree.Text(field.B))
						}
					}
				case syntax.NodeInterfaceType:
					kind = ofInterface
					for k := 0; k < tree.ListLen(body.A); k++ {
						if asked := tree.Node(tree.ListAt(body.A, k)); asked.Kind == syntax.NodeMethodSpec {
							member(asked.A, ofMethod, asked.Span, "")
						}
					}
				case syntax.NodeEnumType:
					kind = ofEnum
					for k := 0; k < tree.ListLen(body.B); k++ {
						one := tree.Node(tree.ListAt(body.B, k))
						for at := 0; at < tree.ListLen(one.A); at++ {
							member(tree.ListAt(one.A, at), ofMember, one.Span, "")
						}
					}
				}
				if spec.A != 0 {
					list = add(list, tree.Name(spec.A), kind, spec.Span, tree.Node(spec.A).Span, "", children)
				}
			}
		}
	}
	return json.List(list)
}
