package emit

import (
	"strings"
	"testing"
)

const agreeing = `declare i32 @printf(ptr noundef, ...)
declare signext i16 @short(i16 signext, ptr byval(%pair) align 8)
declare void @llvm.memset.p0.i64(ptr, i8, i64, i1)

define internal void @main.work(ptr %p0, i64 %p1, { ptr, i64, i64 } %p2) noinline "probe-stack"="inline-asm" {
entry:
  %t1 = call i32 (ptr, ...) @printf(ptr @text, i64 %p1, double 0x3FF0000000000000)
  %t2 = call signext i16 @short(i16 signext 3, ptr byval(%pair) align 8 %p0)
  call void @llvm.memset.p0.i64(ptr %p0, i8 0, i64 ptrtoint (ptr getelementptr ({ i64, i64 }, ptr null, i32 1) to i64), i1 false)
  call void %p0(ptr @main.work, i64 1)
  call void asm sideeffect "", "~{memory}"()
  ret void
}

define internal { i64, i64 } @"main.pair[int]"([4 x i8] %a, <2 x i64> %b) {
entry:
  %v = load { i64, i64 }, ptr @text
  ret { i64, i64 } %v
}

define i32 @main() {
entry:
  invoke void @main.work(ptr null, i64 1, { ptr, i64, i64 } { ptr null, i64 0, i64 0 }) to label %a unwind label %b, !dbg !3
a:
  %v = call {i64, i64} @"main.pair[int]"([4 x i8] c"ab,(", <2 x i64> zeroinitializer), !dbg !4
  ret i32 0
b:
  unreachable
}
`

func TestCallsAgreeWithTheirDefinitions(t *testing.T) {
	if wrong := disagreement(agreeing); wrong != "" {
		t.Fatal(wrong)
	}
	for _, c := range []struct{ from, to, says string }{
		{"invoke void @main.work(ptr null, i64 1, ", "invoke void @main.work(ptr null, ", "a call of @main.work as void(ptr, {ptr,i64,i64}) in @main, which is defined as void(ptr, i64, {ptr,i64,i64})"},
		{"invoke void @main.work(ptr null, i64 1", "invoke void @main.work(ptr null, i32 1", "a call of @main.work as void(ptr, i32, {ptr,i64,i64}) in @main, which is defined as void(ptr, i64, {ptr,i64,i64})"},
		{"call {i64, i64} @", "call {i64, i32} @", "a call of @\"main.pair[int]\" as {i64,i32}([4xi8], <2xi64>) in @main, which is defined as {i64,i64}([4xi8], <2xi64>)"},
		{"%v = call {i64, i64} @", "call void @", "a call of @\"main.pair[int]\" as void([4xi8], <2xi64>) in @main, which is defined as {i64,i64}([4xi8], <2xi64>)"},
		{"@printf(ptr @text, i64 %p1, double 0x3FF0000000000000)", "@printf(i64 %p1)", "a call of @printf as i32(i64) in @main.work, which is defined as i32(ptr, ...)"},
		{"zeroinitializer)", "zeroinitializer, i64 9)", "a call of @\"main.pair[int]\" as {i64,i64}([4xi8], <2xi64>, i64) in @main, which is defined as {i64,i64}([4xi8], <2xi64>)"},
		{"i16 @short(i16 signext 3, ptr", "i16 @short(i16 signext 3, i64", "a call of @short as i16(i16, i64) in @main.work, which is defined as i16(i16, ptr)"},
	} {
		if strings.Count(agreeing, c.from) != 1 {
			t.Fatalf("%q does not stand in the module once", c.from)
		}
		if got := disagreement(strings.Replace(agreeing, c.from, c.to, 1)); got != c.says {
			t.Errorf("%s\n got %q\nwant %q", c.to, got, c.says)
		}
	}
}
