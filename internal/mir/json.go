package mir

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// JSONFormat names the JSON form of MIR, and JSONVersion is its version. The model of
// the ownership rules under proof/ reads this one version and refuses any other, so a
// change to the form changes the version and the reader together.
const (
	JSONFormat  = "comeback-mir"
	JSONVersion = 5
)

// JSON returns a program in the JSON form of MIR, which the model of the ownership rules
// under proof/ reads. The text form is for people and changes for them; this form is a
// contract with that one reader.
//
// Every field of every function, local, block, statement, terminator, place and operand
// is written, whatever its kind, so that a reader can refuse a record that lacks one.
// Every type of the table is written by its structure, at its index, and a type is named
// everywhere else by that index. Nothing of the source text is written: a span is its
// two byte offsets in the program's file. The output depends on nothing but the program,
// so two runs over one program give the same text.
func JSON(p Program) string {
	var b strings.Builder
	b.WriteString("{\"format\":" + quoteJSON(JSONFormat) + ",\"version\":" + strconv.Itoa(JSONVersion))
	b.WriteString(",\"main\":" + itoa(p.Main) + ",\"library\":" + boolJSON(p.Library))
	b.WriteString(",\"start\":" + indicesJSON(p.Start))
	b.WriteString(",\n\"packages\":[")
	for i, pkg := range p.Packages {
		comma(&b, i)
		b.WriteString("{\"prefix\":" + quoteJSON(pkg.Prefix) + ",\"name\":" + quoteJSON(pkg.Name) + ",\"held\":" + boolJSON(pkg.Held) + "}")
	}
	b.WriteString("],\n\"files\":[")
	for i, f := range p.Files {
		comma(&b, i)
		b.WriteString("{\"pkg\":" + itoa(f.Pkg) + ",\"name\":" + quoteJSON(f.Name) + ",\"imports\":[")
		for j, im := range f.Imports {
			comma(&b, j)
			b.WriteString("{\"name\":" + quoteJSON(im.Name) + ",\"pkg\":" + itoa(im.Pkg) + "}")
		}
		b.WriteString("]}")
	}
	b.WriteString("],\n\"globals\":[")
	for i, g := range p.Globals {
		comma(&b, i)
		b.WriteString("{\"pkg\":" + itoa(g.Pkg) + ",\"name\":" + quoteJSON(g.Name) + ",\"type\":" + typeJSON(g.Type) + ",\"span\":" + spanJSON(g.Span) + "}")
	}
	b.WriteString("],\n\"types\":[")
	for i := 0; i < p.Types.NumTypes(); i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n")
		writeTypeJSON(&b, p.Types, types.Type(i))
	}
	b.WriteString("],\n\"funcs\":[")
	for i, f := range p.Funcs {
		comma(&b, i)
		writeFuncJSON(&b, f)
	}
	b.WriteString("]}\n")
	return b.String()
}

// writeTypeJSON writes one entry of the type table: its kind, and what a type of that
// kind is made of.
func writeTypeJSON(b *strings.Builder, t types.Table, x types.Type) {
	kind := t.Kind(x)
	if kind == types.KindParam {
		// The table of a program with generic functions still holds their type
		// parameters, and the types written with them. No function of MIR has a
		// value of such a type: each is lowered for its type arguments, and the
		// verifier refuses a local whose type holds a parameter. So the entry is
		// written as what it is to a reader of MIR, no type of a value.
		kind = types.KindInvalid
	}
	b.WriteString("{\"kind\":" + quoteJSON(typeKindJSON(kind)))
	switch kind {
	case types.KindArray:
		b.WriteString(",\"elem\":" + typeJSON(t.Elem(x)) + ",\"len\":" + strconv.FormatInt(t.Len(x), 10))
	case types.KindSlice, types.KindOptional, types.KindPointer, types.KindShared, types.KindRaw:
		// The element of a raw pointer is the invalid type for `unsafe.Pointer`, and the type of
		// a function for a `c.Func`, which is marked: what lies there is no value.
		b.WriteString(",\"elem\":" + typeJSON(t.Elem(x)))
		if t.IsCFunc(x) {
			b.WriteString(",\"code\":true")
		}
	case types.KindChan:
		b.WriteString(",\"elem\":" + typeJSON(t.Elem(x)) + ",\"dir\":" + quoteJSON(nameOf(chanDirNames, int(t.ChanDir(x)))))
	case types.KindBorrow:
		b.WriteString(",\"elem\":" + typeJSON(t.Elem(x)) + ",\"writes\":" + boolJSON(t.Writes(x)) + ",\"bits\":" + boolJSON(t.HoldsBits(x)))
	case types.KindMap:
		b.WriteString(",\"key\":" + typeJSON(t.Key(x)) + ",\"value\":" + typeJSON(t.Elem(x)))
	case types.KindResult:
		b.WriteString(",\"value\":" + typeJSON(t.Value(x)) + ",\"err\":" + typeJSON(t.Err(x)))
	case types.KindTuple:
		b.WriteString(",\"elems\":[")
		for i := 0; i < t.Count(x); i++ {
			comma(b, i)
			b.WriteString(typeJSON(t.At(x, i)))
		}
		b.WriteString("]")
	case types.KindStruct:
		b.WriteString(",\"cell\":" + boolJSON(t.IsCell(x)) + ",\"fields\":[")
		// A room is written as a cell without fields: what may lie in it is no value that a
		// pass knows of, and nothing here reaches it, moves it or frees it.
		for i := 0; i < t.NumFields(x) && !t.IsRoom(x); i++ {
			comma(b, i)
			fd := t.Field(x, i)
			b.WriteString("{\"name\":" + quoteJSON(fd.Name) + ",\"type\":" + typeJSON(fd.Type) + ",\"embedded\":" + boolJSON(fd.Embedded) + ",\"pkg\":" + itoa(fd.Pkg) + "}")
		}
		b.WriteString("]")
	case types.KindFunc:
		// The marks that make two function types of one signature two types are
		// written with it: `mutating` for a type written `mutating func`, `reads`
		// for a parameter that is lent for reading only (types.Reading), and
		// `borrows` for a result that borrows (types.Borrowing): 0 where it borrows
		// nothing, 1 for the receiver of the method, and i+2 for parameter i.
		b.WriteString(",\"params\":[")
		for i := 0; i < t.Count(x); i++ {
			comma(b, i)
			b.WriteString("{\"type\":" + typeJSON(t.At(x, i)) + ",\"mode\":" + quoteJSON(modeJSON(t.ParamMode(x, i))) + ",\"whole\":" + boolJSON(t.ParamWhole(x, i)) + ",\"reads\":" + boolJSON(t.ParamReads(x, i)) + "}")
		}
		borrows, lends := 0, int(t.Lends(x, 0)&^types.LendsPlace)
		if from, ok := t.SourceAt(x); ok {
			borrows = from.At + 2
			if from.Self {
				lends += 4
			}
		}
		b.WriteString("],\"variadic\":" + boolJSON(t.Variadic(x)) + ",\"results\":" + typeJSON(t.Results(x)))
		b.WriteString(",\"mutating\":" + boolJSON(t.IsMutating(x)) + ",\"borrows\":" + strconv.Itoa(borrows))
		if lends != 0 {
			// How a result borrows that is no function value (types.Lending), and 4 more where
			// the clause names the variable that holds a view.
			b.WriteString(",\"lends\":" + strconv.Itoa(lends))
		}
		writeClauseJSON(b, t, x)
	case types.KindInterface:
		b.WriteString(",\"methods\":[")
		for i := 0; i < t.NumIMethods(x); i++ {
			comma(b, i)
			m := t.IMethod(x, i)
			b.WriteString("{\"name\":" + quoteJSON(m.Name) + ",\"sig\":" + typeJSON(m.Sig) + ",\"mode\":" + quoteJSON(modeJSON(m.Mode)) + ",\"whole\":" + boolJSON(m.Whole) + ",\"pkg\":" + itoa(m.Pkg) + "}")
		}
		b.WriteString("],\"members\":[")
		for i := 0; i < t.NumMembers(x); i++ {
			comma(b, i)
			b.WriteString(typeJSON(t.Member(x, i)))
		}
		b.WriteString("]")
	case types.KindEnum:
		b.WriteString(",\"base\":" + typeJSON(t.EnumBase(x)) + ",\"members\":[")
		for i, m := range t.EnumMembers(x) {
			comma(b, i)
			b.WriteString("{\"name\":" + quoteJSON(m.Name) + ",\"value\":" + strconv.FormatInt(m.Value, 10) + "}")
		}
		b.WriteString("]")
	case types.KindNamed:
		b.WriteString(",\"name\":" + quoteJSON(t.Name(x)) + ",\"pkg\":" + itoa(t.Package(x)) + ",\"underlying\":" + typeJSON(t.Underlying(x)))
		b.WriteString(",\"ofC\":" + strconv.Itoa(int(t.OfC(x))) + ",\"methods\":[")
		for i, m := range t.Methods(x) {
			comma(b, i)
			b.WriteString("{\"name\":" + quoteJSON(m.Name) + ",\"mode\":" + quoteJSON(modeJSON(m.Mode)) + ",\"whole\":" + boolJSON(m.Whole) + ",\"unsafe\":" + boolJSON(m.Unsafe) + ",\"sig\":" + typeJSON(m.Sig) + "}")
		}
		b.WriteString("]")
	}
	b.WriteString("}")
}

// writeClauseJSON writes what `borrows` and `lends` of a function type cannot say, which speak of
// one parameter and one result. It is written where the clause names several, or a field, and
// where the function returns several results: each source, with its parameter counted as
// `borrows` counts it and the path of fields that leads to what is lent, and how each result
// borrows. `borrows` and `lends` then speak of the first of each.
func writeClauseJSON(b *strings.Builder, t types.Table, x types.Type) {
	clause, _ := t.Clause(x)
	plain := len(clause.Sources) <= 1 && len(clause.Lends) <= 1
	for _, s := range clause.Sources {
		plain = plain && len(s.Path) == 0
	}
	if plain {
		return
	}
	b.WriteString(",\"clause\":{\"from\":[")
	for i, s := range clause.Sources {
		comma(b, i)
		b.WriteString("{\"param\":" + strconv.Itoa(s.At+2) + ",\"self\":" + boolJSON(s.Self) + ",\"path\":" + indicesJSON(s.Path))
		if len(s.Only) > 0 {
			b.WriteString(",\"only\":" + indicesJSON(s.Only))
		}
		b.WriteString("}")
	}
	b.WriteString("],\"lends\":[")
	for i, how := range clause.Lends {
		comma(b, i)
		b.WriteString(strconv.Itoa(int(how)))
	}
	b.WriteString("]}")
}

// writeFuncJSON writes one function with every field it has.
func writeFuncJSON(b *strings.Builder, f Func) {
	b.WriteString("\n{\"name\":" + quoteJSON(f.Name) + ",\"pkg\":" + itoa(f.Pkg) + ",\"file\":" + itoa(f.File) + ",\"span\":" + spanJSON(f.Span))
	b.WriteString(",\"params\":" + indicesJSON(f.Params) + ",\"results\":" + indicesJSON(f.Results) + ",\"captures\":" + itoa(f.Captures))
	b.WriteString(",\"bound\":" + boolJSON(f.Bound) + ",\"unsafe\":" + boolJSON(f.Unsafe) + ",\"noPreempt\":" + boolJSON(f.NoPreempt))
	b.WriteString(",\"unwinds\":" + boolJSON(f.Unwinds) + ",\"noPanic\":" + boolJSON(f.NoPanic) + ",\"made\":" + boolJSON(f.Made) + ",\"recovers\":" + boolJSON(f.Recovers) + ",\"stops\":" + boolJSON(f.Stops))
	b.WriteString(",\"extern\":" + quoteJSON(f.Extern) + ",\"unsafeBlocks\":[")
	for i, s := range f.UnsafeBlocks {
		comma(b, i)
		b.WriteString(spanJSON(s))
	}
	b.WriteString("],\"kept\":" + spanJSON(f.Kept) + ",\n\"locals\":[")
	for i, l := range f.Locals {
		comma(b, i)
		b.WriteString("\n{\"kind\":" + quoteJSON(localKindJSON(l.Kind)) + ",\"name\":" + quoteJSON(l.Name) + ",\"type\":" + typeJSON(l.Type))
		b.WriteString(",\"ref\":" + boolJSON(l.Ref) + ",\"dependent\":" + boolJSON(l.Dependent) + ",\"readOnly\":" + boolJSON(l.ReadOnly) + ",\"pinned\":" + boolJSON(l.Pinned))
		b.WriteString(",\"whole\":" + boolJSON(l.Whole) + ",\"lent\":" + boolJSON(l.Lent) + ",\"part\":" + boolJSON(l.Part) + ",\"receiver\":" + boolJSON(l.Receiver) + ",\"holder\":" + quoteJSON(holderKindJSON(l.Holder)))
		b.WriteString(",\"given\":" + quoteJSON(l.Given) + ",\"span\":" + spanJSON(l.Span))
		if l.Drain {
			b.WriteString(",\"drain\":true")
		}
		b.WriteString("}")
	}
	b.WriteString("],\n\"flags\":[")
	for i, fl := range f.Flags {
		comma(b, i)
		b.WriteString("{\"local\":" + itoa(fl.Local) + ",\"place\":" + placeJSON(fl.Place) + "}")
	}
	b.WriteString("],\n\"blocks\":[")
	for i, blk := range f.Blocks {
		comma(b, i)
		b.WriteString("\n{\"stmts\":[")
		for j, s := range blk.Stmts {
			comma(b, j)
			b.WriteString("\n")
			writeStmtJSON(b, s)
		}
		b.WriteString("],\n\"term\":")
		writeTermJSON(b, blk.Term)
		b.WriteString("}")
	}
	b.WriteString("]}")
}

// writeStmtJSON writes one statement with every field it has.
func writeStmtJSON(b *strings.Builder, s Stmt) {
	b.WriteString("{\"kind\":" + quoteJSON(stmtKindJSON(s.Kind)) + ",\"span\":" + spanJSON(s.Span) + ",\"dest\":" + placeJSON(s.Dest))
	b.WriteString(",\"rv\":" + quoteJSON(rvalueKindJSON(s.Rv)) + ",\"op\":" + quoteJSON(opJSON(s.Op)) + ",\"atomic\":" + quoteJSON(atomicJSON(s.Atomic)))
	b.WriteString(",\"a\":" + operandJSON(s.A) + ",\"b\":" + operandJSON(s.B) + ",\"base\":" + placeJSON(s.Base) + ",\"args\":[")
	for i, a := range s.Args {
		comma(b, i)
		b.WriteString(operandJSON(a))
	}
	b.WriteString("],\"flag\":" + boolJSON(s.Flag) + ",\"alt\":" + itoa(s.Alt) + ",\"mut\":" + boolJSON(s.Mut))
	b.WriteString(",\"locals\":" + indicesJSON(s.Locals) + ",\"func\":" + itoa(s.Func) + ",\"passes\":[")
	for i, pass := range s.Passes {
		comma(b, i)
		b.WriteString(quoteJSON(passJSON(pass)))
	}
	b.WriteString("],\"drops\":" + boolJSON(s.Drops) + ",\"fresh\":" + boolJSON(s.Fresh))
	if s.Part > 0 {
		b.WriteString(",\"part\":" + itoa(s.Part))
	}
	b.WriteString("}")
}

// writeTermJSON writes one terminator with every field it has.
func writeTermJSON(b *strings.Builder, t Term) {
	b.WriteString("{\"kind\":" + quoteJSON(termKindJSON(t.Kind)) + ",\"span\":" + spanJSON(t.Span) + ",\"a\":" + operandJSON(t.A))
	b.WriteString(",\"then\":" + itoa(t.Then) + ",\"else\":" + itoa(t.Else) + ",\"unwind\":" + itoa(t.Unwind) + ",\"func\":" + itoa(t.Func) + ",\"args\":[")
	for i, a := range t.Args {
		comma(b, i)
		b.WriteString("{\"value\":" + operandJSON(a.Value) + ",\"pass\":" + quoteJSON(passJSON(a.Pass)) + "}")
	}
	b.WriteString("],\"dests\":[")
	for i, d := range t.Dests {
		comma(b, i)
		b.WriteString(placeJSON(d))
	}
	b.WriteString("],\"panic\":" + quoteJSON(panicKindJSON(t.Panic)) + ",\"x\":" + operandJSON(t.X) + ",\"y\":" + operandJSON(t.Y))
	b.WriteString(",\"targets\":" + indicesJSON(t.Targets) + ",\"op\":" + quoteJSON(opJSON(t.Op)) + ",\"slot\":" + itoa(t.Slot))
	b.WriteString(",\"type\":" + typeJSON(t.Type) + ",\"mut\":" + boolJSON(t.Mut) + "}")
}

// placeJSON returns a place: its root, a local or a package variable, and each step from
// it.
func placeJSON(p Place) string {
	var b strings.Builder
	b.WriteString("{\"global\":" + boolJSON(p.Global) + ",\"root\":" + itoa(p.Root) + ",\"proj\":[")
	for i, step := range p.Proj {
		comma(&b, i)
		b.WriteString("{\"kind\":" + quoteJSON(projKindJSON(step.Kind)) + ",\"field\":" + itoa(step.Field) + ",\"local\":" + itoa(step.Local))
		b.WriteString(",\"const\":" + strconv.FormatInt(step.Const, 10) + ",\"type\":" + typeJSON(step.Type) + "}")
	}
	b.WriteString("]}")
	return b.String()
}

// operandJSON returns an operand with every field it has.
func operandJSON(o Operand) string {
	return "{\"kind\":" + quoteJSON(operandKindJSON(o.Kind)) + ",\"type\":" + typeJSON(o.Type) + ",\"value\":" + constantJSON(o.Value) +
		",\"place\":" + placeJSON(o.Place) + ",\"span\":" + spanJSON(o.Span) + "}"
}

// constantJSON returns a constant value. A string is given by its bytes in hexadecimal,
// since it may hold bytes that are no UTF-8, and a float by the bits of its float64,
// so that no value is rounded on its way.
func constantJSON(v constant.Value) string {
	switch v.Kind {
	case constant.Bool:
		return "{\"kind\":\"bool\",\"bool\":" + boolJSON(v.B) + "}"
	case constant.Integer:
		return "{\"kind\":\"int\",\"int\":" + v.I.String() + "}"
	case constant.Float:
		return "{\"kind\":\"float\",\"bits\":\"" + strconv.FormatUint(math.Float64bits(v.F), 16) + "\"}"
	case constant.String:
		const hex = "0123456789abcdef"
		var b strings.Builder
		for i := 0; i < len(v.S); i++ {
			b.WriteByte(hex[v.S[i]>>4])
			b.WriteByte(hex[v.S[i]&0xf])
		}
		return "{\"kind\":\"string\",\"bytes\":\"" + b.String() + "\"}"
	}
	return "{\"kind\":\"unknown\"}"
}

// spanJSON returns a span as its two byte offsets.
func spanJSON(s source.Span) string {
	return "[" + strconv.Itoa(s.Start) + "," + strconv.Itoa(s.End) + "]"
}

// typeJSON returns a type as its index in the table.
func typeJSON(t types.Type) string {
	return strconv.Itoa(int(t))
}

// indicesJSON returns a list of indices: of locals, functions or blocks.
func indicesJSON(list []int32) string {
	var b strings.Builder
	b.WriteString("[")
	for i, n := range list {
		comma(&b, i)
		b.WriteString(itoa(n))
	}
	b.WriteString("]")
	return b.String()
}

func itoa(n int32) string {
	return strconv.Itoa(int(n))
}

func boolJSON(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// comma writes the comma that comes before every item of a list but the first.
func comma(b *strings.Builder, i int) {
	if i > 0 {
		b.WriteString(",")
	}
}

// quoteJSON returns a JSON string literal. A byte that is not part of valid UTF-8 is
// written as U+FFFD, so the output is always valid JSON; names and file names are UTF-8
// already, and the one text that may not be, a string constant, is written in
// hexadecimal by constantJSON.
func quoteJSON(s string) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	b.WriteString("\"")
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '"':
			b.WriteString("\\\"")
		case c == '\\':
			b.WriteString("\\\\")
		case c < 0x20 || c == 0x7f:
			b.WriteString("\\u00")
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xf])
		case c < utf8.RuneSelf:
			b.WriteByte(c)
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && size == 1 {
				b.WriteString("\\ufffd")
			} else {
				b.WriteString(s[i : i+size])
			}
			i += size
			continue
		}
		i++
	}
	b.WriteString("\"")
	return b.String()
}

// The names below are those of the Go constants without their prefix, with a lower case
// first letter, which the model under proof/ matches. A number that names no constant
// is written as "?", which the model refuses.

var typeKindNames = []string{
	types.KindInvalid: "invalid", types.KindBool: "bool", types.KindInt: "int", types.KindInt8: "int8",
	types.KindInt16: "int16", types.KindInt32: "int32", types.KindInt64: "int64", types.KindUint: "uint",
	types.KindUint8: "uint8", types.KindUint16: "uint16", types.KindUint32: "uint32", types.KindUint64: "uint64",
	types.KindUintptr: "uintptr", types.KindFloat32: "float32", types.KindFloat64: "float64",
	types.KindString: "string", types.KindNoCopy: "nocopy", types.KindUntypedBool: "untypedBool",
	types.KindUntypedInt: "untypedInt", types.KindUntypedRune: "untypedRune",
	types.KindUntypedFloat: "untypedFloat", types.KindUntypedString: "untypedString",
	types.KindUntypedNull: "untypedNull", types.KindArray: "array", types.KindSlice: "slice",
	types.KindMap: "map", types.KindStruct: "struct", types.KindNamed: "named", types.KindTuple: "tuple",
	types.KindFunc: "func", types.KindOptional: "optional", types.KindResult: "result",
	types.KindInterface: "interface", types.KindPointer: "pointer", types.KindRaw: "raw",
	types.KindEnum: "enum", types.KindBorrow: "borrow", types.KindShared: "shared", types.KindChan: "chan",
}

var chanDirNames = []string{types.ChanBoth: "both", types.ChanSends: "sends", types.ChanReceives: "receives"}

var modeNames = []string{types.ModeDefault: "default", types.ModeInout: "inout", types.ModeSink: "sink"}

var localKindNames = []string{LocalParam: "param", LocalResult: "result", LocalVar: "var", LocalTemp: "temp"}

var holderKindNames = []string{NotHolder: "none", HolderOpen: "open", HolderReturned: "returned", HolderFull: "full"}

var projKindNames = []string{ProjField: "field", ProjIndex: "index", ProjPayload: "payload", ProjConcrete: "concrete", ProjDeref: "deref", ProjLent: "lent", ProjShared: "shared"}

var operandKindNames = []string{OperandNone: "none", OperandConst: "const", OperandCopy: "copy", OperandZero: "zero", OperandMove: "move"}

var passNames = []string{PassCopy: "copy", PassMove: "move", PassLend: "lend", PassInout: "inout", PassRef: "ref"}

var stmtKindNames = []string{
	StmtAssign: "assign", StmtPrint: "print", StmtDelete: "delete", StmtClear: "clear",
	StmtBorrow: "borrow", StmtEnd: "end", StmtDrop: "drop", StmtSwap: "swap",
	StmtHeld: "held",
}

var rvalueKindNames = []string{
	RvUse: "use", RvUnary: "unary", RvBinary: "binary", RvConvert: "convert", RvLen: "len", RvCap: "cap",
	RvMakeSlice: "makeSlice", RvMakeMap: "makeMap", RvWindow: "window", RvGrow: "grow", RvAppend: "append",
	RvCopy: "copy", RvMapEntry: "mapEntry", RvMapEnd: "mapEnd", RvMapNext: "mapNext", RvMapKey: "mapKey",
	RvMapValue: "mapValue", RvMapLookup: "mapLookup", RvMapTake: "mapTake", RvPop: "pop", RvBuild: "build", RvTag: "tag",
	RvInterface: "interface", RvAs: "as", RvDecode: "decode", RvNew: "new", RvShare: "share", RvReplace: "replace",
	RvClone: "clone", RvClosure: "closure", RvDefer: "defer", RvRunDefers: "runDefers", RvAddr: "addr",
	RvData: "data", RvOffset: "offset", RvPointee: "pointee", RvRead: "read", RvRawSlice: "rawSlice",
	RvAtomic: "atomic", RvExtern: "extern", RvCode: "code", RvErrno: "errno", RvMember: "member", RvMakeChan: "makeChan",
	RvSend: "send", RvReceive: "receive", RvClose: "close", RvSelect: "select", RvSent: "sent", RvReceived: "received",
}

var termKindNames = []string{
	TermNone: "none", TermGoto: "goto", TermBranch: "branch", TermReturn: "return", TermCall: "call",
	TermAssert: "assert", TermPanic: "panic", TermUnreachable: "unreachable", TermSwitch: "switch",
	TermCallMethod: "callMethod", TermIs: "is", TermCompare: "compare", TermFind: "find",
	TermResume: "resume", TermCallValue: "callValue", TermTrap: "trap",
}

var opNames = []string{
	OpNone: "none", OpNeg: "neg", OpNot: "not", OpCompl: "compl", OpAdd: "add", OpSub: "sub", OpMul: "mul",
	OpDiv: "div", OpRem: "rem", OpAnd: "and", OpOr: "or", OpXor: "xor", OpAndNot: "andNot", OpShl: "shl",
	OpShr: "shr", OpEq: "eq", OpNe: "ne", OpLt: "lt", OpLe: "le", OpGt: "gt", OpGe: "ge", OpMin: "min",
	OpMax: "max",
}

var panicKindNames = []string{
	PanicNone: "none", PanicIndex: "index", PanicSliceHigh: "sliceHigh", PanicSliceLow: "sliceLow",
	PanicDivide: "divide", PanicShift: "shift", PanicMakeLen: "makeLen", PanicMakeCap: "makeCap",
	PanicHash: "hash", PanicDeferred: "deferred", PanicInjected: "injected", PanicHeld: "held",
	PanicMakeChan: "makeChan", PanicSend: "send", PanicClose: "close",
}

var atomicNames = []string{
	AtomicNone: "none", AtomicLoad: "load", AtomicStore: "store", AtomicSwap: "swap",
	AtomicCompareAndSwap: "compareAndSwap", AtomicAdd: "add", AtomicAnd: "and", AtomicOr: "or",
}

// nameOf returns the name at a position of a table of names, and "?" for a position the
// table does not have.
func nameOf(names []string, i int) string {
	if i < 0 || i >= len(names) || names[i] == "" {
		return "?"
	}
	return names[i]
}

func typeKindJSON(k types.Kind) string     { return nameOf(typeKindNames, int(k)) }
func modeJSON(m types.Mode) string         { return nameOf(modeNames, int(m)) }
func localKindJSON(k LocalKind) string     { return nameOf(localKindNames, int(k)) }
func holderKindJSON(k HolderKind) string   { return nameOf(holderKindNames, int(k)) }
func projKindJSON(k ProjKind) string       { return nameOf(projKindNames, int(k)) }
func operandKindJSON(k OperandKind) string { return nameOf(operandKindNames, int(k)) }
func passJSON(p PassKind) string           { return nameOf(passNames, int(p)) }
func stmtKindJSON(k StmtKind) string       { return nameOf(stmtKindNames, int(k)) }
func rvalueKindJSON(k RvalueKind) string   { return nameOf(rvalueKindNames, int(k)) }
func termKindJSON(k TermKind) string       { return nameOf(termKindNames, int(k)) }
func opJSON(o Op) string                   { return nameOf(opNames, int(o)) }
func panicKindJSON(k PanicKind) string     { return nameOf(panicKindNames, int(k)) }
func atomicJSON(a AtomicOp) string         { return nameOf(atomicNames, int(a)) }
