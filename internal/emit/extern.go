package emit

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// extern emits the one statement of a function declared with `extern`: the call of the
// function of C it names. The parameters of the function are the arguments, each as C
// takes it, and what C returns is stored in the destination.
//
// The call is a plain call of C: nothing of comeback's own way to call is in it, and
// the function is declared as one that never unwinds. An integer of fewer than 32 bits
// is marked with how it is widened, on the declaration and on the call, exactly where
// the C compiler of the target marks it: a mark that is missing leaves the upper bits
// of the register to chance on the systems where the caller fills them, and a mark on
// a system where nobody fills them (Linux for arm64) has LLVM trust bits of a result
// that the function never set.
//
// A function that the support routines also call has their declaration: a module has
// one for a symbol, and the checker held the program's to pass the same values.
func (e *emitter) extern(s mir.Stmt) {
	T := e.p.Types
	symbol := e.f.Extern
	if symbol == "" {
		broken("a call of a function of C in a function that names none")
	}
	if rtir.Reserved(symbol) {
		broken("a declaration of the function " + symbol + " of C, a name that the module keeps for itself")
	}
	params, args := []string{}, []string{}
	for _, param := range e.f.Params {
		l := e.f.Locals[param]
		c, passes := T.CValueOf(l.Type)
		if !passes || c.IR != e.ty(l.Type) {
			broken("a parameter of the function " + symbol + " of C of type " + T.String(l.Type))
		}
		if !e.on.CWidens() {
			c = c.Plain()
		}
		params = append(params, c.Text())
		args = append(args, c.Text()+" "+e.value(mir.Copy(mir.LocalPlace(param), l.Type)))
	}
	result := types.CValue{IR: "void"}
	if len(e.f.Results) == 1 {
		t := e.f.Locals[e.f.Results[0]].Type
		c, passes := T.CValueOf(t)
		if !passes || c.IR != e.ty(t) {
			broken("a result of the function " + symbol + " of C of type " + T.String(t))
		}
		result = c
		if !e.on.CWidens() {
			result = result.Plain()
		}
	}
	// The mark of a result stands before its type.
	returns := result.IR
	if result.Extend != "" {
		returns = result.Extend + " " + result.IR
	}
	name := llvmir.Global(symbol)
	support := strings.Contains(symbol, ".")
	if support {
		// A routine of the runtime's IR, which the module defines and does not declare.
		name = e.rt(symbol)
	}
	declared := returns + " " + name + "(" + strings.Join(params, ", ") + ")"
	if !e.f.Unwinds {
		declared += " nounwind"
	}
	if own, shared := e.ofC[symbol]; shared && !support {
		// The checker held the program's declaration to the values of this one.
		if own.Variadic || own.Result != returns || strings.Join(own.Params, ", ") != strings.Join(params, ", ") {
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
	call := "call " + returns + " " + name + "(" + strings.Join(args, ", ") + ")"
	if result.IR == "void" {
		e.line(call)
		return
	}
	at, _ := e.address(s.Dest)
	e.line("store " + result.IR + " " + e.def(call) + ", ptr " + at)
}
