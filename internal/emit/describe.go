package emit

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// What a debugger is told of the variables of a program and of their types.
//
// Every variable has a slot of its own in the frame, or is a place of the caller that came as
// an address. So where it is can be said once, at the start of the function, and is right in
// every line of it. In a build with -O LLVM follows a variable by itself once its slot is gone.
// What is said changes no instruction of the program.
//
// A variable belongs to the block that declares it, so that two of one name are told apart.
//
// The types are written as C lays them out, which every debugger reads: a struct by its
// fields, a slice as its pointer, its length and its capacity. Each has the name that the
// program gives it, and the formatters of `cb debug` go by these names. A type is described
// once, and only where a variable that is described has it, or an interface value may hold it.

// scopes says, for the function being emitted, which blocks of it declare something.
type scopes struct {
	spans  []source.Span // as in mir.Func.Scopes
	around []int         // the block around each one, or -1
	holds  []bool        // whether a variable is declared in it, and in no block inside of it
	nodes  []string      // its node, once something asked for it
}

// scoped prepares the blocks of the function being emitted.
func (e *emitter) scoped() scopes {
	out := scopes{spans: e.f.Scopes, around: []int{}, holds: make([]bool, len(e.f.Scopes)), nodes: make([]string, len(e.f.Scopes))}
	for i, span := range out.spans {
		around := i - 1
		for around >= 0 && out.spans[around].End <= span.Start {
			around = out.around[around]
		}
		out.around = append(out.around, around)
	}
	return out
}

// scopeAt returns the innermost block that holds a place, or -1 where that is the function.
func (s scopes) scopeAt(at int) int {
	i := sort.Search(len(s.spans), func(i int) bool { return s.spans[i].Start > at }) - 1
	for i >= 0 && s.spans[i].End <= at {
		i = s.around[i]
	}
	return i
}

// scopeNode returns the node of a block: that of the innermost block around it that declares
// something, or of the function.
func (e *emitter) scopeNode(i int) string {
	for i >= 0 && !e.lines.scopes.holds[i] {
		i = e.lines.scopes.around[i]
	}
	if i < 0 {
		return e.lines.scope
	}
	if at := e.lines.scopes.nodes[i]; at != "" {
		return at
	}
	start := e.lines.scopes.spans[i].Start
	_, line, column := e.stands(start)
	text := "distinct !DILexicalBlock(scope: " + e.scopeNode(e.lines.scopes.around[i]) + ", file: " + e.fileNode(e.fileName(start))
	at := e.node(text + ", line: " + strconv.Itoa(line) + ", column: " + strconv.Itoa(column) + ")")
	e.lines.scopes.nodes[i] = at
	return at
}

// raises is the function that every panic goes through. A debugger stops there, and says what the panic says.
const raises = "runtime.raise"

// describes reports whether the variables of the function being emitted are described: not
// those of the package `runtime`, which no program names, nor of what the compiler made.
func (e *emitter) describes() bool {
	return !e.unplaced() && !e.f.Made && (e.f.Pkg != e.flight.held || e.f.Name == raises)
}

// named reports whether a local is a variable that the program gave a name.
func named(l mir.Local) bool {
	return l.Name != "" && l.Name != "_" && l.Kind != mir.LocalTemp
}

// followed is how many variables, times the blocks of the function, are described in a build with -O. LLVM follows each
// variable through each block there, and in a long function with thousands of both that took as long as all the rest.
// The parameters come first, and then the variables in the order in which they are declared.
const followed = 500000

// variables says where the variables of the function being emitted are. It is called once all of
// them have their place, and before the first statement: what it finds says which blocks the
// statements belong to.
func (e *emitter) variables() {
	if !e.describes() {
		return
	}
	at, said := make([]int, len(e.f.Locals)), 0
	for i, l := range e.f.Locals {
		at[i] = -1
		if !named(l) || said*len(e.f.Blocks) > followed && !e.opts.Whole {
			continue
		}
		said++
		place := l.Span.Start
		if l.Block.End > l.Block.Start {
			place = l.Block.Start
		}
		at[i] = place
		if within := e.lines.scopes.scopeAt(place); within >= 0 {
			e.lines.scopes.holds[within] = true
		}
	}
	argument := map[int32]int{}
	for k, local := range e.f.Params {
		if k >= int(e.f.Captures) {
			argument[local] = k + 1 - int(e.f.Captures)
		}
	}
	for i, l := range e.f.Locals {
		if at[i] < 0 {
			continue
		}
		where, kind, through := e.addr[i], e.typeNode(l.Type), ""
		if e.direct[i] != "" {
			where = e.direct[i]
		} else if l.Ref { // the slot holds the address of the place
			kind = e.referenceNode(l.Type)
			if e.opts.Whole {
				through = "DW_OP_deref"
			}
		}
		declared := l.Span.Start
		if l.Span == e.f.Span {
			declared = at[i] // no name declares it
		}
		_, line, column := e.stands(declared)
		scope := e.scopeNode(e.lines.scopes.scopeAt(at[i]))
		text := "!DILocalVariable(name: " + llvmir.String(l.Name)
		if n, ok := argument[int32(i)]; ok {
			text += ", arg: " + strconv.Itoa(n)
		}
		node := e.node(text + ", scope: " + scope + ", file: " + e.fileNode(e.fileName(l.Span.Start)) + ", line: " + strconv.Itoa(line) + ", type: " + kind + ")")
		here := e.node("!DILocation(line: " + strconv.Itoa(line) + ", column: " + strconv.Itoa(column) + ", scope: " + scope + ")")
		e.head = append(e.head, "  #dbg_declare(ptr "+where+", "+node+", !DIExpression("+through+"), "+here+")")
	}
}

// globalNode returns what the definition of a package variable ends with.
func (e *emitter) globalNode(g mir.Global) string {
	if !e.lines.wanted || e.p.Packages[g.Pkg].Held {
		return ""
	}
	parts := strings.Split(g.Name, ".")
	_, line, _ := e.p.File.Where(g.Span.Start)
	file := e.fileNode(e.fileName(g.Span.Start))
	text := "distinct !DIGlobalVariable(name: " + llvmir.String(parts[len(parts)-1]) + ", linkageName: " + llvmir.String(g.Name) + ", scope: " + unitNode + ", file: " + file
	node := e.node(text + ", line: " + strconv.Itoa(line) + ", type: " + e.typeNode(g.Type) + ", isLocal: true, isDefinition: true)")
	at := e.node("!DIGlobalVariableExpression(var: " + node + ", expr: !DIExpression())")
	e.lines.globals = append(e.lines.globals, at)
	return ", !dbg " + at
}

// ---- Types

// typeNode returns the node of a type.
func (e *emitter) typeNode(t types.Type) string {
	if at, ok := e.lines.types[t]; ok {
		return at
	}
	T := e.p.Types
	at := e.node("") // a type may hold itself
	e.lines.types[t] = at
	name := "name: " + llvmir.String(T.String(t)) + ", "
	u := T.Underlying(t)
	text := ""
	switch kind := T.Kind(u); {
	case kind == types.KindStruct:
		text = e.row(name, t, e.fieldsOf(u))
	case kind == types.KindEnum:
		text = e.enumeration(name, u)
	case kind == types.KindInterface:
		text = e.choice(name, u)
	case t != u:
		text = e.aliased(name, e.typeNode(u))
	case kind == types.KindOptional || kind == types.KindResult:
		text = e.choice(name, u)
	default:
		text = e.plainType(name, u)
	}
	number, _ := strconv.Atoi(at[1:])
	e.lines.nodes[number] = text
	return at
}

// bits returns a number of bytes in bits, as a text.
func bits(bytes int64) string {
	return strconv.FormatInt(8*bytes, 10)
}

// A part of a type as it lies in memory: a field of a struct or of a union.
type member struct {
	name string
	node string
	size int64
	at   int64
}

// composite returns a struct or a union of parts.
func (e *emitter) composite(tag string, name string, size int64, parts []member) string {
	list := []string{}
	for _, p := range parts {
		offset := ""
		if p.at > 0 {
			offset = ", offset: " + bits(p.at)
		}
		list = append(list, e.node("!DIDerivedType(tag: DW_TAG_member, name: "+llvmir.String(p.name)+", baseType: "+p.node+", size: "+bits(p.size)+offset+")"))
	}
	return "distinct !DICompositeType(tag: " + tag + ", " + name + "size: " + bits(size) + ", elements: " + e.node("!{"+strings.Join(list, ", ")+"}") + ")"
}

// row returns a struct of the size of a type.
func (e *emitter) row(name string, t types.Type, parts []member) string {
	return e.composite("DW_TAG_structure_type", name, e.p.Types.Size(t, e.layout), parts)
}

// fieldsOf returns the fields of a struct.
func (e *emitter) fieldsOf(u types.Type) []member {
	T := e.p.Types
	parts := []member{}
	for i := 0; i < T.NumFields(u); i++ {
		f := T.Field(u, i)
		parts = append(parts, member{name: f.Name, node: e.typeNode(f.Type), size: T.Size(f.Type, e.layout), at: T.Offset(u, i, e.layout)})
	}
	return parts
}

// enumeration returns a closed enum with its members.
func (e *emitter) enumeration(name string, u types.Type) string {
	T := e.p.Types
	list := []string{}
	for _, m := range T.EnumMembers(u) {
		value, unsigned := strconv.FormatInt(m.Value, 10), ""
		if T.IsUnsigned(T.Elem(u)) {
			value, unsigned = strconv.FormatUint(uint64(m.Value), 10), ", isUnsigned: true"
		}
		list = append(list, e.node("!DIEnumerator(name: "+llvmir.String(m.Name)+", value: "+value+unsigned+")"))
	}
	return "!DICompositeType(tag: DW_TAG_enumeration_type, " + name + "baseType: " + e.typeNode(T.Elem(u)) + ", size: " + bits(T.Size(u, e.layout)) + ", elements: " + e.node("!{"+strings.Join(list, ", ")+"}") + ")"
}

// choice returns a value with alternatives: an optional, a result, a union or an interface value.
func (e *emitter) choice(name string, u types.Type) string {
	T := e.p.Types
	word := e.layout.Pointer
	switch {
	case T.IsDynamic(u):
		return e.row(name, u, []member{
			{name: "table", node: e.tableNode(), size: word, at: 0},
			{name: "data", node: e.pointerNode("null"), size: word, at: word},
		})
	case T.Kind(u) == types.KindOptional && e.dense(u):
		held := T.Elem(u)
		return e.row(name, u, []member{{name: "value", node: e.typeNode(held), size: T.Size(held, e.layout), at: 0}})
	case T.Kind(u) == types.KindOptional:
		held := T.Elem(u)
		size, align := T.Size(held, e.layout), T.Align(held, e.layout)
		parts := []member{{name: "some", node: e.typeNode(types.Bool), size: 1, at: 0}}
		if size > 0 {
			parts = append(parts, member{name: "value", node: e.typeNode(held), size: size, at: align})
		}
		return e.row(name, u, parts)
	}
	size, align := T.Payload(u, e.layout)
	tags, parts := []string{}, []member{}
	for alt := 0; alt < mir.Alternatives(T, u); alt++ {
		held := mir.Holds(T, u, alt)
		shown := mir.AltName(T, u, alt)
		tags = append(tags, e.node("!DIEnumerator(name: "+llvmir.String(shown)+", value: "+strconv.Itoa(alt)+")"))
		if T.Size(held, e.layout) > 0 {
			parts = append(parts, member{name: shown, node: e.typeNode(held), size: T.Size(held, e.layout), at: 0})
		}
	}
	tag := e.node("!DICompositeType(tag: DW_TAG_enumeration_type, baseType: " + e.typeNode(types.Uint8) + ", size: 8, elements: " + e.node("!{"+strings.Join(tags, ", ")+"}") + ")")
	room := e.node(e.composite("DW_TAG_union_type", "", size, parts))
	return e.row(name, u, []member{{name: "is", node: tag, size: 1, at: 0}, {name: "held", node: room, size: size, at: align}})
}

// pointerNode returns the node of a pointer to what a node describes, `null` for bytes of any type.
func (e *emitter) pointerNode(to string) string {
	return e.node("!DIDerivedType(tag: DW_TAG_pointer_type, baseType: " + to + ", size: " + bits(e.layout.Pointer) + ")")
}

// codeNode returns the node of the address of a function. The debugger finds its name.
func (e *emitter) codeNode() string {
	return e.pointerNode(signatureNode)
}

// tableNode returns the node of the address of a method table, which begins with the descriptor of
// the type of the value, and with how the value is held (see rtir.TableHead).
func (e *emitter) tableNode() string {
	if e.lines.table != "" {
		return e.lines.table
	}
	word, number, any := e.layout.Pointer, e.typeNode(types.Int64), e.pointerNode("null")
	descriptor := e.node(e.composite("DW_TAG_structure_type", "name: \"type descriptor\", ", 32+4*word, []member{
		{name: "number", node: number, size: 8, at: 0},
		{name: "size", node: number, size: 8, at: 8},
		{name: "align", node: number, size: 8, at: 16},
		{name: "equal", node: any, size: word, at: 24},
		{name: "hash", node: any, size: word, at: 24 + word},
		{name: "free", node: any, size: word, at: 24 + 2*word},
		{name: "name", node: e.pointerNode(e.typeNode(types.Uint8)), size: word, at: 24 + 3*word},
		{name: "length", node: number, size: 8, at: 24 + 4*word},
	}))
	table := e.node(e.composite("DW_TAG_structure_type", "name: \"method table\", ", 8+word, []member{
		{name: "type", node: e.pointerNode(descriptor), size: word, at: 0},
		{name: "boxed", node: number, size: 8, at: word},
	}))
	e.lines.table = e.pointerNode(table)
	return e.lines.table
}

// referenceNode returns the node of a place of a type that is known by its address. The variable itself is said to be
// that place, read through the slot, and its type has a `&` in its name. In a build with -O LLVM would lose all of
// the place past its first word so. There the slot holds a reference as C++ has them: a debugger shows what is there
// too, with its address, and `p.x` names a field of it.
func (e *emitter) referenceNode(t types.Type) string {
	if at, ok := e.lines.references[t]; ok {
		return at
	}
	text := "!DIDerivedType(tag: DW_TAG_reference_type, baseType: " + e.typeNode(t) + ", size: " + bits(e.layout.Pointer) + ")"
	if e.opts.Whole {
		text = e.aliased("name: "+llvmir.String("&"+e.p.Types.String(t))+", ", e.typeNode(t))
	}
	at := e.node(text)
	e.lines.references[t] = at
	return at
}

// aliased gives what a node describes the name of a type.
func (e *emitter) aliased(name string, node string) string {
	return "!DIDerivedType(tag: DW_TAG_typedef, " + name + "baseType: " + node + ")"
}

// plainType returns a type that is no struct and no value with alternatives.
func (e *emitter) plainType(name string, u types.Type) string {
	T := e.p.Types
	word, number := e.layout.Pointer, ""
	size := T.Size(u, e.layout)
	// A number has its name over that of C's type of the same size, which is the one that a debugger knows:
	// LLDB takes a basic type of the name `int` with 8 bytes for C's `long`, and shows that name.
	basic := func(encoding string, c string) string {
		return e.aliased(name, e.node("!DIBasicType(name: \""+c+"\", size: "+bits(size)+", encoding: "+encoding+")"))
	}
	whole := map[int64]string{1: "signed char", 2: "short", 4: "int", 8: "long"}
	switch T.Kind(u) {
	case types.KindString, types.KindSlice, types.KindMap, types.KindChan, types.KindBorrow:
		number = e.typeNode(types.Int)
	}
	elements := func(elem types.Type) []member {
		return []member{
			{name: "data", node: e.pointerNode(e.typeNode(elem)), size: word, at: 0},
			{name: "len", node: number, size: 8, at: word},
			{name: "cap", node: number, size: 8, at: word + 8},
		}
	}
	switch T.Kind(u) {
	case types.KindBool:
		return "!DIBasicType(" + name + "size: 8, encoding: DW_ATE_boolean)"
	case types.KindInt, types.KindInt8, types.KindInt16, types.KindInt32, types.KindInt64:
		if size == 1 {
			return basic("DW_ATE_signed_char", whole[size])
		}
		return basic("DW_ATE_signed", whole[size])
	case types.KindUint, types.KindUint8, types.KindUint16, types.KindUint32, types.KindUint64, types.KindUintptr:
		if size == 1 {
			return basic("DW_ATE_unsigned_char", "unsigned char")
		}
		return basic("DW_ATE_unsigned", "unsigned "+whole[size])
	case types.KindFloat32:
		return basic("DW_ATE_float", "float")
	case types.KindFloat64:
		return basic("DW_ATE_float", "double")
	case types.KindString:
		return e.row(name, u, []member{
			{name: "data", node: e.pointerNode(e.typeNode(types.Uint8)), size: word, at: 0},
			{name: "len", node: number, size: 8, at: word},
			{name: "shared", node: e.pointerNode("null"), size: word, at: word + 8},
		})
	case types.KindSlice:
		return e.row(name, u, elements(T.Elem(u)))
	case types.KindArray:
		count := e.node("!{" + e.node("!DISubrange(count: "+strconv.FormatInt(T.Len(u), 10)+")") + "}")
		return e.aliased(name, e.node("!DICompositeType(tag: DW_TAG_array_type, baseType: "+e.typeNode(T.Elem(u))+", size: "+bits(size)+", elements: "+count+")"))
	case types.KindMap:
		return e.row(name, u, []member{{name: "table", node: e.pointerNode(e.entriesNode(u, number)), size: word, at: 0}})
	case types.KindChan:
		return e.row(name, u, []member{{name: "channel", node: e.pointerNode(e.channelNode(u, number)), size: word, at: 0}})
	case types.KindPointer, types.KindShared:
		return e.aliased(name, e.pointerNode(e.typeNode(T.Elem(u))))
	case types.KindRaw:
		switch elem := T.Elem(u); {
		case T.IsCFunc(u):
			return e.aliased(name, e.codeNode())
		case elem == types.Invalid:
			return e.aliased(name, e.pointerNode("null"))
		default:
			return e.aliased(name, e.pointerNode(e.typeNode(elem)))
		}
	case types.KindBorrow:
		if T.HoldsBits(u) {
			return e.aliased(name, e.typeNode(T.Elem(u)))
		}
		return e.aliased(name, e.pointerNode(e.typeNode(T.Elem(u))))
	case types.KindFunc:
		return e.row(name, u, []member{
			{name: "code", node: e.codeNode(), size: word, at: 0},
			{name: "captured", node: e.pointerNode("null"), size: word, at: word},
		})
	case types.KindTuple:
		parts, at := []member{}, int64(0)
		for i := 0; i < T.Count(u); i++ {
			part := T.At(u, i)
			align := T.Align(part, e.layout)
			at = (at + align - 1) / align * align
			parts = append(parts, member{name: "v" + strconv.Itoa(i), node: e.typeNode(part), size: T.Size(part, e.layout), at: at})
			at += T.Size(part, e.layout)
		}
		return e.row(name, u, parts)
	}
	return e.row(name, u, []member{})
}

// entriesNode returns the node of the header of a map: see the package rtir, which says what
// its fields and those of an entry are.
func (e *emitter) entriesNode(u types.Type, number string) string {
	T := e.p.Types
	key, value, word := T.Key(u), T.Elem(u), e.layout.Pointer
	place := func(at int64, t types.Type) int64 {
		align := T.Align(t, e.layout)
		return (at + align - 1) / align * align
	}
	keyAt := place(8, key)
	valueAt := place(keyAt+T.Size(key, e.layout), value)
	align := max(8, T.Align(key, e.layout), T.Align(value, e.layout))
	size := (valueAt + T.Size(value, e.layout) + align - 1) / align * align
	entry := e.node(e.composite("DW_TAG_structure_type", "", size, []member{
		{name: "hash", node: e.typeNode(types.Uint64), size: 8, at: 0},
		{name: "key", node: e.typeNode(key), size: T.Size(key, e.layout), at: keyAt},
		{name: "value", node: e.typeNode(value), size: T.Size(value, e.layout), at: valueAt},
	}))
	return e.node(e.composite("DW_TAG_structure_type", "", 2*word+32, []member{
		{name: "entries", node: e.pointerNode(entry), size: word, at: 0},
		{name: "index", node: e.pointerNode(number), size: word, at: word},
		{name: "used", node: number, size: 8, at: 2 * word},
		{name: "live", node: number, size: 8, at: 2*word + 8},
		{name: "cap", node: number, size: 8, at: 2*word + 16},
		{name: "first", node: number, size: 8, at: 2*word + 24},
	}))
}

// channelNode returns the node of the record of a channel, which is a `channel` of the package
// `runtime`, as far as a formatter reads it.
func (e *emitter) channelNode(u types.Type, number string) string {
	word := e.layout.Pointer
	return e.node(e.composite("DW_TAG_structure_type", "", 48+word, []member{
		{name: "closed", node: e.typeNode(types.Bool), size: 1, at: 4},
		{name: "room", node: number, size: 8, at: 16},
		{name: "count", node: number, size: 8, at: 24},
		{name: "out", node: number, size: 8, at: 40},
		{name: "ring", node: e.pointerNode(e.typeNode(e.p.Types.Elem(u))), size: word, at: 48},
	}))
}

// some returns the node of a struct of the package `runtime` with the fields that a debugger reads, where
// they are. The others would lead to half of the package.
func (e *emitter) some(name string, t types.Type, fields []string, more []member) string {
	T := e.p.Types
	u := T.Underlying(t)
	parts := more
	for _, field := range fields {
		for i := 0; i < T.NumFields(u); i++ {
			f := T.Field(u, i)
			if f.Name != field {
				continue
			}
			node := e.pointerNode("null")
			if T.Kind(T.Underlying(f.Type)) != types.KindRaw || field == "waitsAt" {
				node = e.typeNode(f.Type)
			}
			parts = append(parts, member{name: field, node: node, size: T.Size(f.Type, e.layout), at: T.Offset(u, i, e.layout)})
		}
	}
	if len(parts) != len(fields)+len(more) {
		broken("a field of the package `runtime` that a debugger is told of, and that is not there")
	}
	return e.node(e.composite("DW_TAG_structure_type", "name: "+llvmir.String(name)+", ", T.Size(t, e.layout), parts))
}

// schedule returns the node of the type of the storage of the scheduler, or nothing for a program without
// one. The plug in of lldb/comeback.py finds the goroutines by it. The storage itself is not described: an
// editor would list it among the variables of the program. The function that finds the record of a goroutine
// names the types of both.
func (e *emitter) schedule() string {
	T := e.p.Types
	for _, f := range e.p.Funcs {
		if f.Name != "runtime.routineAt" {
			continue
		}
		routine := e.some("goroutine", T.Elem(T.Underlying(f.Locals[f.Results[0]].Type)),
			[]string{"sp", "number", "run", "state", "waitsTo", "waitsAt"}, []member{})
		stack := member{name: "stack", node: e.pointerNode(e.stackNode(routine)), size: e.layout.Pointer}
		scheduler := T.Elem(T.Underlying(f.Locals[f.Params[0]].Type))
		u := T.Underlying(scheduler)
		for i := 0; i < T.NumFields(u); i++ {
			if T.Field(u, i).Name == "region" {
				stack.at = T.Offset(u, i, e.layout)
			}
		}
		return e.some(rtir.ScheduleName, scheduler, []string{"used", "main"}, []member{stack})
	}
	return ""
}

// stackNode returns the node of the stack of a goroutine, whose topmost bytes are its record.
func (e *emitter) stackNode(routine string) string {
	return e.node(e.composite("DW_TAG_structure_type", "name: \"stack\", ", e.on.Stack, []member{
		{name: "record", node: routine, size: rtir.StackRecord, at: e.on.Stack - rtir.StackRecord},
	}))
}
