package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// external is a function of C as the module names, declares and calls it.
type external struct {
	name   string   // `@puts`, and empty for a function that is called through a pointer
	params []string // each as C takes it: `ptr`, `i8 signext`
	result types.CValue
	// returns is the result with the mark that stands before its type.
	returns string
	// takes is the type of a function that takes any number of arguments, `i32 (ptr, ...)`, which a call of it
	// says. It is empty for every other one.
	takes string
}

// ofExtern returns the function of C that a function was declared for with `extern`, and
// declares it in the module, once for each symbol.
//
// The function is declared as one that never unwinds, unless a function of the program may be called
// by it: see flight.throughC. An integer of fewer than 32 bits
// is marked with how it is widened, on the declaration and on the call, exactly where
// the C compiler of the target marks it: a mark that is missing leaves the upper bits
// of the register to chance on the systems where the caller fills them, and a mark on
// a system where nobody fills them (Linux for arm64) has LLVM trust bits of a result
// that the function never set.
//
// A function that the support routines also call has their declaration: a module has
// one for a symbol, and the checker held the program's to pass the same values.
//
// One that takes any number of arguments has a declaration that names those of C only. What a call passes behind
// them goes as C has it there, whatever the target: an integer of fewer than 32 bits as an `int`, and a `float` as a
// `double`.
func (e *emitter) ofExtern(f mir.Func) external {
	T := e.p.Types
	symbol := f.Extern
	if symbol == "" {
		broken("a call of a function of C in a function that names none")
	}
	what := "the function " + symbol + " of C"
	if symbol == mir.ThroughPointer {
		what = "a function of C that is called through a pointer"
	} else if rtir.Reserved(symbol) {
		broken("a declaration of " + what + ", a name that the module keeps for itself")
	}
	out := external{params: []string{}, result: types.CValue{IR: "void"}}
	for i, param := range f.Params {
		l := f.Locals[param]
		if i == 0 && symbol == mir.ThroughPointer {
			continue
		}
		c, passes := T.CValueOf(l.Type)
		if !passes || c.IR != e.ty(l.Type) {
			broken("a parameter of " + what + " of type " + T.String(l.Type))
		}
		if !e.on.CWidens() {
			c = c.Plain()
		}
		if f.BehindDots(i) {
			c = promoted(c)
		}
		out.params = append(out.params, c.Text())
	}
	if len(f.Results) == 1 {
		t := f.Locals[f.Results[0]].Type
		c, passes := T.CValueOf(t)
		if !passes || c.IR != e.ty(t) {
			broken("a result of " + what + " of type " + T.String(t))
		}
		out.result = c
		if !e.on.CWidens() {
			out.result = out.result.Plain()
		}
	}
	out.returns = out.result.IR
	if out.result.Extend != "" {
		out.returns = out.result.Extend + " " + out.result.IR
	}
	named := []string{}
	for i, text := range out.params {
		at := i
		if symbol == mir.ThroughPointer {
			at++ // behind the pointer
		}
		if !f.BehindDots(at) {
			named = append(named, text)
		}
	}
	if f.Dots > 0 {
		out.takes = out.result.IR + " (" + strings.Join(named, ", ") + ", ...)"
	}
	if symbol == mir.ThroughPointer {
		return out
	}
	out.name = llvmir.Global(symbol)
	support := strings.Contains(symbol, ".")
	if support {
		// A routine of the runtime's IR, which the module defines and does not declare.
		out.name = e.rt(symbol)
	}
	list := strings.Join(named, ", ")
	if f.Dots > 0 {
		list += ", ..."
	}
	declared := out.returns + " " + out.name + "(" + list + ")"
	if !f.Unwinds && !e.flight.throughC[symbol] {
		declared += " nounwind"
	}
	if own, shared := e.ofC[symbol]; shared && !support {
		// The checker held the program's declaration to the values of this one.
		if own.Variadic != (f.Dots > 0) || own.Result != out.returns || strings.Join(own.Params, ", ") != strings.Join(named, ", ") {
			broken("a declaration `" + declared + "` of a function of C that the support routines declare as `" + own.Text + "`")
		}
		declared = own.Text
	}
	// A module has one declaration of a symbol, whichever package wrote it.
	if first, seen := e.externs[symbol]; seen && first != declared {
		broken("two declarations of one function of C, `" + first + "` and `" + declared + "`")
	}
	e.externs[symbol] = declared
	if !support && !e.bordered[symbol] {
		e.m.Declare(declared)
	}
	return out
}

// promoted returns how a value goes behind the `...` of a function of C.
func promoted(c types.CValue) types.CValue {
	switch c.IR {
	case "i8", "i16":
		return types.CValue{IR: "i32"}
	case "float":
		return types.CValue{IR: "double"}
	}
	return c
}

// extern emits the one statement of a function declared with `extern`. The function of C runs on the stack of
// the goroutine, which is given a guard for it where it has none. Around the call of one that may wait
// there, the scheduler is told of it, so that another thread runs the other goroutines. A program that
// starts none has no scheduler, and its only stack has a guard. The package `runtime` calls functions
// whose needs are known, and the room below the limit is enough for them.
func (e *emitter) extern(s mir.Stmt) {
	waits := e.f.Blocking && e.on.Threads
	guards, once := e.on.Threads && e.f.Pkg != e.flight.held && !strings.Contains(e.f.Extern, "."), ""
	if guards {
		once = e.def("call i8 " + e.rt("cb.go.shuts") + "()")
	}
	if waits {
		e.line("call void " + e.runtime("waitsInC") + "()")
	}
	e.callOfC(s)
	if waits {
		e.line("call void " + e.runtime("backFromC") + "()")
	}
	if guards {
		e.line("call void " + e.rt("cb.go.opens") + "(i8 " + once + ")")
	}
}

// callOfC emits the call of the function of C that the function being emitted names. The parameters of the function are the arguments, each as C
// takes it, and what C returns is stored in the destination.
//
// The call is a plain call of C: nothing of comeback's own way to call is in it. A function
// that calls through a pointer has the address of the function of C in its first parameter,
// and the call itself says that nothing unwinds out of it.
func (e *emitter) callOfC(s mir.Stmt) {
	if number, is := e.onlyInC[e.index]; is {
		e.throughC(s, number)
		return
	}
	f := e.ofExtern(e.f)
	first, name, ends := 0, f.name, ""
	if e.f.Extern == mir.ThroughPointer {
		at := e.f.Params[0]
		first, name = 1, e.value(mir.Copy(mir.LocalPlace(at), e.f.Locals[at].Type))
		if !e.flight.throughC[mir.ThroughPointer] {
			ends = " nounwind"
		}
	}
	args := []string{}
	for i := first; i < len(e.f.Params); i++ {
		param := e.f.Params[i]
		v := e.crossing(param)
		if e.f.BehindDots(i) {
			v = e.promote(v, e.f.Locals[param].Type)
		}
		args = append(args, f.params[i-first]+" "+v)
	}
	returns := f.returns
	if f.takes != "" {
		returns = strings.TrimSuffix(f.returns, f.result.IR) + f.takes
	}
	call := "call " + returns + " " + name + "(" + strings.Join(args, ", ") + ")" + ends
	if f.result.IR == "void" {
		e.line(call)
		return
	}
	at, _ := e.address(s.Dest)
	e.line("store " + f.result.IR + " " + e.def(call) + ", ptr " + at)
}

// crossing returns the value of a parameter as a function of C takes it.
func (e *emitter) crossing(param int32) string {
	v := e.value(mir.Copy(mir.LocalPlace(param), e.f.Locals[param].Type))
	if e.kind(e.f.Locals[param].Type) == types.KindBool {
		// C counts on 0 or 1, and the byte may be one that C wrote as something else.
		v = e.truth(e.def("icmp ne i8 " + v + ", 0"))
	}
	return v
}

// throughC emits the call of a function that only C can call: that of the function which cb writes around it in C, by
// the number of the two. That one takes the address of a struct where the other takes the struct, and for a result that
// is one it is given the address where the result goes, before everything else. What goes behind `...` is widened there.
func (e *emitter) throughC(s mir.Stmt, number int) {
	T := e.p.Types
	at, _ := e.address(s.Dest)
	takes, args, returns, result := []string{}, []string{}, "void", ""
	if len(e.f.Results) == 1 {
		t := e.f.Locals[e.f.Results[0]].Type
		c, passes := T.CValueOf(t)
		if !e.on.CWidens() {
			c = c.Plain()
		}
		switch {
		case passes && c.IR == e.ty(t):
			result = c.IR
			returns = strings.TrimSpace(c.Extend + " " + c.IR)
		case T.CStruct(t):
			takes, args = append(takes, "ptr"), append(args, "ptr "+at)
		default:
			broken("a result of a function of C of type " + T.String(t))
		}
	}
	for _, param := range e.f.Params {
		t := e.f.Locals[param].Type
		c, passes := T.CValueOf(t)
		if !e.on.CWidens() {
			c = c.Plain()
		}
		switch {
		case passes && c.IR == e.ty(t):
			takes, args = append(takes, c.Text()), append(args, c.Text()+" "+e.crossing(param))
		case T.CStruct(t):
			from, _ := e.address(mir.LocalPlace(param))
			takes, args = append(takes, "ptr"), append(args, "ptr "+from)
		default:
			broken("a parameter of a function of C of type " + T.String(t))
		}
	}
	call := "call " + returns + " " + e.declaredInC(returns, "cb_passes_", number, takes) + "(" + strings.Join(args, ", ") + ")"
	if result == "" {
		e.line(call)
		return
	}
	e.line("store " + result + " " + e.def(call) + ", ptr " + at)
}

// declaredInC declares a function that cb writes in C, and returns its name in the module.
func (e *emitter) declaredInC(returns string, name string, number int, takes []string) string {
	at := llvmir.Global(name + strconv.Itoa(number))
	ends := " nounwind"
	if e.flight.throughC[inC] {
		ends = ""
	}
	e.m.Declare(returns + " " + at + "(" + strings.Join(takes, ", ") + ")" + ends)
	return at
}

// promote makes of a value what goes behind the `...` of a function of C.
func (e *emitter) promote(v string, t types.Type) string {
	c, _ := e.p.Types.CValueOf(t)
	to := promoted(c)
	switch {
	case to.IR == c.IR:
		return v
	case to.IR == "double":
		return e.def("fpext float " + v + " to double")
	case c.Extend == "signext":
		return e.def("sext " + c.IR + " " + v + " to i32")
	}
	return e.def("zext " + c.IR + " " + v + " to i32")
}
