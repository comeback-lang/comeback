package lower

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// A header may say of a pointer that the function behind it never returns (see header.Scan.NeverGiven). Where the program
// gives such a pointer a function of its own by name, the function that C gets stops the program where it returns, as
// one does that the header itself declares so. A function that comes there in a variable is not known here.
//
// Nor is one that comes to a pointer by way of an address that the program converts, or counts from the address of a field: what
// the header says there may be about another place, and a function that may return would be ended. A pointer that comeback has
// without the type of its function, as an `unsafe.Pointer`, is given the function as it is.
//
// The pointer is named by the ways that lead to it, as in package header: from a function by its name in C, and from a
// field by the type of the struct and the name of the field, `#12.fail`. A field of a struct type that the program declares
// over one of C has a way for each struct of C that it may be.

// endless finds all such pointers of the headers of the program, by their ways.
func (l *lowerer) endless() {
	info := l.info
	l.nothing, l.alike = map[string]bool{}, map[types.Type][]types.Type{}
	for p, pkg := range info.Packages {
		given := pkg.Of.Scan.NeverGiven()
		if len(given) == 0 {
			continue
		}
		symbols, named := map[string]string{}, map[string]types.Type{}
		for _, f := range info.Funcs {
			if f.Pkg == int32(p) && f.Extern {
				symbols[f.Name] = f.Symbol
			}
		}
		for _, o := range info.Objects {
			if o.Kind == check.ObjType && o.Pkg == int32(p) && o.Type != types.Invalid {
				named[o.Name] = o.Type
			}
		}
		for _, way := range given {
			end := strings.IndexAny(way, ".([*")
			if end < 0 {
				continue
			}
			from, rest := way[:end], way[end:]
			if symbol, is := strings.CutPrefix(from, "="); is {
				from = symbol // the program declares the function by hand
			} else if t, is := named[from]; way[end] == '.' && is {
				from = "#" + strconv.Itoa(int(t))
				l.alikeTo(t)
			} else if symbols[from] != "" {
				from = symbols[from]
			}
			l.nothing[from+rest] = true
		}
	}
	if len(l.alike) == 0 {
		return
	}
	// Another struct of C with the same fields may say less of them.
	for _, o := range info.Objects {
		if o.Kind != check.ObjType || o.Type == types.Invalid || o.Pkg < 0 || info.Packages[o.Pkg].Header == "" {
			continue
		}
		if len(l.alike[info.Types.Underlying(o.Type)]) > 0 {
			l.alikeTo(o.Type)
		}
	}
}

// alikeTo enters a struct type of C among those with the same fields.
func (l *lowerer) alikeTo(t types.Type) {
	u := l.info.Types.Underlying(t)
	for _, other := range l.alike[u] {
		if other == t {
			return
		}
	}
	l.alike[u] = append(l.alike[u], t)
}

// neverComesBack notes that a function named at a node is given for a pointer, if a header says so of that one: also where the
// type of the pointer is written around it, as in `c.Func[func(c.int)](fails)`, and for each element of an array. A function
// with type parameters is lowered once for each list of type arguments, and the pointer may be another one each time.
func (l *lowerer) neverComesBack(node int32, ways []string) {
	if len(l.nothing) == 0 {
		return
	}
	node = l.strip(node)
	if t := l.typeOf(node); l.info.Types.IsRaw(t) && !l.info.Types.IsCFunc(t) {
		return
	}
	n := l.tree.Node(node)
	for n.Kind == syntax.NodeCall && l.callOf(node).Kind == check.CallConversion && l.tree.ListLen(n.B) == 1 {
		node = l.strip(l.tree.ListAt(n.B, 0))
		n = l.tree.Node(node)
	}
	switch n.Kind {
	case syntax.NodeCompositeLit:
		if l.under(l.typeOf(node)) != types.KindArray {
			return
		}
		for i := 0; i < l.tree.ListLen(n.B); i++ {
			e := l.tree.ListAt(n.B, i)
			if l.tree.Node(e).Kind == syntax.NodeKeyValue {
				e = l.tree.Node(e).B
			}
			l.neverComesBack(e, onward(ways, "[]"))
		}
	default:
		is := len(ways) > 0
		for _, way := range ways {
			is = is && l.nothing[way]
		}
		l.never[node] = is
	}
}

// onward returns the ways that go on from others by one step.
func onward(ways []string, step string) []string {
	out := []string{}
	for _, way := range ways {
		out = append(out, way+step)
	}
	return out
}

// beside returns the ways to a pointer that lead to what stands beside its place too: C has more elements of one type behind
// a pointer. Beside a field, or beside the last element of an array, stands something else.
func beside(ways []string) []string {
	for _, way := range ways {
		if strings.HasSuffix(way, "&") {
			return []string{}
		}
	}
	return ways
}

// addressOf returns the ways to the address of a place, by the ways to the place.
func addressOf(ways []string) []string {
	if len(ways) == 0 || !strings.HasSuffix(ways[0], "*") {
		return onward(ways, "&")
	}
	out := []string{}
	for _, way := range ways {
		out = append(out, strings.TrimSuffix(way, "*")) // the pointer that leads there
	}
	return out
}

// behindPointer returns the ways to what a pointer leads to, by the ways to the pointer.
func behindPointer(ways []string) []string {
	if len(ways) == 0 || !strings.HasSuffix(ways[0], "&") {
		return onward(ways, "*")
	}
	out := []string{}
	for _, way := range ways {
		out = append(out, strings.TrimSuffix(way, "&")) // the address of a place
	}
	return out
}

// waysToField returns the ways to a field of a struct type.
func (l *lowerer) waysToField(of types.Type, field string) []string {
	if len(l.nothing) == 0 || of == types.Invalid {
		return []string{}
	}
	T := &l.info.Types
	if at := l.packageOf(of); at >= 0 && l.info.Packages[at].Header != "" {
		return []string{"#" + strconv.Itoa(int(of)) + "." + field}
	}
	out := []string{}
	for _, t := range l.alike[T.Underlying(of)] {
		out = append(out, "#"+strconv.Itoa(int(t))+"."+field)
	}
	return out
}

// packageOf returns the package that declares a type, or -1 for a type without a name.
func (l *lowerer) packageOf(t types.Type) int32 {
	if l.info.Types.Kind(t) != types.KindNamed {
		return -1
	}
	return int32(l.info.Types.Package(t))
}

// waysInC returns the ways to the pointer that an expression names, or to what a pointer leads to that it names, and nothing
// where no header can say anything of it.
func (l *lowerer) waysInC(node int32) []string {
	none := []string{}
	if len(l.nothing) == 0 {
		return none
	}
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		// A named result of a function that C calls.
		o := l.obj(l.info.Ref[node])
		if o.Kind != check.ObjVar || o.Func < 0 {
			return none
		}
		for _, result := range l.info.Funcs[o.Func].Results {
			if result == l.info.Ref[node] {
				return l.waysToResult(l.info.Funcs[o.Func])
			}
		}
	case syntax.NodeSelector:
		if l.info.Sel[node] == 0 {
			return none
		}
		sel := l.selection(l.info.Sel[node])
		if sel.Kind != types.FieldSel {
			return none
		}
		of, path := l.typeOf(n.A), sel.Path
		for i, step := range path {
			if T.Points(T.Underlying(of)) || T.IsRaw(of) {
				of = T.Elem(T.Underlying(of))
			}
			field := T.Field(T.Underlying(of), int(step))
			if i == len(path)-1 {
				return l.waysToField(of, field.Name)
			}
			of = field.Type
		}
	case syntax.NodeIndex:
		if l.under(l.typeOf(n.A)) == types.KindArray {
			return onward(l.waysInC(n.A), "[]")
		}
		over := l.strip(n.A)
		if x := l.tree.Node(over); x.Kind == syntax.NodeCall && l.callOf(over).Kind == check.CallBuiltin && l.callOf(over).Builtin == check.BuiltinSlice {
			return behindPointer(beside(l.waysInC(l.tree.ListAt(x.B, 0))))
		}
	case syntax.NodeUnary:
		if n.Op == syntax.And {
			return l.waysInC(n.A)
		}
		if n.Op == syntax.Mul {
			return behindPointer(l.waysInC(n.A))
		}
	case syntax.NodeCall:
		if l.callOf(node).Kind == check.CallConversion {
			// What a header says holds for a pointer of the type that it declares. A function that the program takes for
			// one of another type has other parameters.
			of := l.converted(node)
			if from, to := l.typeOf(of), l.typeOf(node); T.IsCFunc(from) && T.IsCFunc(to) && T.CSignature(from) == T.CSignature(to) {
				return l.waysInC(of)
			}
			return none
		}
		if l.callOf(node).Kind == check.CallBuiltin {
			switch l.callOf(node).Builtin {
			case check.BuiltinAddr:
				return addressOf(l.waysInC(l.tree.ListAt(n.B, 0)))
			case check.BuiltinAdd:
				if of := l.tree.ListAt(n.B, 0); T.IsRawTyped(l.typeOf(of)) {
					return beside(l.waysInC(of)) // another element of what C has there; without a type, a number of bytes away
				}
			}
			return none
		}
		return onward(l.waysToCalled(n.A), "()")
	}
	return none
}

// converted returns what conversions between raw pointers stand around, or the node itself. They change no address.
func (l *lowerer) converted(node int32) int32 {
	T := &l.info.Types
	for {
		node = l.strip(node)
		n := l.tree.Node(node)
		if n.Kind != syntax.NodeCall || l.callOf(node).Kind != check.CallConversion || l.tree.ListLen(n.B) != 1 {
			return node
		}
		of := l.tree.ListAt(n.B, 0)
		if !T.IsRaw(l.typeOf(node)) || !T.IsRaw(l.typeOf(of)) {
			return node
		}
		node = of
	}
}

// waysToCalled returns the ways to a function of C that a call names: the function itself, or the pointer to it.
func (l *lowerer) waysToCalled(callee int32) []string {
	if len(l.nothing) == 0 {
		return []string{}
	}
	if fi := l.namedFunc(callee); fi >= 0 {
		if f := l.info.Funcs[fi]; (f.Extern || f.Called) && f.Symbol != "" {
			return []string{f.Symbol}
		}
		return []string{}
	}
	return l.waysInC(callee)
}

// waysToArgument returns the ways to the pointer that argument i of a call is given for: one of the function that the call names,
// or a field at any address, which is given its value by the method `Set` (see package header).
func (l *lowerer) waysToArgument(callee check.Func, node int32, i int) []string {
	if callee.Extern || callee.OfC {
		return onward(l.waysToCalled(node), "("+strconv.Itoa(i)+")")
	}
	n := l.tree.Node(l.strip(node))
	if n.Kind == syntax.NodeSelector && callee.Pkg >= 0 && l.info.Packages[callee.Pkg].Header != "" {
		return l.waysInC(n.A)
	}
	return []string{}
}

// waysToResult returns the ways to what a function returns that C calls by a name of its own. No header knows any other one.
func (l *lowerer) waysToResult(f check.Func) []string { return []string{f.Symbol + "()"} }

// codeOf returns the function whose address the name of a function of C stands for: one of the program where the program has it
// for C under the name that the header declares.
func (l *lowerer) codeOf(fi int32) int32 {
	f := l.info.Funcs[fi]
	for at, other := range l.info.Funcs {
		if f.Extern && !f.Called && f.Symbol != "" && other.Called && other.Symbol == f.Symbol {
			return int32(at)
		}
	}
	return fi
}
