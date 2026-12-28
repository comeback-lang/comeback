package rtir

import (
	"github.com/comeback-lang/comeback/internal/target"
)

// StaticText returns the module of LLVM IR that is linked into a static program on Linux beside its own.
// It holds the functions that gcc's unwinder and its library ask of glibc, and musl does not have. They
// are weak, so a musl that has one of them has its own used.
//
// They stand in a module of their own, since the names are not reserved for cb: a program may declare or
// define one of them.
func StaticText(on target.Target) string {
	text := findObjectText
	if on.Processor == "arm64" {
		text += getauxvalText
	}
	return text
}

// findObjectText has `_dl_find_object`, with which the unwinder finds the table of the frames for an
// address. The program is one file here, and nothing is loaded into it. What the unwinder reads of the
// answer is the last of its fields that are written.
const findObjectText = `
%cb.object = type { i64, ptr, ptr, ptr, ptr }
%cb.part = type { i32, i32, i64, i64, i64, i64, i64, i64 }

declare i32 @dl_iterate_phdr(ptr, ptr)

define weak i32 @_dl_find_object(ptr %pc, ptr %out) nounwind {
entry:
  %ask = alloca { ptr, ptr }
  store ptr %pc, ptr %ask
  %to = getelementptr { ptr, ptr }, ptr %ask, i32 0, i32 1
  store ptr %out, ptr %to
  %found = call i32 @dl_iterate_phdr(ptr @cb.object.look, ptr %ask)
  %is = icmp eq i32 %found, 1
  %answer = select i1 %is, i32 0, i32 -1
  ret i32 %answer
}

; Looks through the parts of one file in memory. It returns 1 when one of them holds the address and
; another is the table of the frames, and 0 to be given the next file.
define internal i32 @cb.object.look(ptr %file, i64 %size, ptr %ask) nounwind {
entry:
  %pc.at = load ptr, ptr %ask
  %pc = ptrtoint ptr %pc.at to i64
  %to = getelementptr { ptr, ptr }, ptr %ask, i32 0, i32 1
  %out = load ptr, ptr %to
  %base = load i64, ptr %file
  %parts.at = getelementptr i8, ptr %file, i64 16
  %parts = load ptr, ptr %parts.at
  %count.at = getelementptr i8, ptr %file, i64 24
  %count.short = load i16, ptr %count.at
  %count = zext i16 %count.short to i64
  br label %next
next:
  %i = phi i64 [ 0, %entry ], [ %i.after, %step ]
  %low = phi i64 [ 0, %entry ], [ %low.after, %step ]
  %high = phi i64 [ 0, %entry ], [ %high.after, %step ]
  %table = phi i64 [ 0, %entry ], [ %table.after, %step ]
  %more = icmp ult i64 %i, %count
  br i1 %more, label %step, label %done
step:
  %part = getelementptr %cb.part, ptr %parts, i64 %i
  %kind = load i32, ptr %part
  %where.at = getelementptr %cb.part, ptr %part, i32 0, i32 3
  %where = load i64, ptr %where.at
  %long.at = getelementptr %cb.part, ptr %part, i32 0, i32 6
  %long = load i64, ptr %long.at
  %start = add i64 %base, %where
  %end = add i64 %start, %long
  %loaded = icmp eq i32 %kind, 1
  %above = icmp uge i64 %pc, %start
  %below = icmp ult i64 %pc, %end
  %within = and i1 %above, %below
  %holds = and i1 %loaded, %within
  %low.after = select i1 %holds, i64 %start, i64 %low
  %high.after = select i1 %holds, i64 %end, i64 %high
  %frames = icmp eq i32 %kind, 1685382480
  %table.after = select i1 %frames, i64 %start, i64 %table
  %i.after = add i64 %i, 1
  br label %next
done:
  %in = icmp ne i64 %high, 0
  %has = icmp ne i64 %table, 0
  %both = and i1 %in, %has
  br i1 %both, label %answer, label %none
answer:
  store i64 0, ptr %out
  %low.to = getelementptr %cb.object, ptr %out, i32 0, i32 1
  store i64 %low, ptr %low.to
  %high.to = getelementptr %cb.object, ptr %out, i32 0, i32 2
  store i64 %high, ptr %high.to
  %map.to = getelementptr %cb.object, ptr %out, i32 0, i32 3
  store ptr null, ptr %map.to
  %table.to = getelementptr %cb.object, ptr %out, i32 0, i32 4
  store i64 %table, ptr %table.to
  ret i32 1
none:
  ret i32 0
}
`

// getauxvalText has `__getauxval`, with which gcc's library asks on arm64 whether the processor has the
// newer atomic operations.
const getauxvalText = `
declare i64 @getauxval(i64)

define weak i64 @__getauxval(i64 %kind) nounwind {
entry:
  %value = call i64 @getauxval(i64 %kind)
  ret i64 %value
}
`
