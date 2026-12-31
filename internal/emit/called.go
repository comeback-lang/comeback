package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Functions that C calls.
//
// An `extern func` with a body is two functions of the module. One is the function as the program
// wrote it, which is called in the way of comeback and is like any other. The other stands at the
// border: C has its address, or its name, and calls it in the way of C. It
//
//   - sees that it runs on the stack of a goroutine. C may call it on a thread of its own, where
//     nothing of what a function of the program relies on is there: that ends the program;
//   - keeps the goroutine on its thread until it returns, since the frames of C that wait below it
//     may hold what belongs to the thread. So the function may wait like any other;
//   - keeps the number of the last error of C, which the one that calls it may still want to read, or hands on the one
//     that the function has set for it (`c.SetErrno`);
//   - lets no panic through: nothing goes up the stack through a frame of C. A panic that comes to
//     it ends the program.
//
// The function itself always asks whether the stack has room, however little it takes: nobody knows
// what the functions of C below it have taken. The one at the border never asks.

// borderEnds is what the name of the function at the border ends with where C has its address alone. No
// function of the program has such a name.
const borderEnds = "$called"

// atBorder returns the name of the function at the border: the one by which C calls it, but for one that takes or
// returns a struct, which C comes to through a function that cb writes in C.
func (e *emitter) atBorder(at int32) string {
	f := e.p.Funcs[at]
	if number, is := e.calledInC[at]; is {
		return llvmir.Global("cb_border_" + strconv.Itoa(number))
	}
	if f.Symbol != "" {
		return llvmir.Global(f.Symbol)
	}
	return global(f.Name + borderEnds)
}

// code returns the address that a pointer to a function has, for a function of C or one that C calls.
func (e *emitter) code(at int32) string {
	number, is := e.onlyInC[at]
	if e.p.Funcs[at].Called {
		if number, is = e.calledInC[at]; !is {
			return e.atBorder(at)
		}
	}
	if is {
		return e.def("call ptr " + e.declaredInC("ptr", "cb_address_", number, []string{}) + "()")
	}
	return e.ofExtern(e.p.Funcs[at]).name
}

// firstForm returns the address that a pointer to a function has for the program. C may have a function at a second address,
// where it has nothing behind a call (see mir.NeverBack), and whatever asks for the function behind a `c.Func` gets the first
// one. t is the type of the value. A pointer of any other type is compared by its address: it may lead to data, in a loop that
// has to be quick, or be a number that C gives out, which on WebAssembly may be the one of a function.
func (e *emitter) firstForm(t types.Type, x string) string {
	if len(e.twoForms) == 0 || !e.p.Types.IsCFunc(t) {
		return x
	}
	for _, form := range e.twoForms {
		x = e.def("select i1 " + e.def("icmp eq ptr "+x+", "+e.code(form[1])) + ", ptr " + e.code(form[0]) + ", ptr " + x)
	}
	return x
}

// swapping returns the name of the function that gives a place in memory another pointer to a function, where it has the
// one that is asked for, in whichever form. It is generated when first asked for.
func (e *emitter) swapping(t types.Type) string {
	name := "@cb.code.swap"
	if e.swaps {
		return name
	}
	e.swaps = true
	state := e.aside()
	align := ", align " + strconv.FormatInt(e.p.Types.Align(t, e.on.Layout), 10)
	want := e.firstForm(t, "%old")
	e.line("br label %try")
	e.mark("try")
	e.line("%from = phi ptr [ %old, %entry ], [ %found, %other ]")
	e.line("%both = cmpxchg ptr %at, ptr %from, ptr %new seq_cst seq_cst" + align)
	e.line("%found = extractvalue { ptr, i1 } %both, 0")
	e.line("br i1 " + e.def("extractvalue { ptr, i1 } %both, 1") + ", label %done, label %other")
	e.mark("other")
	e.line("br i1 " + e.def("icmp eq ptr "+e.firstForm(t, "%found")+", "+want) + ", label %try, label %differs")
	e.mark("done")
	e.line("ret i1 true")
	e.mark("differs")
	e.line("ret i1 false")
	lines := []string{"define internal i1 " + name + "(ptr %at, ptr %old, ptr %new)" + e.attributes() + " {", "entry:"}
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	e.back(state)
	e.made = append(e.made, strings.Join(lines, "\n"))
	return name
}

// borderName returns the same without what LLVM writes around a name.
func (e *emitter) borderName(at int32) string {
	return definedName("define void " + e.atBorder(at) + "(")
}

// begun is the variable that says how many of the stages are done that a function which C calls waits for while the
// program begins. See mir.Awaits.
const begun = "@cb.called.begun"

// comesTo notes that the program has come to a place, where a function that C calls waits for that.
func (e *emitter) comesTo(at mir.Stage) {
	for i, stage := range e.awaits.Stages {
		if stage == at {
			e.line("store atomic i32 " + strconv.Itoa(i+1) + ", ptr " + begun + " monotonic, align 4")
		}
	}
}

// border returns the function that C calls in place of one of the program. awaits is how many of those stages have to
// be done by then.
func (e *emitter) border(at int32, awaits int32) string {
	f := e.p.Funcs[at]
	e.fromNothing()
	T := e.p.Types
	cross := func(t types.Type) types.CValue {
		c, passes := T.CValueOf(t)
		if !passes || c.IR != e.ty(t) {
			broken("a parameter or a result of the type " + T.String(t) + " in " + f.Name + ", which C calls")
		}
		if !e.on.CWidens() {
			c = c.Plain()
		}
		return c
	}
	// C has a `bool` that is 0 or 1. One that a function without a declaration of it passes may be any byte.
	truly := func(t types.Type, v string) string {
		if e.kind(t) != types.KindBool {
			return v
		}
		return e.truth(e.def("icmp ne i8 " + v + ", 0"))
	}
	if !e.on.WASI {
		text := "fatal error: a function of C called `" + e.shown(f) + "` where no goroutine of the program runs\n" +
			"note: that is so on a thread that C has started, in a handler of a signal that has a stack of its own or comes to a thread without a goroutine, in what C does while a thread ends, and before `main` begins or after it has ended\n"
		e.line("call void " + e.rt("cb.called.here") + "(ptr " + e.m.Constant(text) + ", i64 " + strconv.Itoa(len(text)) + ")")
	}
	// The goroutine is on this thread until the function returns, so the address stays right: the call says so, and is
	// left out with the rest where the function comes to nothing that writes the number. That holds for this function
	// alone. A goroutine that calls it through its address may be on another thread the next time, so with goroutines
	// it is never made a part of its caller.
	function := rtir.ErrnoFunction(e.on)
	e.m.Declare(function)
	where := e.def("call " + function + " nounwind willreturn memory(none)")
	number := e.def("load i32, ptr " + where + ", !nosanitize !{}")
	stays := ""
	if e.on.Threads {
		stays = e.slot("i8")
		e.supports("comesFromC", []string{}, stays)
		astray, on := e.label("astray"), e.label("on")
		e.line("br i1 " + e.def("icmp eq i8 "+e.def("load i8, ptr "+stays)+", 0") + ", label %" + astray + ", label %" + on)
		e.behind(func() {
			e.mark(astray)
			text := "fatal error: a function of C called `" + e.shown(f) + "` in a handler of a signal, where no goroutine of the program runs\n" +
				"note: that is so where the handler has a stack of its own, and where the signal comes to a thread that waits for work\n"
			e.line("call void " + e.rt("cb.called.astray") + "(ptr " + e.m.Constant(text) + ", i64 " + strconv.Itoa(len(text)) + ")")
			e.line("unreachable")
		})
		e.mark(on)
	}
	if awaits > 0 {
		// A thread that runs beside the first one may read it, so it is read and written whole.
		have := e.def("load atomic i32, ptr " + begun + " monotonic, align 4")
		soon, on := e.label("soon"), e.label("on")
		e.line("br i1 " + e.def("icmp slt i32 "+have+", "+strconv.Itoa(int(awaits))) + ", label %" + soon + ", label %" + on)
		e.behind(func() {
			e.mark(soon)
			name := e.shown(f)
			call := "void " + e.runtime("tooSoon") + "(" + stringType + " { ptr " + e.m.Constant(name) + ", i64 " + strconv.Itoa(len(name)) + ", ptr null })"
			if !e.flight.unwinds {
				e.line("call " + call)
				e.line("unreachable")
				return
			}
			e.invoke("", call, e.record("", "", 0, 0, markHidden), func(string) {
				e.mistaken("a panic came out of the report of a fatal error")
			})
			e.line("unreachable")
		})
		e.mark(on)
	}
	params, args, sig := []string{}, []string{}, e.signature(f)
	byAddress := len(f.Results) == 1 && T.CStruct(f.Locals[f.Results[0]].Type)
	if byAddress {
		// The result goes where the function in C has room for it, whose address comes before everything else.
		params = append(params, "ptr %r")
	}
	for i, param := range f.TakenByC() {
		t, name := f.Locals[param].Type, "%p"+strconv.Itoa(i)
		if T.CStruct(t) {
			// The function in C has a copy of its own, which is that of the function of the program now.
			params, args = append(params, "ptr "+name), append(args, e.from(sig.params[i], name))
			continue
		}
		params = append(params, cross(t).Text()+" "+name)
		args = append(args, e.ty(t)+" "+truly(t, name))
	}
	if f.Recovers {
		args = append(args, "ptr null")
	}
	returns, result, slot, dests := "void", types.CValue{}, "", []string{}
	if byAddress {
		dests = append(dests, "%r")
	} else if len(f.Results) == 1 {
		t := f.Locals[f.Results[0]].Type
		result = cross(t)
		returns = strings.TrimSpace(result.Extend + " " + result.IR)
		slot = e.slot(e.ty(t))
		dests = append(dests, slot)
	}
	kept, before := "", ""
	if e.setsErrno[at] {
		kept = e.slot("i32")
		e.line("store i32 " + number + ", ptr " + kept + ", !nosanitize !{}")
		before = e.def("call ptr " + e.rt("cb.errno.keep") + "(ptr " + kept + ")")
	}
	c := e.calls(sig, e.symbol(at), args, dests)
	if e.opts.Frames[e.borderName(at)] > 0 {
		// Some frame turned out too large. This one is to stay small, since it asks for nothing.
		c.text += " noinline"
	}
	if !e.flight.unwinds {
		e.line(c.into + "call " + c.text)
	} else {
		// Also where no panic comes out of it: the trace of a stack overflow says that C was in between.
		e.invoke(c.into, c.text, e.record(e.shown(f), "", 0, 0, markCalled|markHidden), func(string) {
			e.mistaken("a panic came out of a function that C calls")
		})
	}
	e.lands(c)
	if e.on.Threads {
		e.line("call void " + e.runtime("goesToC") + "(i8 " + e.def("load i8, ptr "+stays) + ")")
	}
	if e.setsErrno[at] {
		e.def("call ptr " + e.rt("cb.errno.keep") + "(ptr " + before + ")")
		number = e.def("load i32, ptr " + kept + ", !nosanitize !{}")
	}
	e.line("store i32 " + number + ", ptr " + where + ", !nosanitize !{}")
	if slot == "" {
		e.line("ret void")
	} else {
		t := f.Locals[f.Results[0]].Type
		e.line("ret " + result.IR + " " + truly(t, e.def("load "+result.IR+", ptr "+slot)))
	}
	e.close()
	linkage := "internal "
	if _, inC := e.calledInC[at]; inC || f.Symbol != "" {
		// A library that is loaded with the program may have the name for something else: it does not get this one.
		linkage = "hidden "
	}
	apart := ""
	if e.on.Threads {
		apart = " noinline"
	}
	lines := []string{"define " + linkage + returns + " " + e.atBorder(at) + "(" + strings.Join(params, ", ") + ")" + apart + e.attributes() + e.announcedAs(f) + e.personality() + " {", "entry:"}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// placesShown is how many places a report names at which C was given a function, but for one more where that is the last.
const placesShown = 3

// cameBack stands where a function returns that C has for one that never does: the program ends with a report. It is
// the same where the program calls the function itself. The report says where C was given the function, if the header
// says it of the pointer and not of the function: all these places, since nothing says by which of them C had it.
func (e *emitter) cameBack(t mir.Term) {
	name, given := e.shown(e.f), ""
	for i, at := range e.f.Given {
		switch {
		case i > 0 && i == len(e.f.Given)-1:
			given += " and "
		case i == placesShown:
			given += " and " + strconv.Itoa(len(e.f.Given)-i) + " more places"
		case i > 0:
			given += ", "
		}
		if i == placesShown && i < len(e.f.Given)-1 {
			break
		}
		_, line, column := e.p.File.Where(at.Start)
		given += e.fileName(at.Start) + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
	}
	text := func(s string) string {
		if s == "" {
			return stringType + " zeroinitializer"
		}
		return stringType + " { ptr " + e.m.Constant(s) + ", i64 " + strconv.Itoa(len(s)) + ", ptr null }"
	}
	e.where(t.Span)
	e.leaving(true, "", "void "+e.runtime("cameBack")+"("+text(name)+", "+text(given)+")", t.Span, t.Unwind)
	e.line("unreachable")
}

// announcedAs returns what the function at the border of another one says of itself. LLVM may have put that other
// one into it, and the frame is then the one of both.
func (e *emitter) announcedAs(f mir.Func) string {
	if !e.personal || !e.flight.unwinds {
		return ""
	}
	_, line, column := e.p.File.Where(f.Span.Start)
	return e.numbered(description{function: e.shown(f), file: e.fileName(f.Span.Start), line: line, column: column, marks: markWhole | markCalled})
}

// shown returns what a message calls a function of the program.
func (e *emitter) shown(f mir.Func) string {
	was := e.f
	e.f = f
	name := e.shownName()
	e.f = was
	return name
}

// seeker returns the function that the package `runtime` starts the search of a fatal error with that
// is no panic: it goes up the stack for the trace, and comes back. C++ has frames that stop whatever comes up the
// stack, `catch (...)`, and the unwinder takes such a frame for the end of the search where a function of C++ has
// called one of the program. It then goes up once more to give each frame the control, and the
// first one that gets it is this one, which returns.
func (e *emitter) seeker() string {
	e.fromNothing()
	e.m.Declare("i32 @_Unwind_RaiseException(ptr)")
	e.invoke(e.tmp()+" = ", "i32 @_Unwind_RaiseException(ptr %p)", e.record("", "", 0, 0, markHidden), func(string) {
		e.line("ret void")
	})
	e.line("ret void")
	e.close()
	lines := []string{"define internal void @" + seeks + "(ptr %p) noinline" + e.attributes() + e.announced() + e.personality() + " {", "entry:"}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// seeks is the name of that function, which the package `runtime` declares as a support routine.
const seeks = "cb.panic.seek"
