package rtir

const (
	declUmax    = "i64 @llvm.umax.i64(i64, i64)"
	declUmul    = "{ i64, i1 } @llvm.umul.with.overflow.i64(i64, i64)"
	declMemmove = "void @llvm.memmove.p0.p0.i64(ptr, ptr, i64, i1)"
)

// sliceGroup makes and grows slices. A slice is a pointer to its elements, a length
// and a capacity; size is the size of one element in bytes.
func sliceGroup() Group {
	return Group{
		Name:     "slice",
		Routines: []string{"cb.slice.make", "cb.slice.grow", "cb.slice.append"},
		Needs:    []string{"alloc"},
		Declares: []string{declUmax, declUmul, declMemcpy, declMemmove, declFree},
		Text: `; A new slice of n elements with room for c, all zero. The caller has checked that
; 0 <= n <= c.
define internal { ptr, i64, i64 } @cb.slice.make(i64 %n, i64 %c, i64 %size) {
entry:
  %product = call { i64, i1 } @llvm.umul.with.overflow.i64(i64 %c, i64 %size)
  %bytes = extractvalue { i64, i1 } %product, 0
  %over = extractvalue { i64, i1 } %product, 1
  br i1 %over, label %toobig, label %get
toobig:
  call void @runtime.exhausted()
  unreachable
get:
  %p = call ptr @cb.alloc(i64 %bytes)
  %s0 = insertvalue { ptr, i64, i64 } poison, ptr %p, 0
  %s1 = insertvalue { ptr, i64, i64 } %s0, i64 %n, 1
  %s2 = insertvalue { ptr, i64, i64 } %s1, i64 %c, 2
  ret { ptr, i64, i64 } %s2
}

; The slice made extra elements longer. When its buffer has no room for them, the
; elements move to a new buffer of at least twice the size, and the old buffer stays:
; the caller gives it back. A length is never above the largest int: elements that take
; no room could otherwise be counted past it. What lies past the length of a buffer owns
; nothing.
define internal { ptr, i64, i64 } @cb.slice.regrow(ptr %p, i64 %n, i64 %c, i64 %extra, i64 %size) {
entry:
  %need = add i64 %n, %extra
  %toolong = icmp slt i64 %need, 0
  br i1 %toolong, label %toobig, label %count
toobig:
  call void @runtime.exhausted()
  unreachable
count:
  %fits = icmp ule i64 %need, %c
  br i1 %fits, label %same, label %move
same:
  %a0 = insertvalue { ptr, i64, i64 } poison, ptr %p, 0
  %a1 = insertvalue { ptr, i64, i64 } %a0, i64 %need, 1
  %a2 = insertvalue { ptr, i64, i64 } %a1, i64 %c, 2
  ret { ptr, i64, i64 } %a2
move:
  %twice = shl i64 %c, 1
  %past = icmp slt i64 %twice, 0
  %double = select i1 %past, i64 %need, i64 %twice
  %atleast = call i64 @llvm.umax.i64(i64 %double, i64 %need)
  %room = call i64 @llvm.umax.i64(i64 %atleast, i64 4)
  %fresh = call { ptr, i64, i64 } @cb.slice.make(i64 %need, i64 %room, i64 %size)
  %q = extractvalue { ptr, i64, i64 } %fresh, 0
  %bytes = mul i64 %n, %size
  call void @llvm.memcpy.p0.p0.i64(ptr %q, ptr %p, i64 %bytes, i1 false)
  ret { ptr, i64, i64 } %fresh
}

; Gives back the buffer p of a slice whose elements moved to the buffer q.
define internal void @cb.slice.left(ptr %p, ptr %q) {
entry:
  %moved = icmp ne ptr %p, %q
  br i1 %moved, label %free, label %done
free:
  call void @free(ptr %p)
  br label %done
done:
  ret void
}

; The slice made extra elements longer, in its buffer or in a new one.
define internal { ptr, i64, i64 } @cb.slice.grow(ptr %p, i64 %n, i64 %c, i64 %extra, i64 %size) {
entry:
  %grown = call { ptr, i64, i64 } @cb.slice.regrow(ptr %p, i64 %n, i64 %c, i64 %extra, i64 %size)
  %q = extractvalue { ptr, i64, i64 } %grown, 0
  call void @cb.slice.left(ptr %p, ptr %q)
  ret { ptr, i64, i64 } %grown
}

; The slice with count more elements, copied from src. src may be the slice itself, or
; a part of it: the old buffer is given back only when the elements are copied.
define internal { ptr, i64, i64 } @cb.slice.append(ptr %p, i64 %n, i64 %c, ptr %src, i64 %count, i64 %size) {
entry:
  %grown = call { ptr, i64, i64 } @cb.slice.regrow(ptr %p, i64 %n, i64 %c, i64 %count, i64 %size)
  %q = extractvalue { ptr, i64, i64 } %grown, 0
  %offset = mul i64 %n, %size
  %at = getelementptr inbounds i8, ptr %q, i64 %offset
  %bytes = mul i64 %count, %size
  call void @llvm.memmove.p0.p0.i64(ptr %at, ptr %src, i64 %bytes, i1 false)
  call void @cb.slice.left(ptr %p, ptr %q)
  ret { ptr, i64, i64 } %grown
}
`,
	}
}

// utf8Group reads and writes characters in UTF-8, and converts between strings,
// bytes and characters. A sequence of bytes that is not valid UTF-8 reads as the
// replacement character U+FFFD, one byte at a time, as in Go.
func utf8Group() Group {
	return Group{
		Name: "utf8",
		Routines: []string{
			"cb.utf8.decode", "cb.string.fromrune", "cb.string.tobytes", "cb.string.frombytes",
			"cb.string.torunes", "cb.string.fromrunes",
		},
		Needs:    []string{"alloc", "slice", "string"},
		Declares: []string{declMemcpy},
		Text: `; The low six bits of a continuation byte, or -1 when the byte is not one.
define internal i64 @cb.utf8.cont(ptr %p) {
entry:
  %c = load i8, ptr %p
  %b = zext i8 %c to i64
  %top = and i64 %b, 192
  %is = icmp eq i64 %top, 128
  %low = and i64 %b, 63
  %r = select i1 %is, i64 %low, i64 -1
  ret i64 %r
}

; Reads the character that starts at byte at of the n bytes at p, with at < n. The
; result holds the character in its low 32 bits and the number of bytes it takes above
; them.
define internal i64 @cb.utf8.decode(ptr %p, i64 %n, i64 %at) {
entry:
  %p0 = getelementptr inbounds i8, ptr %p, i64 %at
  %c0 = load i8, ptr %p0
  %b0 = zext i8 %c0 to i64
  %left = sub i64 %n, %at
  %p1 = getelementptr inbounds i8, ptr %p0, i64 1
  %p2 = getelementptr inbounds i8, ptr %p0, i64 2
  %p3 = getelementptr inbounds i8, ptr %p0, i64 3
  %ascii = icmp ult i64 %b0, 128
  br i1 %ascii, label %one, label %multi
one:
  %r1 = or i64 %b0, 4294967296
  ret i64 %r1
multi:
  ; 0x80 to 0xC1 start no character: continuation bytes, and two leads that could
  ; only spell a character the long way.
  %nolead = icmp ult i64 %b0, 194
  br i1 %nolead, label %bad, label %lead
lead:
  %is2 = icmp ult i64 %b0, 224
  br i1 %is2, label %two, label %longer
two:
  %has2 = icmp uge i64 %left, 2
  br i1 %has2, label %tworead, label %bad
tworead:
  %t1 = call i64 @cb.utf8.cont(ptr %p1)
  %tok = icmp sge i64 %t1, 0
  br i1 %tok, label %twomake, label %bad
twomake:
  %th = and i64 %b0, 31
  %ths = shl i64 %th, 6
  %tv = or i64 %ths, %t1
  %r2 = or i64 %tv, 8589934592
  ret i64 %r2
longer:
  %is3 = icmp ult i64 %b0, 240
  br i1 %is3, label %three, label %four
three:
  %has3 = icmp uge i64 %left, 3
  br i1 %has3, label %threeread, label %bad
threeread:
  %u1 = call i64 @cb.utf8.cont(ptr %p1)
  %u2 = call i64 @cb.utf8.cont(ptr %p2)
  %u12 = or i64 %u1, %u2
  %uok = icmp sge i64 %u12, 0
  br i1 %uok, label %threemake, label %bad
threemake:
  %uh = and i64 %b0, 15
  %uhs = shl i64 %uh, 12
  %ums = shl i64 %u1, 6
  %uva = or i64 %uhs, %ums
  %uv = or i64 %uva, %u2
  ; Not the long way for a short character, and not half of a surrogate pair.
  %ushort = icmp ult i64 %uv, 2048
  %ulo = icmp uge i64 %uv, 55296
  %uhi = icmp ule i64 %uv, 57343
  %usur = and i1 %ulo, %uhi
  %ubad = or i1 %ushort, %usur
  br i1 %ubad, label %bad, label %threeret
threeret:
  %r3 = or i64 %uv, 12884901888
  ret i64 %r3
four:
  %is4 = icmp ult i64 %b0, 245
  %has4 = icmp uge i64 %left, 4
  %try4 = and i1 %is4, %has4
  br i1 %try4, label %fourread, label %bad
fourread:
  %v1 = call i64 @cb.utf8.cont(ptr %p1)
  %v2 = call i64 @cb.utf8.cont(ptr %p2)
  %v3 = call i64 @cb.utf8.cont(ptr %p3)
  %v12 = or i64 %v1, %v2
  %v123 = or i64 %v12, %v3
  %vok = icmp sge i64 %v123, 0
  br i1 %vok, label %fourmake, label %bad
fourmake:
  %vh = and i64 %b0, 7
  %vhs = shl i64 %vh, 18
  %v1s = shl i64 %v1, 12
  %v2s = shl i64 %v2, 6
  %vva = or i64 %vhs, %v1s
  %vvb = or i64 %vva, %v2s
  %vv = or i64 %vvb, %v3
  %vshort = icmp ult i64 %vv, 65536
  %vlong = icmp ugt i64 %vv, 1114111
  %vbad = or i1 %vshort, %vlong
  br i1 %vbad, label %bad, label %fourret
fourret:
  %r4 = or i64 %vv, 17179869184
  ret i64 %r4
bad:
  ; U+FFFD, one byte long
  ret i64 4295032829
}

; Stores the byte (value & 63) | mark at buf[index].
define internal void @cb.utf8.put(ptr %buf, i64 %index, i64 %value, i64 %mark) {
entry:
  %low = and i64 %value, 63
  %byte = or i64 %low, %mark
  %b = trunc i64 %byte to i8
  %at = getelementptr inbounds i8, ptr %buf, i64 %index
  store i8 %b, ptr %at
  ret void
}

; Writes a character at buf in UTF-8 and returns the number of bytes, 1 to 4. A value
; that is no character is written as U+FFFD.
define internal i64 @cb.utf8.encode(ptr %buf, i64 %rune) {
entry:
  %neg = icmp slt i64 %rune, 0
  %big = icmp sgt i64 %rune, 1114111
  %slo = icmp sge i64 %rune, 55296
  %shi = icmp sle i64 %rune, 57343
  %sur = and i1 %slo, %shi
  %bad0 = or i1 %neg, %big
  %bad = or i1 %bad0, %sur
  %r = select i1 %bad, i64 65533, i64 %rune
  %r6 = lshr i64 %r, 6
  %r12 = lshr i64 %r, 12
  %r18 = lshr i64 %r, 18
  %is1 = icmp ult i64 %r, 128
  br i1 %is1, label %one, label %more1
one:
  %a = trunc i64 %r to i8
  store i8 %a, ptr %buf
  ret i64 1
more1:
  %is2 = icmp ult i64 %r, 2048
  br i1 %is2, label %two, label %more2
two:
  call void @cb.utf8.put(ptr %buf, i64 0, i64 %r6, i64 192)
  call void @cb.utf8.put(ptr %buf, i64 1, i64 %r, i64 128)
  ret i64 2
more2:
  %is3 = icmp ult i64 %r, 65536
  br i1 %is3, label %three, label %four
three:
  call void @cb.utf8.put(ptr %buf, i64 0, i64 %r12, i64 224)
  call void @cb.utf8.put(ptr %buf, i64 1, i64 %r6, i64 128)
  call void @cb.utf8.put(ptr %buf, i64 2, i64 %r, i64 128)
  ret i64 3
four:
  call void @cb.utf8.put(ptr %buf, i64 0, i64 %r18, i64 240)
  call void @cb.utf8.put(ptr %buf, i64 1, i64 %r12, i64 128)
  call void @cb.utf8.put(ptr %buf, i64 2, i64 %r6, i64 128)
  call void @cb.utf8.put(ptr %buf, i64 3, i64 %r, i64 128)
  ret i64 4
}

; string(r): the string of one character
define internal { ptr, i64, ptr } @cb.string.fromrune(i64 %rune) {
entry:
  %o = call ptr @cb.string.new(i64 4)
  %p = getelementptr inbounds i8, ptr %o, i64 8
  %n = call i64 @cb.utf8.encode(ptr %p, i64 %rune)
  %s0 = insertvalue { ptr, i64, ptr } poison, ptr %p, 0
  %s1 = insertvalue { ptr, i64, ptr } %s0, i64 %n, 1
  %s2 = insertvalue { ptr, i64, ptr } %s1, ptr %o, 2
  ret { ptr, i64, ptr } %s2
}

; []byte(s): a slice with a copy of the bytes
define internal { ptr, i64, i64 } @cb.string.tobytes(ptr %p, i64 %n) {
entry:
  %s = call { ptr, i64, i64 } @cb.slice.make(i64 %n, i64 %n, i64 1)
  %q = extractvalue { ptr, i64, i64 } %s, 0
  call void @llvm.memcpy.p0.p0.i64(ptr %q, ptr %p, i64 %n, i1 false)
  ret { ptr, i64, i64 } %s
}

; string(b): a string with a copy of the bytes
define internal { ptr, i64, ptr } @cb.string.frombytes(ptr %p, i64 %n) {
entry:
  %none = icmp eq i64 %n, 0
  br i1 %none, label %empty, label %some
empty:
  ret { ptr, i64, ptr } zeroinitializer
some:
  %o = call ptr @cb.string.new(i64 %n)
  %q = getelementptr inbounds i8, ptr %o, i64 8
  call void @llvm.memcpy.p0.p0.i64(ptr %q, ptr %p, i64 %n, i1 false)
  %s0 = insertvalue { ptr, i64, ptr } poison, ptr %q, 0
  %s1 = insertvalue { ptr, i64, ptr } %s0, i64 %n, 1
  %s2 = insertvalue { ptr, i64, ptr } %s1, ptr %o, 2
  ret { ptr, i64, ptr } %s2
}

; []rune(s): the characters of a string. They are counted first, then stored.
define internal { ptr, i64, i64 } @cb.string.torunes(ptr %p, i64 %n) {
entry:
  %i = alloca i64
  %k = alloca i64
  store i64 0, ptr %i
  store i64 0, ptr %k
  br label %count
count:
  %ci = load i64, ptr %i
  %cmore = icmp ult i64 %ci, %n
  br i1 %cmore, label %cstep, label %counted
cstep:
  %cd = call i64 @cb.utf8.decode(ptr %p, i64 %n, i64 %ci)
  %csize = lshr i64 %cd, 32
  %cnext = add i64 %ci, %csize
  store i64 %cnext, ptr %i
  %ck = load i64, ptr %k
  %ck1 = add i64 %ck, 1
  store i64 %ck1, ptr %k
  br label %count
counted:
  %total = load i64, ptr %k
  %s = call { ptr, i64, i64 } @cb.slice.make(i64 %total, i64 %total, i64 4)
  %q = extractvalue { ptr, i64, i64 } %s, 0
  store i64 0, ptr %i
  store i64 0, ptr %k
  br label %fill
fill:
  %fi = load i64, ptr %i
  %fmore = icmp ult i64 %fi, %n
  br i1 %fmore, label %fstep, label %done
fstep:
  %fd = call i64 @cb.utf8.decode(ptr %p, i64 %n, i64 %fi)
  %fsize = lshr i64 %fd, 32
  %fnext = add i64 %fi, %fsize
  store i64 %fnext, ptr %i
  %fr = trunc i64 %fd to i32
  %fk = load i64, ptr %k
  %slot = getelementptr inbounds i32, ptr %q, i64 %fk
  store i32 %fr, ptr %slot
  %fk1 = add i64 %fk, 1
  store i64 %fk1, ptr %k
  br label %fill
done:
  ret { ptr, i64, i64 } %s
}

; string(r): the n characters at p, written in UTF-8. Four bytes for each are room
; enough.
define internal { ptr, i64, ptr } @cb.string.fromrunes(ptr %p, i64 %n) {
entry:
  %i = alloca i64
  %len = alloca i64
  %none = icmp eq i64 %n, 0
  br i1 %none, label %empty, label %some
empty:
  ret { ptr, i64, ptr } zeroinitializer
some:
  %room = shl i64 %n, 2
  %o = call ptr @cb.string.new(i64 %room)
  %q = getelementptr inbounds i8, ptr %o, i64 8
  store i64 0, ptr %i
  store i64 0, ptr %len
  br label %loop
loop:
  %iv = load i64, ptr %i
  %more = icmp ult i64 %iv, %n
  br i1 %more, label %step, label %done
step:
  %rp = getelementptr inbounds i32, ptr %p, i64 %iv
  %r32 = load i32, ptr %rp
  %r = sext i32 %r32 to i64
  %lv = load i64, ptr %len
  %at = getelementptr inbounds i8, ptr %q, i64 %lv
  %size = call i64 @cb.utf8.encode(ptr %at, i64 %r)
  %lnext = add i64 %lv, %size
  store i64 %lnext, ptr %len
  %inext = add i64 %iv, 1
  store i64 %inext, ptr %i
  br label %loop
done:
  %total = load i64, ptr %len
  %s0 = insertvalue { ptr, i64, ptr } poison, ptr %q, 0
  %s1 = insertvalue { ptr, i64, ptr } %s0, i64 %total, 1
  %s2 = insertvalue { ptr, i64, ptr } %s1, ptr %o, 2
  ret { ptr, i64, ptr } %s2
}
`,
	}
}
