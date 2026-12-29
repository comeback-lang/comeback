package rtir

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// cGroups call the functions of the C library that take or give a size, one group for
// each, so that a program declares only those it calls. The other routines count sizes
// with 64 bits, and C counts them in size_t, whose width is the target's: these
// routines are the one place where the two meet. On a target with 64 bit sizes each
// routine only passes its call on, and the optimizer removes it.
func cGroups(on target.Target) []Group {
	wide := on.Layout.Pointer != 4
	text := wideC
	if !wide {
		text = narrowC(on.Layout.Max)
	}
	parts := strings.Split(text, "\n\n")
	names := []string{"write", "calloc", "memcmp", "getentropy", "snprintf.e"}
	narrow := []string{"i32 @write(i32, ptr, i32)", "ptr @calloc(i32, i32)", "i32 @memcmp(ptr, ptr, i32)", "i32 @getentropy(ptr, i32)", "i32 @snprintf(ptr, i32, ptr, ...)"}
	full := []string{declWrite, declCalloc, declMemcmp, declGetentropy, "i32 @snprintf(ptr, i64, ptr, ...)"}
	groups := []Group{}
	for i, name := range names {
		g := Group{Name: "c." + name, Routines: []string{"cb.c." + name}, Declares: []string{full[i]}, Text: parts[i] + "\n"}
		if !wide {
			g.Declares = []string{narrow[i]}
		}
		groups = append(groups, g)
	}
	return groups
}

// errnoGroup has what sets the number of the last error of C, for `c.SetErrno`. A function that C calls leaves the number
// as it was, and what it sets itself is kept for its end, at an address that the goroutine knows: in its record, or in a
// variable where there is only one.
func errnoGroup(on target.Target) Group {
	where, room := "  %where = getelementptr inbounds i8, ptr @cb.errno.kept, i64 0\n", "@cb.errno.kept = internal global ptr null\n\n"
	g := Group{
		Name:      "errno",
		Routines:  []string{"cb.errno.set", "cb.errno.keep"},
		Declares:  []string{ErrnoFunction(on)},
		Unwatched: true,
	}
	if !on.WASI {
		g.Needs = []string{"routine"}
		where, room = "  %self = call ptr @cb.go.self()\n  %where = getelementptr inbounds i8, ptr %self, i64 "+strconv.Itoa(StackErrno)+"\n", ""
	}
	g.Text = room + `; Sets the number, for the program and for C, which finds it once the function that it called returns.
define internal void @cb.errno.set(i32 %number) {
entry:
  %own = call ` + ErrnoFunction(on) + `
  store i32 %number, ptr %own
` + where + `  %at = load ptr, ptr %where
  %none = icmp eq ptr %at, null
  br i1 %none, label %done, label %called
called:
  store i32 %number, ptr %at
  br label %done
done:
  ret void
}

; Has the number kept at an address, and returns the one from before: a function that C has called may call C, which
; calls another.
define internal ptr @cb.errno.keep(ptr %at) alwaysinline {
entry:
` + where + `  %before = load ptr, ptr %where
  store ptr %at, ptr %where
  ret ptr %before
}
`
	return g
}

// wideC is the text of cGroups on a target whose size_t has 64 bits: one routine for
// each function, in the order of cGroups, separated by an empty line.
const wideC = `define internal i64 @cb.c.write(i32 %fd, ptr %p, i64 %n) alwaysinline {
entry:
  %w = call i64 @write(i32 %fd, ptr %p, i64 %n)
  ret i64 %w
}

define internal ptr @cb.c.calloc(i64 %n) alwaysinline {
entry:
  %p = call ptr @calloc(i64 1, i64 %n)
  ret ptr %p
}

define internal i32 @cb.c.memcmp(ptr %a, ptr %b, i64 %n) alwaysinline {
entry:
  %c = call i32 @memcmp(ptr %a, ptr %b, i64 %n)
  ret i32 %c
}

define internal i32 @cb.c.getentropy(ptr %p, i64 %n) alwaysinline {
entry:
  %r = call i32 @getentropy(ptr %p, i64 %n)
  ret i32 %r
}

; snprintf with the one format the routines give it: a precision and a double.
define internal i32 @cb.c.snprintf.e(ptr %buf, i64 %n, ptr %fmt, i32 %pv, double %x) alwaysinline {
entry:
  %r = call i32 (ptr, i64, ptr, ...) @snprintf(ptr %buf, i64 %n, ptr %fmt, i32 %pv, double %x)
  ret i32 %r
}`

// narrowC is the text of cGroups on a target whose size_t has 32 bits, in the same
// order. A value and one allocation take at most most bytes there, which 32 bits hold,
// and every size the routines pass is the size of a value, of a piece of one, or of a
// constant buffer: so no size loses bits on the way. calloc is where a size computed by
// the program comes in, and a request for more than most bytes gets no memory, which
// the caller reports as the end of memory.
func narrowC(most int64) string {
	return `define internal i64 @cb.c.write(i32 %fd, ptr %p, i64 %n) alwaysinline {
entry:
  %n32 = trunc i64 %n to i32
  %w = call i32 @write(i32 %fd, ptr %p, i32 %n32)
  %w64 = sext i32 %w to i64
  ret i64 %w64
}

define internal ptr @cb.c.calloc(i64 %n) alwaysinline {
entry:
  %over = icmp ugt i64 %n, ` + strconv.FormatInt(most, 10) + `
  br i1 %over, label %none, label %get
none:
  ret ptr null
get:
  %n32 = trunc i64 %n to i32
  %p = call ptr @calloc(i32 1, i32 %n32)
  ret ptr %p
}

define internal i32 @cb.c.memcmp(ptr %a, ptr %b, i64 %n) alwaysinline {
entry:
  %n32 = trunc i64 %n to i32
  %c = call i32 @memcmp(ptr %a, ptr %b, i32 %n32)
  ret i32 %c
}

define internal i32 @cb.c.getentropy(ptr %p, i64 %n) alwaysinline {
entry:
  %n32 = trunc i64 %n to i32
  %r = call i32 @getentropy(ptr %p, i32 %n32)
  ret i32 %r
}

; snprintf with the one format the routines give it: a precision and a double.
define internal i32 @cb.c.snprintf.e(ptr %buf, i64 %n, ptr %fmt, i32 %pv, double %x) alwaysinline {
entry:
  %n32 = trunc i64 %n to i32
  %r = call i32 (ptr, i32, ptr, ...) @snprintf(ptr %buf, i32 %n32, ptr %fmt, i32 %pv, double %x)
  ret i32 %r
}`
}
