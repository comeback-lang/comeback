package mir

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/types"
)

var opText = []string{
	OpNone: "?", OpNeg: "-", OpNot: "!", OpCompl: "^",
	OpAdd: "+", OpSub: "-", OpMul: "*", OpDiv: "/", OpRem: "%",
	OpAnd: "&", OpOr: "|", OpXor: "^", OpAndNot: "&^", OpShl: "<<", OpShr: ">>",
	OpEq: "==", OpNe: "!=", OpLt: "<", OpLe: "<=", OpGt: ">", OpGe: ">=",
	OpMin: "min", OpMax: "max",
}

var panicText = []string{
	PanicNone: "?", PanicIndex: "index", PanicSliceHigh: "high bound", PanicSliceLow: "low bound",
	PanicDivide: "divisor", PanicShift: "shift count", PanicMakeLen: "length", PanicMakeCap: "capacity",
	PanicHash: "key", PanicDeferred: "deferred calls", PanicInjected: "turn", PanicHeld: "holder",
	PanicMakeChan: "room", PanicSend: "sent", PanicClose: "closed",
}

// Text returns a program in the text form of MIR, which `cb build --emit-mir` writes
// and the lowering tests compare. The functions of the package `runtime`, which every
// program is compiled with, are left out.
func Text(p Program) string {
	var b strings.Builder
	p.Types.Spell(types.FirstName, types.FirstName)
	for i, g := range p.Globals {
		b.WriteString("var @" + strconv.Itoa(i) + " " + g.Name + " " + p.Types.String(g.Type) + "\n")
	}
	if len(p.Globals) > 0 {
		b.WriteString("\n")
	}
	if len(p.Start) > 0 {
		names := []string{}
		for _, f := range p.Start {
			names = append(names, p.Funcs[f].Name)
		}
		b.WriteString("start " + strings.Join(names, ", ") + "\n\n")
	}
	if len(p.Libraries) > 0 {
		names := []string{}
		for _, l := range p.Libraries {
			names = append(names, l.Name)
		}
		b.WriteString("link " + strings.Join(names, ", ") + "\n\n")
	}
	first := true
	for _, f := range p.Funcs {
		if int(f.Pkg) < len(p.Packages) && p.Packages[f.Pkg].Held {
			continue
		}
		if !first {
			b.WriteString("\n")
		}
		first = false
		b.WriteString(FuncText(p, f))
	}
	return b.String()
}

var holderText = []string{NotHolder: "", HolderOpen: " holder", HolderReturned: " holder returned", HolderFull: " holder full"}

// FuncText returns one function in the text form of MIR.
func FuncText(p Program, f Func) string {
	p.Types.Spell(types.FirstName, types.FirstName)
	var b strings.Builder
	local := func(i int32) string {
		l := f.Locals[i]
		text := "_" + strconv.Itoa(int(i))
		if l.Name != "" {
			text += " " + l.Name
		}
		for _, flag := range f.Flags {
			if flag.Local == i {
				text += " flag of " + placeText(p, f, flag.Place)
			}
		}
		if l.Ref && l.ReadOnly {
			text += " ref read"
		} else if l.Ref && l.Whole {
			text += " ref whole"
		} else if l.Ref {
			text += " ref"
		} else if l.Dependent {
			text += " lent"
		}
		text += holderText[l.Holder]
		switch l.Borrow {
		case BorrowRead:
			text += " borrowed"
		case BorrowWrite:
			text += " borrowed write"
		}
		if l.Carried {
			text += " carried"
		}
		if l.Drain {
			text += " drained"
		}
		return text + " " + p.Types.String(l.Type)
	}
	list := func(locals []int32) string {
		parts := []string{}
		for _, i := range locals {
			parts = append(parts, local(i))
		}
		return strings.Join(parts, ", ")
	}
	if f.NoPreempt {
		b.WriteString("nopreempt ")
	}
	if f.Unwinds {
		b.WriteString("unwinds ")
	}
	if f.NoPanic {
		b.WriteString("nopanic ")
	}
	if f.Noted {
		b.WriteString("noted ")
	}
	if f.Stops {
		b.WriteString("stops ")
	}
	if f.Recovers {
		b.WriteString("recovers ")
	}
	if f.Unsafe {
		b.WriteString("unsafe ")
	}
	if f.Extern != "" {
		b.WriteString("extern ")
	}
	if f.Blocking {
		b.WriteString("blocking ")
	}
	if f.Called {
		b.WriteString("called ")
	}
	if f.Symbol != "" {
		b.WriteString("as " + f.Symbol + " ")
	}
	if f.NoReturn {
		b.WriteString("noreturn ")
	}
	if f.Carrier {
		b.WriteString("carrier ")
	}
	if len(f.From) > 0 {
		names := []string{}
		for _, s := range f.From {
			name := "_" + strconv.Itoa(int(f.Params[s.At]))
			if s.Self {
				name = "&" + name
			}
			for _, field := range s.Path {
				name += "." + strconv.Itoa(int(field))
			}
			for i, r := range s.Only {
				if i == 0 {
					name += " for "
				} else {
					name += "+"
				}
				name += strconv.Itoa(int(r))
			}
			names = append(names, name)
		}
		if len(names) == 1 {
			b.WriteString("from " + names[0] + " ")
		} else {
			b.WriteString("from (" + strings.Join(names, ", ") + ") ")
		}
	}
	for _, lead := range f.Leads {
		slot := "_" + strconv.Itoa(int(f.Params[lead.Slot]))
		if lead.Behind {
			slot += ".^" // the view there borrows it
		}
		b.WriteString("leads " + slot + " to " + leadText(f, lead) + " ")
	}
	for _, slot := range f.Through {
		b.WriteString("through _" + strconv.Itoa(int(f.Params[slot])) + " ")
	}
	if f.Later != 0 {
		b.WriteString("later _" + strconv.Itoa(int(f.Later-1)) + " ")
	}
	for _, slot := range f.Undone {
		b.WriteString("undone _" + strconv.Itoa(int(f.Params[slot])) + " ")
	}
	for _, lead := range f.Lends {
		b.WriteString("lends _" + strconv.Itoa(lead.Slot) + " " + leadText(f, lead) + " ")
	}
	b.WriteString("func " + f.Name + "(" + list(f.Params) + ")")
	if len(f.Results) > 0 {
		b.WriteString(" (" + list(f.Results) + ")")
	}
	b.WriteString(" {\n")
	for i, l := range f.Locals {
		if l.Kind == LocalVar || l.Kind == LocalTemp {
			b.WriteString("    " + local(int32(i)) + "\n")
		}
	}
	for i, block := range f.Blocks {
		b.WriteString("b" + strconv.Itoa(i) + ":\n")
		for _, s := range block.Stmts {
			b.WriteString("    " + stmtText(p, f, s) + "\n")
		}
		b.WriteString("    " + termText(p, f, block.Term) + "\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func placeText(p Program, f Func, place Place) string {
	text := "_" + strconv.Itoa(int(place.Root))
	if place.Global {
		text = "@" + strconv.Itoa(int(place.Root))
	}
	t := RootType(p, f, place)
	for _, step := range place.Proj {
		switch step.Kind {
		case ProjField:
			name := strconv.Itoa(int(step.Field))
			if u := p.Types.Underlying(t); int(step.Field) < p.Types.NumFields(u) {
				name = p.Types.Field(u, int(step.Field)).Name
			}
			if p.Types.IsCell(t) {
				name = "held" // what a cell holds has no name in a program
			}
			text += "." + name
		case ProjPayload:
			if p.Types.Under(t) == types.KindInterface {
				text += ".(" + AltName(p.Types, t, int(step.Field)) + ")"
			} else {
				text += "." + AltName(p.Types, t, int(step.Field))
			}
		case ProjConcrete:
			text += ".(" + p.Types.String(step.Type) + ")"
		case ProjDeref:
			text += ".*"
		case ProjLent:
			text += ".^"
		case ProjShared:
			text += ".&"
		case ProjIndex:
			if step.Local < 0 {
				text += "[" + strconv.FormatInt(step.Const, 10) + "]"
			} else {
				text += "[_" + strconv.Itoa(int(step.Local)) + "]"
			}
		}
		t = Step(p.Types, t, step)
	}
	return text
}

func operandText(p Program, f Func, o Operand) string {
	switch o.Kind {
	case OperandConst:
		if o.Value.Kind == constant.Float {
			text := constant.FormatFloat(o.Value.F)
			if !strings.ContainsAny(text, ".eIN") {
				text += ".0"
			}
			return text
		}
		return o.Value.String()
	case OperandCopy:
		return placeText(p, f, o.Place)
	case OperandMove:
		return "move " + placeText(p, f, o.Place)
	case OperandZero:
		return "zero " + p.Types.String(o.Type)
	}
	if o.Type != types.Invalid {
		return "its own " + p.Types.String(o.Type)
	}
	return "?"
}

// leadText returns what the body of a loop leads a borrow to, or lends a call that waits, by the capture that it is
// a part of.
func leadText(f Func, lead Lead) string {
	root := lead.Root(f)
	name := "_" + strconv.Itoa(int(root.Root))
	if root.Global {
		name = "@" + strconv.Itoa(int(root.Root))
	}
	if lead.From.Self {
		name = "&" + name
	}
	for _, field := range lead.From.Path {
		name += "." + strconv.Itoa(int(field))
	}
	if lead.Within {
		name += "[..]"
	}
	if lead.Mut {
		name = "mut " + name
	}
	if lead.Last {
		name += " at the last"
	}
	if lead.Clashes {
		name += " alone"
	}
	if lead.Returns {
		name += " where it returns"
	}
	return name
}

func stmtText(p Program, f Func, s Stmt) string {
	a, b := operandText(p, f, s.A), operandText(p, f, s.B)
	switch s.Kind {
	case StmtPrint:
		parts := []string{}
		for _, arg := range s.Args {
			parts = append(parts, operandText(p, f, arg))
		}
		name := "print"
		if s.Flag {
			name = "println"
		}
		return name + "(" + strings.Join(parts, ", ") + ")"
	case StmtDelete:
		return "delete(" + placeText(p, f, s.Base) + ", " + a + ")"
	case StmtClear:
		return "clear(" + placeText(p, f, s.Base) + ")"
	case StmtBorrow:
		if s.Mut {
			return placeText(p, f, s.Dest) + " = &mut " + placeText(p, f, s.Base)
		}
		if s.Flag {
			return placeText(p, f, s.Dest) + " = hold " + placeText(p, f, s.Base)
		}
		if s.HoldsPart() && len(s.Args) != 0 {
			return placeText(p, f, s.Dest) + " = &" + placeText(p, f, s.Base) + "[" + operandText(p, f, s.Args[0]) + "]"
		}
		if s.HoldsPart() {
			high := ""
			if s.B.Kind != OperandNone {
				high = operandText(p, f, s.B)
			}
			return placeText(p, f, s.Dest) + " = &" + placeText(p, f, s.Base) + "[" + operandText(p, f, s.A) + ":" + high + "]"
		}
		return placeText(p, f, s.Dest) + " = &" + placeText(p, f, s.Base)
	case StmtHeld:
		by := " held by "
		if s.Flag {
			by = " held too by "
		}
		if s.Mut {
			by += "mut "
		}
		if s.Behind {
			by = ".^" + by
		}
		if s.Part > 0 {
			by = " value " + strconv.Itoa(int(s.Part)-1) + by
		}
		return placeText(p, f, s.Dest) + by + placeText(p, f, s.Base)
	case StmtEnd:
		parts := []string{}
		for _, l := range s.Locals {
			parts = append(parts, "_"+strconv.Itoa(int(l)))
		}
		return "end " + strings.Join(parts, ", ")
	case StmtDrop:
		if s.Flag {
			return "drop shell " + placeText(p, f, s.Base)
		}
		return "drop " + placeText(p, f, s.Base)
	case StmtSwap:
		return "swap " + placeText(p, f, s.Dest) + ", " + placeText(p, f, s.Base)
	}
	// A statement that has no base leaves the field at the first local, which a
	// function without locals has not got.
	base := "?"
	if s.Base.Global || int(s.Base.Root) < len(f.Locals) {
		base = placeText(p, f, s.Base)
	}
	value := "?"
	switch s.Rv {
	case RvUse:
		value = a
		if s.Flag {
			value = "hold " + a
		}
	case RvUnary:
		value = opText[s.Op] + a
	case RvBinary:
		value = a + " " + opText[s.Op] + " " + b
		if s.Op == OpMin || s.Op == OpMax {
			value = opText[s.Op] + "(" + a + ", " + b + ")"
		}
	case RvConvert:
		value = p.Types.String(PlaceType(p, f, s.Dest)) + "(" + a + ")"
	case RvMember:
		value = "member " + p.Types.String(PlaceType(p, f, s.Dest)) + "(" + a + ")"
	case RvLen:
		value = "len(" + a + ")"
	case RvCap:
		value = "cap(" + a + ")"
	case RvMakeMap:
		value = "make(" + p.Types.String(PlaceType(p, f, s.Dest)) + ")"
	case RvMakeSlice:
		value = "make(" + p.Types.String(PlaceType(p, f, s.Dest)) + ", " + a + ", " + b + ")"
	case RvMakeChan:
		value = "make(" + p.Types.String(PlaceType(p, f, s.Dest)) + ", " + a + ")"
	case RvSend:
		value = "send " + a + " <- " + b
	case RvReceive:
		value = "receive " + a
	case RvClose:
		value = "close " + a
	case RvSelect:
		cases := []string{}
		for i := 0; i+1 < len(s.Args); i += 2 {
			ch := operandText(p, f, s.Args[i])
			if v := s.Args[i+1]; v.Kind != OperandNone {
				cases = append(cases, "send "+ch+" <- "+operandText(p, f, v))
			} else {
				cases = append(cases, "receive "+ch)
			}
		}
		if s.Flag {
			cases = append(cases, "default")
		}
		value = "select [" + strings.Join(cases, ", ") + "]"
	case RvSent:
		value = "sent " + strconv.Itoa(int(s.Alt)) + " " + a
	case RvReceived:
		value = "received " + strconv.Itoa(int(s.Alt))
	case RvWindow:
		value = base + "[" + a + ":" + b + "]"
		if s.Mut {
			value = "&mut " + value
		}
		if s.Flag {
			value = "truncate " + value
		}
	case RvGrow:
		value = "grow(" + a + ", " + b + ")"
	case RvAppend:
		value = "append(" + a + ", " + b + "...)"
	case RvCopy:
		value = "copy(" + a + ", " + b + ")"
	case RvMapEntry:
		value = "entry " + base + "[" + a + "]"
		if s.Flag {
			value = "fresh " + value
		}
	case RvMapEnd:
		value = "end(" + base + ")"
	case RvMapNext:
		value = "next(" + base + ", " + a + ", " + b + ")"
	case RvMapKey, RvMapValue:
		value = "key(" + base + ", " + a + ")"
		if s.Rv == RvMapValue {
			value = "value(" + base + ", " + a + ")"
		}
		switch {
		case s.Mut:
			value = "&mut " + value
		case s.Flag:
			value = "&" + value
		}
	case RvDecode:
		value = "decode(" + a + ", " + b + ")"
	case RvMapLookup:
		value = "lookup " + base + "[" + a + "]"
	case RvMapTake:
		value = "take " + base + "[" + a + "]"
	case RvPop:
		value = "pop " + base
		if s.Flag {
			value = "first " + base
		}
	case RvBuild:
		value = "build"
		if to := PlaceType(p, f, s.Dest); p.Types.Under(to) != types.KindArray {
			value += " " + AltName(p.Types, to, int(s.Alt))
		}
		if len(s.Args) > 0 {
			parts := []string{}
			for _, arg := range s.Args {
				parts = append(parts, operandText(p, f, arg))
			}
			value += "(" + strings.Join(parts, ", ") + ")"
		}
		if s.Flag {
			value += " if it is there"
		}
		if s.Mut {
			value = "mut " + value
		}
	case RvTag:
		value = "tag(" + base + ")"
	case RvInterface:
		value = "interface " + p.Types.String(PlaceType(p, f, s.Dest)) + "(" + a + ")"
		if s.Flag {
			value = "lend " + value
		}
		if s.Mut {
			value = "mut " + value
		}
	case RvAs:
		value = a + " as " + p.Types.String(PlaceType(p, f, s.Dest))
		if s.Flag {
			value += " (tested)"
		}
		if s.Mut {
			value = "mut " + value
		}
	case RvNew:
		value = "new(" + a + ")"
	case RvShare:
		value = "share(" + a + ")"
	case RvReplace:
		value = "replace(" + base + ", " + a + ")"
	case RvClone:
		value = "clone(" + a + ")"
	case RvClosure:
		value = "closure " + funcName(p, s.Func) + "[" + argsText(p, f, s.Passed()) + "]"
		if s.Flag {
			value = "own " + value
		}
	case RvDefer:
		value = "defer " + funcName(p, s.Func) + "(" + argsText(p, f, s.Passed()) + ")"
		switch {
		case s.Mut:
			value += ", by the body of a loop"
		case s.Flag:
			value += ", in a loop"
		}
	case RvAddr:
		value = "addr(" + base + ")"
	case RvData:
		value = "data(" + a + ")"
	case RvOffset:
		value = "offset(" + a + ", " + b + ")"
	case RvPointee:
		value = "pointee(" + a + ")"
	case RvRead:
		value = "read(" + a + ")"
	case RvRawSlice:
		value = "raw slice(" + a + ", " + b + ")"
	case RvAtomic:
		parts := []string{a}
		for _, arg := range s.Args {
			parts = append(parts, operandText(p, f, arg))
		}
		value = "atomic " + s.Atomic.String() + "(" + strings.Join(parts, ", ") + ")"
	case RvExtern:
		parts, taken := []string{}, 0
		for i, param := range f.Params {
			if int(f.Dots) == i+1 {
				parts = append(parts, "...")
			}
			if taken < len(s.Args) && movesWhole(s.Args[taken], param) {
				parts = append(parts, operandText(p, f, s.Args[taken]))
				taken++
				continue
			}
			parts = append(parts, "_"+strconv.Itoa(int(param)))
		}
		value = "extern " + f.Extern + "(" + strings.Join(parts, ", ") + ")"
	case RvCode:
		value = "code " + funcName(p, s.Func)
		if s.Flag {
			value += ", which never returns"
		}
	case RvErrno:
		value = "errno"
	case RvRunDefers:
		parts := []string{}
		for _, arg := range s.Args {
			parts = append(parts, operandText(p, f, arg))
		}
		value = "run deferred " + strings.Join(parts, ", ")
		if f.Loop {
			value = "leave deferred " + strings.Join(parts, ", ") // to the function around the loop
		}
	}
	if s.Drops {
		return placeText(p, f, s.Dest) + " = " + value + ", old dropped"
	}
	if s.Fresh {
		return placeText(p, f, s.Dest) + " = " + value + ", first value"
	}
	return placeText(p, f, s.Dest) + " = " + value
}

// funcName returns the name of a function of the program for the text form.
func funcName(p Program, index int32) string {
	if index < 0 || int(index) >= len(p.Funcs) {
		return "?"
	}
	return p.Funcs[index].Name
}

// argsText returns arguments as the text form writes them, each with the way it is
// passed.
func argsText(p Program, f Func, list []Arg) string {
	args := []string{}
	for _, arg := range list {
		text := operandText(p, f, arg.Value)
		switch arg.Pass {
		case PassInout:
			text = "&" + text
		case PassLend:
			text = "lend " + text
		case PassRef:
			text = "ref " + text
		}
		args = append(args, text)
	}
	return strings.Join(args, ", ")
}

func termText(p Program, f Func, t Term) string {
	block := func(i int32) string {
		return "b" + strconv.Itoa(int(i))
	}
	switch t.Kind {
	case TermGoto:
		return "goto " + block(t.Then)
	case TermBranch:
		return "branch " + operandText(p, f, t.A) + ", " + block(t.Then) + ", " + block(t.Else)
	case TermReturn:
		return "return"
	case TermIs:
		return "branch " + operandText(p, f, t.A) + " is " + p.Types.String(t.Type) + ", " + block(t.Then) + ", " + block(t.Else)
	case TermFind:
		dest := "?"
		if len(t.Dests) == 1 {
			dest = placeText(p, f, t.Dests[0])
		}
		amp := "&"
		if t.Mut {
			amp = "&mut "
		}
		return "find " + dest + " = " + amp + operandText(p, f, t.A) + "[" + operandText(p, f, t.X) + "], " + block(t.Then) + ", " + block(t.Else)
	case TermCompare:
		text := "compare " + operandText(p, f, t.X) + " " + opText[t.Op] + " " + operandText(p, f, t.Y) + " -> " + block(t.Then)
		if len(t.Dests) == 1 {
			text = placeText(p, f, t.Dests[0]) + " = " + text
		}
		return text
	case TermCall, TermCallMethod, TermCallValue:
		dests := []string{}
		for _, d := range t.Dests {
			dests = append(dests, placeText(p, f, d))
		}
		name := "?"
		switch {
		case t.Kind == TermCall:
			name = funcName(p, t.Func)
		case t.Kind == TermCallValue:
			name = "value " + operandText(p, f, t.A)
		case len(t.Args) > 0 && int(t.Slot) >= 0 && int(t.Slot) < p.Types.NumIMethods(t.Args[0].Value.Type):
			// The interface type the value is seen as, and the method it asks for.
			name = "(" + p.Types.String(t.Args[0].Value.Type) + ")." + p.Types.IMethod(t.Args[0].Value.Type, int(t.Slot)).Name
		}
		text := "call " + name + "(" + argsText(p, f, t.Args) + ") -> " + block(t.Then)
		if t.Unwind != 0 {
			text += " unwind " + block(t.Unwind)
		}
		if len(dests) > 0 {
			text = strings.Join(dests, ", ") + " = " + text
		}
		return text
	case TermAssert:
		x, y := operandText(p, f, t.X), operandText(p, f, t.Y)
		need := "?"
		switch t.Panic {
		case PanicIndex:
			need = x + " < " + y
		case PanicSliceHigh, PanicSliceLow, PanicMakeCap:
			need = x + " <= " + y
		case PanicDivide:
			need = x + " != 0"
		case PanicShift, PanicMakeLen, PanicMakeChan:
			need = x + " >= 0"
		case PanicHash:
			need = x + " can be hashed"
		case PanicDeferred:
			need = "returned"
		case PanicInjected:
			need = "has not come"
		case PanicSend:
			need = x + " is empty"
		case PanicClose:
			need = x
		case PanicHeld:
			need = x + " is full"
		}
		text := "check " + panicText[t.Panic] + " " + need + " -> " + block(t.Then)
		if t.Unwind != 0 {
			text += " unwind " + block(t.Unwind)
		}
		return text
	case TermPanic:
		if t.Unwind != 0 {
			return "panic " + operandText(p, f, t.A) + " unwind " + block(t.Unwind)
		}
		return "panic " + operandText(p, f, t.A)
	case TermResume:
		return "resume"
	case TermUnreachable:
		return "unreachable"
	case TermTrap:
		return "trap " + operandText(p, f, t.A)
	case TermSwitch:
		parts := []string{}
		for alt, target := range t.Targets {
			name := strconv.Itoa(alt) // the index of a case of a `select`
			if Alternatives(p.Types, t.A.Type) > 0 {
				name = AltName(p.Types, t.A.Type, alt)
			}
			parts = append(parts, name+": "+block(target))
		}
		return "switch " + operandText(p, f, t.A) + " [" + strings.Join(parts, ", ") + "]"
	}
	return "?"
}
