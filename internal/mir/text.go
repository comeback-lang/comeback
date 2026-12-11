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
	PanicHash: "key",
}

// Text returns a program in the text form of MIR, which `cb build --emit-mir` writes
// and the lowering tests compare.
func Text(p Program) string {
	var b strings.Builder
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
	for i, f := range p.Funcs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(FuncText(p, f))
	}
	return b.String()
}

// FuncText returns one function in the text form of MIR.
func FuncText(p Program, f Func) string {
	var b strings.Builder
	local := func(i int32) string {
		l := f.Locals[i]
		text := "_" + strconv.Itoa(int(i))
		if l.Name != "" {
			text += " " + l.Name
		}
		if l.Ref {
			text += " ref"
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
			text += "." + name
		case ProjPayload:
			if p.Types.Under(t) == types.KindInterface {
				text += ".(" + AltName(p.Types, t, int(step.Field)) + ")"
			} else {
				text += "." + AltName(p.Types, t, int(step.Field))
			}
		case ProjConcrete:
			text += ".(" + p.Types.String(step.Type) + ")"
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
	case OperandZero:
		return "zero " + p.Types.String(o.Type)
	}
	return "?"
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
	}
	base := placeText(p, f, s.Base)
	value := "?"
	switch s.Rv {
	case RvUse:
		value = a
	case RvUnary:
		value = opText[s.Op] + a
	case RvBinary:
		value = a + " " + opText[s.Op] + " " + b
		if s.Op == OpMin || s.Op == OpMax {
			value = opText[s.Op] + "(" + a + ", " + b + ")"
		}
	case RvConvert:
		value = p.Types.String(PlaceType(p, f, s.Dest)) + "(" + a + ")"
	case RvLen:
		value = "len(" + a + ")"
	case RvCap:
		value = "cap(" + a + ")"
	case RvMakeMap:
		value = "make(" + p.Types.String(PlaceType(p, f, s.Dest)) + ")"
	case RvMakeSlice:
		value = "make(" + p.Types.String(PlaceType(p, f, s.Dest)) + ", " + a + ", " + b + ")"
	case RvWindow:
		value = base + "[" + a + ":" + b + "]"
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
	case RvMapEnd:
		value = "end(" + base + ")"
	case RvMapNext:
		value = "next(" + base + ", " + a + ", " + b + ")"
	case RvMapKey:
		value = "key(" + base + ", " + a + ")"
	case RvMapValue:
		value = "value(" + base + ", " + a + ")"
	case RvDecode:
		value = "decode(" + a + ", " + b + ")"
	case RvMapLookup:
		value = "lookup " + base + "[" + a + "]"
	case RvMapTake:
		value = "take " + base + "[" + a + "]"
	case RvBuild:
		value = "build " + AltName(p.Types, PlaceType(p, f, s.Dest), int(s.Alt))
		if len(s.Args) > 0 {
			parts := []string{}
			for _, arg := range s.Args {
				parts = append(parts, operandText(p, f, arg))
			}
			value += "(" + strings.Join(parts, ", ") + ")"
		}
	case RvTag:
		value = "tag(" + base + ")"
	case RvInterface:
		value = "interface " + p.Types.String(PlaceType(p, f, s.Dest)) + "(" + a + ")"
	case RvAs:
		value = a + " as " + p.Types.String(PlaceType(p, f, s.Dest))
	case RvAsMaybe:
		value = a + " as? " + p.Types.String(p.Types.Elem(PlaceType(p, f, s.Dest)))
	}
	return placeText(p, f, s.Dest) + " = " + value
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
	case TermCompare:
		text := "compare " + operandText(p, f, t.X) + " " + opText[t.Op] + " " + operandText(p, f, t.Y) + " -> " + block(t.Then)
		if len(t.Dests) == 1 {
			text = placeText(p, f, t.Dests[0]) + " = " + text
		}
		return text
	case TermCall, TermCallMethod:
		args := []string{}
		for _, arg := range t.Args {
			text := operandText(p, f, arg.Value)
			if arg.Ref {
				text = "&" + text
			}
			args = append(args, text)
		}
		dests := []string{}
		for _, d := range t.Dests {
			dests = append(dests, placeText(p, f, d))
		}
		name := "?"
		if t.Kind == TermCall {
			name = p.Funcs[t.Func].Name
		} else if len(t.Args) > 0 && int(t.Slot) >= 0 && int(t.Slot) < p.Types.NumIMethods(t.Args[0].Value.Type) {
			// The interface type the value is seen as, and the method it asks for.
			name = "(" + p.Types.String(t.Args[0].Value.Type) + ")." + p.Types.IMethod(t.Args[0].Value.Type, int(t.Slot)).Name
		}
		text := "call " + name + "(" + strings.Join(args, ", ") + ") -> " + block(t.Then)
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
		case PanicShift, PanicMakeLen:
			need = x + " >= 0"
		case PanicHash:
			need = x + " can be hashed"
		}
		return "check " + panicText[t.Panic] + " " + need + " -> " + block(t.Then)
	case TermPanic:
		return "panic " + operandText(p, f, t.A)
	case TermUnreachable:
		return "unreachable"
	case TermSwitch:
		parts := []string{}
		for alt, target := range t.Targets {
			parts = append(parts, AltName(p.Types, t.A.Type, alt)+": "+block(target))
		}
		return "switch " + operandText(p, f, t.A) + " [" + strings.Join(parts, ", ") + "]"
	}
	return "?"
}
