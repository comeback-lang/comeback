package emit

import (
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
}

// ofExtern returns the function of C that a function was declared for with `extern`, and
// declares it in the module, once for each symbol.
//
// The function is declared as one that never unwinds. An integer of fewer than 32 bits
// is marked with how it is widened, on the declaration and on the call, exactly where
// the C compiler of the target marks it: a mark that is missing leaves the upper bits
// of the register to chance on the systems where the caller fills them, and a mark on
// a system where nobody fills them (Linux for arm64) has LLVM trust bits of a result
// that the function never set.
//
// A function that the support routines also call has their declaration: a module has
// one for a symbol, and the checker held the program's to pass the same values.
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
	if symbol == mir.ThroughPointer {
		return out
	}
	out.name = llvmir.Global(symbol)
	support := strings.Contains(symbol, ".")
	if support {
		// A routine of the runtime's IR, which the module defines and does not declare.
		out.name = e.rt(symbol)
	}
	declared := out.returns + " " + out.name + "(" + strings.Join(out.params, ", ") + ")"
	if !f.Unwinds {
		declared += " nounwind"
	}
	if own, shared := e.ofC[symbol]; shared && !support {
		// The checker held the program's declaration to the values of this one.
		if own.Variadic || own.Result != out.returns || strings.Join(own.Params, ", ") != strings.Join(out.params, ", ") {
			broken("a declaration `" + declared + "` of a function of C that the support routines declare as `" + own.Text + "`")
		}
		declared = own.Text
	}
	// A module has one declaration of a symbol, whichever package wrote it.
	if first, seen := e.externs[symbol]; seen && first != declared {
		broken("two declarations of one function of C, `" + first + "` and `" + declared + "`")
	}
	e.externs[symbol] = declared
	if !support {
		e.m.Declare(declared)
	}
	return out
}

// extern emits the one statement of a function declared with `extern`: the call of the
// function of C it names. The parameters of the function are the arguments, each as C
// takes it, and what C returns is stored in the destination.
//
// The call is a plain call of C: nothing of comeback's own way to call is in it. A function
// that calls through a pointer has the address of the function of C in its first parameter,
// and the call itself says that nothing unwinds out of it.
func (e *emitter) extern(s mir.Stmt) {
	f := e.ofExtern(e.f)
	first, name, ends := 0, f.name, ""
	if e.f.Extern == mir.ThroughPointer {
		at := e.f.Params[0]
		first, name, ends = 1, e.value(mir.Copy(mir.LocalPlace(at), e.f.Locals[at].Type)), " nounwind"
	}
	args := []string{}
	for i := first; i < len(e.f.Params); i++ {
		param := e.f.Params[i]
		v := e.value(mir.Copy(mir.LocalPlace(param), e.f.Locals[param].Type))
		if e.kind(e.f.Locals[param].Type) == types.KindBool {
			// C counts on 0 or 1, and the byte may be one that C wrote as something else.
			v = e.truth(e.def("icmp ne i8 " + v + ", 0"))
		}
		args = append(args, f.params[i-first]+" "+v)
	}
	call := "call " + f.returns + " " + name + "(" + strings.Join(args, ", ") + ")" + ends
	if f.result.IR == "void" {
		e.line(call)
		return
	}
	at, _ := e.address(s.Dest)
	e.line("store " + f.result.IR + " " + e.def(call) + ", ptr " + at)
}
