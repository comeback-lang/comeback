package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- What a program that comes from cgo writes

// notInRuntime says what stands in the place of a function that the package `runtime` has in Go. It returns true when
// it had something to say. at is the name as it is written.
func (c *checker) notInRuntime(d *diag.Diagnostic, name string, at source.Span) bool {
	own, text := "", ""
	switch name {
	case "LockOSThread":
		own, text = "Pin", "a goroutine keeps its thread from `Pin` on"
	case "UnlockOSThread":
		own, text = "Unpin", "it lets go of the thread once `Unpin` was called as often as `Pin`"
	case "Gosched":
		own, text = "Yield", "a goroutine gives its turn to the others with `Yield`"
	default:
		return false
	}
	d.Fixes = []diag.Fix{{Span: at, Replacement: own, Text: text}}
	return true
}

// addressMeant reports `unsafe.Pointer(&x)`, the way in which Go takes the address of a place, and returns whether arg is
// written so. target is the raw pointer type.
func (c *checker) addressMeant(arg int32, target types.Type) bool {
	at := c.tree.Node(c.strip(arg))
	if at.Kind != syntax.NodeUnary || at.Op != syntax.And {
		return false
	}
	switch c.tree.Node(c.strip(at.A)).Kind {
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex:
	default:
		return false
	}
	if x := c.expr(at.A); x.mode == modeInvalid {
		return true
	}
	written := c.typeName(target)
	c.report(diag.Diagnostic{
		Code:    diag.BorrowMisplaced,
		Message: "`&` lends a place of comeback, and `" + written + "` is an address",
		Primary: diag.Label{Span: source.Span{Start: at.Span.Start, End: at.Span.Start + 1}, Text: "a borrow is no address that could be converted"},
		Notes:   []string{"a borrow is known to the compiler as long as it lasts; behind a raw pointer it knows nothing, so the address of a place is asked for by name"},
		Fixes:   []diag.Fix{{Span: at.Span, Replacement: c.unsafeName() + ".Addr(" + c.tree.Text(c.strip(arg)) + ")", Text: "take the address of the place"}},
	})
	return true
}

// failsInC says of a call that is to fill two names, where it calls a function of C, how a program learns why it failed.
func (c *checker) failsInC(d *diag.Diagnostic, value int32) {
	call := c.info.Calls[c.strip(value)]
	if call.Kind != CallFunc || c.tree.Node(c.strip(value)).Kind != syntax.NodeCall || !c.info.Funcs[call.Func].Extern {
		return
	}
	d.Notes = []string{"a function of C returns one value, which often says that it failed, with -1 or a null pointer; the number of the error stands elsewhere"}
	d.Help = []string{"take the value alone, and where it says so read the number with `" + c.cName() + ".Errno()`, right behind the call"}
}
