package rtir

// floatGroup writes a floating point number as the shortest decimal that reads back
// as the same value: `1.5`, `0.1`, `100`, and with an exponent below 1e-6 and from
// 1e21 on, as in `1e+21`. The C library produces the digits; the routine asks for one
// digit more until the text reads back as the value it was given. At each length it
// tries the decimal nearest to the value and, when that one is nearer to zero and
// does not read back, the next one up: at a power of two the floats below are twice
// as close together as those above, so the next decimal up may read back as the
// value where the nearest one reads back as the float below it.
func floatGroup() Group {
	return Group{
		Name:     "float",
		Routines: []string{"cb.print.float"},
		Needs:    []string{"out"},
		Declares: []string{"i32 @snprintf(ptr, i64, ptr, ...)", "double @strtod(ptr, ptr)", "float @strtof(ptr, ptr)", "double @llvm.fabs.f64(double)"},
		Text: `@cb.text.nan = private unnamed_addr constant [3 x i8] c"NaN"
@cb.text.posinf = private unnamed_addr constant [4 x i8] c"+Inf"
@cb.text.neginf = private unnamed_addr constant [4 x i8] c"-Inf"
@cb.text.efmt = private unnamed_addr constant [5 x i8] c"%.*e\00"

; single says that x came from a float32, whose shortest decimal is shorter.
define internal void @cb.print.float(double %x, i1 %single) {
entry:
  %buf = alloca [40 x i8]
  %digits = alloca [24 x i8]
  %p = alloca i32
  %i = alloca i64
  %nd = alloca i64
  %exp = alloca i64
  %k = alloca i64
  %raised = alloca i8
  %nan = fcmp uno double %x, 0.0
  br i1 %nan, label %isnan, label %notnan
isnan:
  call void @cb.out.bytes(ptr @cb.text.nan, i64 3)
  ret void
notnan:
  %pinf = fcmp oeq double %x, 0x7FF0000000000000
  br i1 %pinf, label %ispinf, label %notpinf
ispinf:
  call void @cb.out.bytes(ptr @cb.text.posinf, i64 4)
  ret void
notpinf:
  %ninf = fcmp oeq double %x, 0xFFF0000000000000
  br i1 %ninf, label %isninf, label %finite
isninf:
  call void @cb.out.bytes(ptr @cb.text.neginf, i64 4)
  ret void
finite:
  store i32 0, ptr %p
  store i8 0, ptr %raised
  br label %try

; Format with p digits after the first, read the text back, and stop when it is x
; again. 17 digits always are.
try:
  %pv = load i32, ptr %p
  %ignored = call i32 (ptr, i64, ptr, ...) @snprintf(ptr %buf, i64 40, ptr @cb.text.efmt, i32 %pv, double %x)
  br label %read
read:
  br i1 %single, label %back32, label %back64
back32:
  %f = call float @strtof(ptr %buf, ptr null)
  %fd = fpext float %f to double
  br label %compare
back64:
  %d = call double @strtod(ptr %buf, ptr null)
  br label %compare
compare:
  %back = phi double [ %fd, %back32 ], [ %d, %back64 ]
  %same = fcmp oeq double %back, %x
  br i1 %same, label %parse, label %differs

; The text reads back as another float. When it is the one nearer to zero, the next
; decimal of this length is tried, once: its last digit is raised by one, and a 9
; becomes a 0 with the digit before it raised.
differs:
  %was = load i8, ptr %raised
  %first = icmp eq i8 %was, 0
  %aback = call double @llvm.fabs.f64(double %back)
  %ax = call double @llvm.fabs.f64(double %x)
  %short = fcmp olt double %aback, %ax
  %go = and i1 %first, %short
  br i1 %go, label %raise, label %longer
raise:
  store i8 1, ptr %raised
  store i64 0, ptr %i
  br label %seek
seek:
  %si = load i64, ptr %i
  %sep = getelementptr inbounds [40 x i8], ptr %buf, i64 0, i64 %si
  %sec = load i8, ptr %sep
  %ate = icmp eq i8 %sec, 101
  br i1 %ate, label %carry, label %seeknext
seeknext:
  %si2 = add i64 %si, 1
  store i64 %si2, ptr %i
  br label %seek
carry:
  %ci = load i64, ptr %i
  %atstart = icmp eq i64 %ci, 0
  br i1 %atstart, label %longer, label %before
before:
  %cj = sub i64 %ci, 1
  store i64 %cj, ptr %i
  %rp = getelementptr inbounds [40 x i8], ptr %buf, i64 0, i64 %cj
  %rc = load i8, ptr %rp
  %lo = icmp uge i8 %rc, 48
  %hi = icmp ule i8 %rc, 57
  %isdigit = and i1 %lo, %hi
  br i1 %isdigit, label %adigit, label %carry
adigit:
  %nine = icmp eq i8 %rc, 57
  br i1 %nine, label %wrap, label %plus
wrap:
  store i8 48, ptr %rp
  br label %carry
plus:
  %rn = add i8 %rc, 1
  store i8 %rn, ptr %rp
  br label %read

; One digit more. 17 digits always read back; the text is written again, since a
; raise may have changed it.
longer:
  %last = icmp sge i32 %pv, 16
  br i1 %last, label %final, label %more
final:
  %again = call i32 (ptr, i64, ptr, ...) @snprintf(ptr %buf, i64 40, ptr @cb.text.efmt, i32 %pv, double %x)
  br label %parse
more:
  %pn = add i32 %pv, 1
  store i32 %pn, ptr %p
  store i8 0, ptr %raised
  br label %try

; buf holds [-]d[.ddd]e[+-]XX. Gather the digits and the exponent.
parse:
  %b0 = load i8, ptr %buf
  %neg = icmp eq i8 %b0, 45
  %start = zext i1 %neg to i64
  store i64 %start, ptr %i
  store i64 0, ptr %nd
  br label %mant
mant:
  %iv = load i64, ptr %i
  %cp = getelementptr inbounds [40 x i8], ptr %buf, i64 0, i64 %iv
  %c = load i8, ptr %cp
  %inext = add i64 %iv, 1
  store i64 %inext, ptr %i
  %ise = icmp eq i8 %c, 101
  br i1 %ise, label %expsign, label %note
note:
  %isdot = icmp eq i8 %c, 46
  br i1 %isdot, label %mant, label %digit
digit:
  %ndv = load i64, ptr %nd
  %dp = getelementptr inbounds [24 x i8], ptr %digits, i64 0, i64 %ndv
  store i8 %c, ptr %dp
  %ndn = add i64 %ndv, 1
  store i64 %ndn, ptr %nd
  br label %mant
expsign:
  %iv2 = load i64, ptr %i
  %sp = getelementptr inbounds [40 x i8], ptr %buf, i64 0, i64 %iv2
  %sc = load i8, ptr %sp
  %eneg = icmp eq i8 %sc, 45
  %iv3 = add i64 %iv2, 1
  store i64 %iv3, ptr %i
  store i64 0, ptr %exp
  br label %expdigits
expdigits:
  %iv4 = load i64, ptr %i
  %ep = getelementptr inbounds [40 x i8], ptr %buf, i64 0, i64 %iv4
  %ec = load i8, ptr %ep
  %end = icmp eq i8 %ec, 0
  br i1 %end, label %expdone, label %expdigit
expdigit:
  %ev = load i64, ptr %exp
  %e10 = mul i64 %ev, 10
  %ed = zext i8 %ec to i64
  %ed0 = sub i64 %ed, 48
  %en = add i64 %e10, %ed0
  store i64 %en, ptr %exp
  %iv5 = add i64 %iv4, 1
  store i64 %iv5, ptr %i
  br label %expdigits
expdone:
  %eabs = load i64, ptr %exp
  %eminus = sub i64 0, %eabs
  %e = select i1 %eneg, i64 %eminus, i64 %eabs
  %small = icmp slt i64 %e, -6
  %large = icmp sge i64 %e, 21
  %sci = or i1 %small, %large
  br i1 %sci, label %asis, label %plain

; With an exponent, the text the C library produced is the text wanted.
asis:
  %total = load i64, ptr %i
  call void @cb.out.bytes(ptr %buf, i64 %total)
  ret void

plain:
  br i1 %neg, label %sign, label %body
sign:
  call void @cb.out.byte(i8 45)
  br label %body
body:
  %count = load i64, ptr %nd
  %whole = icmp sge i64 %e, 0
  br i1 %whole, label %intpart, label %fraction

; The digits 0 to e come before the point, with zeros where the digits have run out.
intpart:
  store i64 0, ptr %k
  br label %intloop
intloop:
  %kv = load i64, ptr %k
  %kin = icmp sle i64 %kv, %e
  br i1 %kin, label %intdigit, label %intdone
intdigit:
  %have = icmp slt i64 %kv, %count
  br i1 %have, label %intreal, label %intzero
intreal:
  %ip = getelementptr inbounds [24 x i8], ptr %digits, i64 0, i64 %kv
  %ic = load i8, ptr %ip
  call void @cb.out.byte(i8 %ic)
  br label %intnext
intzero:
  call void @cb.out.byte(i8 48)
  br label %intnext
intnext:
  %kn = add i64 %kv, 1
  store i64 %kn, ptr %k
  br label %intloop
intdone:
  %e1 = add i64 %e, 1
  %rest = icmp sgt i64 %count, %e1
  br i1 %rest, label %tail, label %out
tail:
  call void @cb.out.byte(i8 46)
  %tp = getelementptr inbounds [24 x i8], ptr %digits, i64 0, i64 %e1
  %tn = sub i64 %count, %e1
  call void @cb.out.bytes(ptr %tp, i64 %tn)
  br label %out

; Below 1: a zero and the point, then the zeros the exponent asks for, then every digit.
fraction:
  call void @cb.out.byte(i8 48)
  call void @cb.out.byte(i8 46)
  %zeros = sub i64 -1, %e
  store i64 0, ptr %k
  br label %zloop
zloop:
  %zk = load i64, ptr %k
  %zin = icmp slt i64 %zk, %zeros
  br i1 %zin, label %zput, label %zdone
zput:
  call void @cb.out.byte(i8 48)
  %zn = add i64 %zk, 1
  store i64 %zn, ptr %k
  br label %zloop
zdone:
  call void @cb.out.bytes(ptr %digits, i64 %count)
  br label %out
out:
  ret void
}
`,
	}
}
