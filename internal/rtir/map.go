package rtir

import "strings"

const (
	declMemset     = "void @llvm.memset.p0.i64(ptr, i8, i64, i1)"
	declGetentropy = "i32 @getentropy(ptr, i64)"
	declFshl       = "i64 @llvm.fshl.i64(i64, i64, i64)"
)

// hashGroup turns values into the numbers a map files its keys under. Every run of a
// program mixes in a number of its own, so that no one can prepare keys that collide.
func hashGroup() Group {
	return Group{
		Name:     "hash",
		Routines: []string{"cb.hash.word", "cb.hash.bytes", "cb.hash.float", "cb.hash.seed"},
		Needs:    []string{"c.getentropy"},
		Declares: []string{declFshl},
		Text: `@cb.hash.seed.value = internal global i64 0

; The number of this run, which is asked of the system when the first map needs it, and is 0
; until then. Where several threads ask at once, the first answer that arrives stands for all. A
; system that gives none leaves a fixed number, which costs the protection and nothing else.
define internal i64 @cb.hash.seed() {
entry:
  %room = alloca i64
  %known = load atomic i64, ptr @cb.hash.seed.value monotonic, align 8
  %have = icmp ne i64 %known, 0
  br i1 %have, label %done, label %ask
ask:
  store i64 0, ptr %room
  %r = call i32 @cb.c.getentropy(ptr %room, i64 8)
  %given = icmp eq i32 %r, 0
  %drawn = load i64, ptr %room
  %some = icmp ne i64 %drawn, 0
  %ok = and i1 %given, %some
  %mine = select i1 %ok, i64 %drawn, i64 7046029254386353131
  %put = cmpxchg ptr @cb.hash.seed.value, i64 0, i64 %mine monotonic monotonic
  %other = extractvalue { i64, i1 } %put, 0
  %first = extractvalue { i64, i1 } %put, 1
  %agreed = select i1 %first, i64 %mine, i64 %other
  ret i64 %agreed
done:
  ret i64 %known
}

; Mixes 64 bits into a hash so far: every bit of either changes about half the bits
; of the result.
define internal i64 @cb.hash.word(i64 %v, i64 %h) {
entry:
  %turned = call i64 @llvm.fshl.i64(i64 %h, i64 %h, i64 23)
  %a = xor i64 %v, %turned
  %b = mul i64 %a, 18397679294719823053
  %c = lshr i64 %b, 33
  %d = xor i64 %b, %c
  %e = mul i64 %d, 14181476777654086739
  %f = lshr i64 %e, 33
  %g = xor i64 %e, %f
  %r = add i64 %g, %h
  ret i64 %r
}

; Mixes n bytes into a hash so far: the count first, then eight bytes at a time,
; then the bytes that are left.
define internal i64 @cb.hash.bytes(ptr %p, i64 %n, i64 %h) {
entry:
  %h0 = call i64 @cb.hash.word(i64 %n, i64 %h)
  br label %words
words:
  %i = phi i64 [ 0, %entry ], [ %inext, %word ]
  %hw = phi i64 [ %h0, %entry ], [ %hw2, %word ]
  %left = sub i64 %n, %i
  %full = icmp uge i64 %left, 8
  br i1 %full, label %word, label %tail
word:
  %wp = getelementptr inbounds i8, ptr %p, i64 %i
  %w = load i64, ptr %wp, align 1
  %hw2 = call i64 @cb.hash.word(i64 %w, i64 %hw)
  %inext = add i64 %i, 8
  br label %words
tail:
  %j = phi i64 [ %i, %words ], [ %jnext, %byte ]
  %rest = phi i64 [ 0, %words ], [ %rest2, %byte ]
  %more = icmp ult i64 %j, %n
  br i1 %more, label %byte, label %done
byte:
  %bp = getelementptr inbounds i8, ptr %p, i64 %j
  %b = load i8, ptr %bp
  %bw = zext i8 %b to i64
  %shifted = shl i64 %rest, 8
  %rest2 = or i64 %shifted, %bw
  %jnext = add i64 %j, 1
  br label %tail
done:
  %r = call i64 @cb.hash.word(i64 %rest, i64 %hw)
  ret i64 %r
}

@cb.hash.nan.count = internal global i64 0

; Mixes a float into a hash so far. Values that are equal must hash alike, and the
; two zeros are equal. A value that is not a number equals nothing, itself included,
; so every one of them is a key of its own: each gets a hash of its own too, or a
; map with many such keys would search through all of them.
define internal i64 @cb.hash.float(double %v, i64 %h) {
entry:
  %nan = fcmp uno double %v, %v
  br i1 %nan, label %odd, label %number
odd:
  %n = atomicrmw add ptr @cb.hash.nan.count, i64 1 monotonic
  %n2 = add i64 %n, 1
  %r1 = call i64 @cb.hash.word(i64 %n2, i64 %h)
  ret i64 %r1
number:
  %zero = fcmp oeq double %v, 0.0
  %raw = bitcast double %v to i64
  %word = select i1 %zero, i64 0, i64 %raw
  %r2 = call i64 @cb.hash.word(i64 %word, i64 %h)
  ret i64 %r2
}
`,
	}
}

// mapGroup is the map. A value of a map type is the address of a header, or null for
// a map that never held an entry: all zero is the empty map, and the header is made
// when the first entry is, or by make and by a literal. A copy of a map value is
// another name for the same map, as in Go, until ownership is checked. The header
// has six fields:
//
//	0  entries  the entries, in the order they were inserted
//	1  index    the table that finds an entry by its key
//	2  used     how many positions of entries have been given out
//	3  live     how many entries the map holds: its length
//	4  cap      how many positions entries has room for; zero or a power of two
//	5  first    no entry lives at a position before this one
//
// An entry is 64 bits of hash, then the key, then the value. The hash of a live
// entry has its top bit set, and the hash of a position whose entry was deleted is
// zero. A position is never given out twice, so a loop over the map can hold one
// while the body of the loop inserts and deletes: entries are not moved together in
// this version.
//
// The index has two slots for each position of entries, so at most half of it is in
// use and a search always ends. A slot holds the position of a live entry plus one,
// or zero when it is free. A search starts at the slot the hash names and moves on,
// slot by slot, to the first free one. Deleting an entry frees its slot and moves the
// slots after it back, so that no search is cut short and none walks over the dead.
//
// What differs between map types is in a descriptor the compiler emits for each:
//
//	0  the size of an entry in bytes
//	1  where the key starts in an entry
//	2  the size of a key
//	3  the function that hashes a key: i64 (ptr key, i64 seed)
//	4  the function that compares two keys: i1 (ptr, ptr)
//	5  the function that frees what a key owns: void (ptr), or null when keys own nothing
//	6  the same for a value
//	7  where the value starts in an entry
//
// An entry that is removed has its key and its value freed. A map that dies frees its
// entries, and what the map itself is kept in.
func mapGroup() Group {
	return Group{
		Name:     "map",
		Routines: []string{"cb.map.make", "cb.map.own", "cb.map.view", "cb.map.entry", "cb.map.lookup", "cb.map.delete", "cb.map.clear", "cb.map.next", "cb.map.free"},
		Needs:    []string{"alloc", "hash"},
		Declares: []string{declMemcpy, declMemset, declUmax, declUmin, declUmul, declFree},
		Text:     strings.ReplaceAll(mapText, "MAPDESC", MapDescriptorType),
	}
}

// MapDescriptorType is the LLVM type of the descriptor of a map type.
const MapDescriptorType = "{ i64, i64, i64, ptr, ptr, ptr, ptr, i64 }"

const mapText = `; What a map that never held an entry is read as. Nothing writes to it.
@cb.map.none = internal constant { ptr, ptr, i64, i64, i64, i64 } zeroinitializer

; A new, empty map.
define internal ptr @cb.map.make() {
entry:
  %m = call ptr @cb.alloc(i64 48)
  ret ptr %m
}

; The header of the map held at a place, to write to: made now when the place holds
; none.
define internal ptr @cb.map.own(ptr %place) {
entry:
  %held = load ptr, ptr %place
  %none = icmp eq ptr %held, null
  br i1 %none, label %make, label %have
make:
  %m = call ptr @cb.alloc(i64 48)
  store ptr %m, ptr %place
  ret ptr %m
have:
  ret ptr %held
}

; The header of a map value, to read from: its own, or the empty one.
define internal ptr @cb.map.view(ptr %held) {
entry:
  %none = icmp eq ptr %held, null
  %m = select i1 %none, ptr @cb.map.none, ptr %held
  ret ptr %m
}

; The stored form of the hash of a key: never zero.
define internal i64 @cb.map.hash(ptr %desc, ptr %key) {
entry:
  %hashp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 3
  %hash = load ptr, ptr %hashp
  %seed = call i64 @cb.hash.seed()
  %h = call i64 %hash(ptr %key, i64 %seed)
  %stored = or i64 %h, -9223372036854775808
  ret i64 %stored
}

; The slot of the index that names the entry under a key, or -1 when the map has
; none.
define internal i64 @cb.map.find(ptr %m, ptr %desc, ptr %key, i64 %stored) {
entry:
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 1
  %index = load ptr, ptr %indexp
  %none = icmp eq ptr %index, null
  br i1 %none, label %absent, label %start
start:
  %entries = load ptr, ptr %m
  %capp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 4
  %cap = load i64, ptr %capp
  %slots = shl i64 %cap, 1
  %mask = sub i64 %slots, 1
  %stride = load i64, ptr %desc
  %keyoffp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 1
  %keyoff = load i64, ptr %keyoffp
  %eqp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 4
  %eq = load ptr, ptr %eqp
  %home = and i64 %stored, %mask
  br label %probe
probe:
  %i = phi i64 [ %home, %start ], [ %next, %step ]
  %slotp = getelementptr inbounds i64, ptr %index, i64 %i
  %slot = load i64, ptr %slotp
  %free = icmp eq i64 %slot, 0
  br i1 %free, label %absent, label %look
look:
  %pos = sub i64 %slot, 1
  %offset = mul i64 %pos, %stride
  %e = getelementptr inbounds i8, ptr %entries, i64 %offset
  %h = load i64, ptr %e
  %samehash = icmp eq i64 %h, %stored
  br i1 %samehash, label %keys, label %step
keys:
  %k = getelementptr inbounds i8, ptr %e, i64 %keyoff
  %same = call i1 %eq(ptr %k, ptr %key)
  br i1 %same, label %found, label %step
step:
  %bump = add i64 %i, 1
  %next = and i64 %bump, %mask
  br label %probe
found:
  ret i64 %i
absent:
  ret i64 -1
}

; The entry a slot of the index names.
define internal ptr @cb.map.at(ptr %m, i64 %stride, i64 %slot) {
entry:
  %entries = load ptr, ptr %m
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 1
  %index = load ptr, ptr %indexp
  %slotp = getelementptr inbounds i64, ptr %index, i64 %slot
  %named = load i64, ptr %slotp
  %pos = sub i64 %named, 1
  %offset = mul i64 %pos, %stride
  %e = getelementptr inbounds i8, ptr %entries, i64 %offset
  ret ptr %e
}

; Files a position in the index under a hash, in the first free slot from the one
; the hash names.
define internal void @cb.map.file(ptr %index, i64 %mask, i64 %stored, i64 %pos) {
entry:
  %home = and i64 %stored, %mask
  br label %probe
probe:
  %i = phi i64 [ %home, %entry ], [ %next, %step ]
  %slotp = getelementptr inbounds i64, ptr %index, i64 %i
  %slot = load i64, ptr %slotp
  %free = icmp eq i64 %slot, 0
  br i1 %free, label %take, label %step
step:
  %bump = add i64 %i, 1
  %next = and i64 %bump, %mask
  br label %probe
take:
  %value = add i64 %pos, 1
  store i64 %value, ptr %slotp
  ret void
}

; Gives the map room for twice the positions, and at least eight. The entries keep
; their positions, and the index is built again from the entries that live.
define internal void @cb.map.grow(ptr %m, i64 %stride) {
entry:
  %entries = load ptr, ptr %m
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 1
  %oldindex = load ptr, ptr %indexp
  %usedp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 2
  %used = load i64, ptr %usedp
  %capp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 4
  %cap = load i64, ptr %capp
  %firstp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 5
  %first = load i64, ptr %firstp
  %double = shl i64 %cap, 1
  %room = call i64 @llvm.umax.i64(i64 %double, i64 8)
  %product = call { i64, i1 } @llvm.umul.with.overflow.i64(i64 %room, i64 %stride)
  %bytes = extractvalue { i64, i1 } %product, 0
  %over = extractvalue { i64, i1 } %product, 1
  %huge = icmp ugt i64 %room, 288230376151711744
  %toobig = or i1 %over, %huge
  br i1 %toobig, label %oom, label %get
oom:
  call void @runtime.exhausted()
  unreachable
get:
  %fresh = call ptr @cb.alloc(i64 %bytes)
  %old = mul i64 %used, %stride
  call void @llvm.memcpy.p0.p0.i64(ptr %fresh, ptr %entries, i64 %old, i1 false)
  %slots = shl i64 %room, 1
  %ibytes = shl i64 %slots, 3
  %index = call ptr @cb.alloc(i64 %ibytes)
  %mask = sub i64 %slots, 1
  store ptr %fresh, ptr %m
  store ptr %index, ptr %indexp
  store i64 %room, ptr %capp
  br label %loop
loop:
  %p = phi i64 [ %first, %get ], [ %pnext, %cont ]
  %more = icmp ult i64 %p, %used
  br i1 %more, label %one, label %done
one:
  %offset = mul i64 %p, %stride
  %e = getelementptr inbounds i8, ptr %fresh, i64 %offset
  %h = load i64, ptr %e
  %lives = icmp ne i64 %h, 0
  br i1 %lives, label %put, label %cont
put:
  call void @cb.map.file(ptr %index, i64 %mask, i64 %h, i64 %p)
  br label %cont
cont:
  %pnext = add i64 %p, 1
  br label %loop
done:
  call void @free(ptr %entries)
  call void @free(ptr %oldindex)
  ret void
}

; Frees what the key and the value of an entry own. What frees them may run a cleanup method
; of the program, and is never inlined: this function would take over the personality of it,
; and the search for the frame that stops a panic would find the other call without a record.
define internal void @cb.map.gone(ptr %desc, ptr %e) {
entry:
  %kdp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 5
  %kd = load ptr, ptr %kdp
  %nok = icmp eq ptr %kd, null
  br i1 %nok, label %value, label %key
key:
  %keyoffp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 1
  %keyoff = load i64, ptr %keyoffp
  %k = getelementptr inbounds i8, ptr %e, i64 %keyoff
  call void %kd(ptr %k) noinline
  br label %value
value:
  %vdp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 6
  %vd = load ptr, ptr %vdp
  %nov = icmp eq ptr %vd, null
  br i1 %nov, label %done, label %drop
drop:
  %valoffp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 7
  %valoff = load i64, ptr %valoffp
  %v = getelementptr inbounds i8, ptr %e, i64 %valoff
  call void %vd(ptr %v) noinline
  br label %done
done:
  ret void
}

; Frees what the keys and the values of every entry own. An entry is taken out of the
; map before what it owns is freed: freeing a value can run a cleanup method of the
; program, and a method that reads the map must find neither the entry that is being
; freed nor one that was freed before it.
define internal void @cb.map.wipe(ptr %m, ptr %desc) {
entry:
  %kdp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 5
  %kd = load ptr, ptr %kdp
  %vdp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 6
  %vd = load ptr, ptr %vdp
  %nok = icmp eq ptr %kd, null
  %nov = icmp eq ptr %vd, null
  %plain = and i1 %nok, %nov
  br i1 %plain, label %done, label %start
start:
  %entries = load ptr, ptr %m
  %usedp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 2
  %used = load i64, ptr %usedp
  %firstp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 5
  %first = load i64, ptr %firstp
  %stride = load i64, ptr %desc
  br label %loop
loop:
  %p = phi i64 [ %first, %start ], [ %pnext, %cont ]
  %more = icmp ult i64 %p, %used
  br i1 %more, label %one, label %done
one:
  %offset = mul i64 %p, %stride
  %e = getelementptr inbounds i8, ptr %entries, i64 %offset
  %h = load i64, ptr %e
  %lives = icmp ne i64 %h, 0
  br i1 %lives, label %drop, label %cont
drop:
  store i64 0, ptr %e
  %livep = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 3
  %live = load i64, ptr %livep
  %less = sub i64 %live, 1
  store i64 %less, ptr %livep
  call void @cb.map.gone(ptr %desc, ptr %e)
  br label %cont
cont:
  %pnext = add i64 %p, 1
  br label %loop
done:
  ret void
}

; Frees a map: what its entries own, and what the map is kept in. A map that never
; held an entry has nothing.
define internal void @cb.map.free(ptr %held, ptr %desc) {
entry:
  %none = icmp eq ptr %held, null
  br i1 %none, label %done, label %some
some:
  call void @cb.map.wipe(ptr %held, ptr %desc)
  %entries = load ptr, ptr %held
  call void @free(ptr %entries)
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %held, i32 0, i32 1
  %index = load ptr, ptr %indexp
  call void @free(ptr %index)
  call void @free(ptr %held)
  br label %done
done:
  ret void
}

; The entry under a key. When the map has none it gets one, with the bytes of the key
; and a value of zero, at the next position. The byte at made says which: 1 for a new
; entry, whose key the map now holds, and 0 for one that was there.
define internal ptr @cb.map.entry(ptr %m, ptr %desc, ptr %key, ptr %made) {
entry:
  %stored = call i64 @cb.map.hash(ptr %desc, ptr %key)
  %slot = call i64 @cb.map.find(ptr %m, ptr %desc, ptr %key, i64 %stored)
  %stride = load i64, ptr %desc
  %have = icmp ne i64 %slot, -1
  br i1 %have, label %old, label %new
old:
  store i8 0, ptr %made
  %found = call ptr @cb.map.at(ptr %m, i64 %stride, i64 %slot)
  ret ptr %found
new:
  store i8 1, ptr %made
  %usedp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 2
  %used = load i64, ptr %usedp
  %capp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 4
  %cap = load i64, ptr %capp
  %full = icmp eq i64 %used, %cap
  br i1 %full, label %grow, label %add
grow:
  call void @cb.map.grow(ptr %m, i64 %stride)
  br label %add
add:
  %entries = load ptr, ptr %m
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 1
  %index = load ptr, ptr %indexp
  %room = load i64, ptr %capp
  %slots = shl i64 %room, 1
  %mask = sub i64 %slots, 1
  %offset = mul i64 %used, %stride
  %e = getelementptr inbounds i8, ptr %entries, i64 %offset
  store i64 %stored, ptr %e
  %keyoffp = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 1
  %keyoff = load i64, ptr %keyoffp
  %keysizep = getelementptr inbounds MAPDESC, ptr %desc, i32 0, i32 2
  %keysize = load i64, ptr %keysizep
  %k = getelementptr inbounds i8, ptr %e, i64 %keyoff
  call void @llvm.memcpy.p0.p0.i64(ptr %k, ptr %key, i64 %keysize, i1 false)
  call void @cb.map.file(ptr %index, i64 %mask, i64 %stored, i64 %used)
  %used2 = add i64 %used, 1
  store i64 %used2, ptr %usedp
  %livep = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 3
  %live = load i64, ptr %livep
  %live2 = add i64 %live, 1
  store i64 %live2, ptr %livep
  ret ptr %e
}

; The entry under a key, or null when the map has none. Nothing is added to the map.
define internal ptr @cb.map.lookup(ptr %m, ptr %desc, ptr %key) {
entry:
  %stored = call i64 @cb.map.hash(ptr %desc, ptr %key)
  %slot = call i64 @cb.map.find(ptr %m, ptr %desc, ptr %key, i64 %stored)
  %have = icmp ne i64 %slot, -1
  br i1 %have, label %found, label %absent
found:
  %stride = load i64, ptr %desc
  %e = call ptr @cb.map.at(ptr %m, i64 %stride, i64 %slot)
  ret ptr %e
absent:
  ret ptr null
}

; Removes the entry under a key, if the map has one, and frees what its key and its
; value own: last, and from a copy of the entry, when the map no longer has it. Freeing
; a value can run a cleanup method of the program, and a method that reads the map
; must not find the entry that is being freed. The caller has the room for the copy, or
; gives null where an entry owns nothing. Its position stays behind, empty. Its slot of the
; index is freed, and each slot after it, up to the next free one, moves back into the gap
; unless that would put it before the slot its hash names: a search for it starts there and
; would no longer reach it.
define internal void @cb.map.delete(ptr %m, ptr %desc, ptr %key, ptr %taken) {
entry:
  %stored = call i64 @cb.map.hash(ptr %desc, ptr %key)
  %slot = call i64 @cb.map.find(ptr %m, ptr %desc, ptr %key, i64 %stored)
  %have = icmp ne i64 %slot, -1
  br i1 %have, label %remove, label %done
remove:
  %stride = load i64, ptr %desc
  %found = call ptr @cb.map.at(ptr %m, i64 %stride, i64 %slot)
  %owns = icmp ne ptr %taken, null
  br i1 %owns, label %copy, label %clear
copy:
  call void @llvm.memcpy.p0.p0.i64(ptr %taken, ptr %found, i64 %stride, i1 false)
  br label %clear
clear:
  call void @llvm.memset.p0.i64(ptr %found, i8 0, i64 %stride, i1 false)
  %livep = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 3
  %live = load i64, ptr %livep
  %live2 = sub i64 %live, 1
  store i64 %live2, ptr %livep
  %entries = load ptr, ptr %m
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 1
  %index = load ptr, ptr %indexp
  %capp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 4
  %cap = load i64, ptr %capp
  %slots = shl i64 %cap, 1
  %mask = sub i64 %slots, 1
  %freed = getelementptr inbounds i64, ptr %index, i64 %slot
  store i64 0, ptr %freed
  br label %scan
scan:
  %gap = phi i64 [ %slot, %clear ], [ %gap2, %cont ]
  %before = phi i64 [ %slot, %clear ], [ %j, %cont ]
  %jbump = add i64 %before, 1
  %j = and i64 %jbump, %mask
  %jp = getelementptr inbounds i64, ptr %index, i64 %j
  %named = load i64, ptr %jp
  %end = icmp eq i64 %named, 0
  br i1 %end, label %closed, label %weigh
weigh:
  %npos = sub i64 %named, 1
  %noffset = mul i64 %npos, %stride
  %ne = getelementptr inbounds i8, ptr %entries, i64 %noffset
  %nh = load i64, ptr %ne
  %home = and i64 %nh, %mask
  %fromhome0 = sub i64 %j, %home
  %fromhome = and i64 %fromhome0, %mask
  %fromgap0 = sub i64 %j, %gap
  %fromgap = and i64 %fromgap0, %mask
  %movable = icmp uge i64 %fromhome, %fromgap
  br i1 %movable, label %move, label %cont
move:
  %gapp = getelementptr inbounds i64, ptr %index, i64 %gap
  store i64 %named, ptr %gapp
  store i64 0, ptr %jp
  br label %cont
cont:
  %gap2 = phi i64 [ %j, %move ], [ %gap, %weigh ]
  br label %scan
closed:
  %usedp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 2
  %used = load i64, ptr %usedp
  %firstp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 5
  %first = load i64, ptr %firstp
  br label %skip
skip:
  %f = phi i64 [ %first, %closed ], [ %fnext, %dead ]
  %inside = icmp ult i64 %f, %used
  br i1 %inside, label %check, label %set
check:
  %offset = mul i64 %f, %stride
  %e = getelementptr inbounds i8, ptr %entries, i64 %offset
  %h = load i64, ptr %e
  %gone = icmp eq i64 %h, 0
  br i1 %gone, label %dead, label %set
dead:
  %fnext = add i64 %f, 1
  br label %skip
set:
  store i64 %f, ptr %firstp
  br i1 %owns, label %gone2, label %done
gone2:
  call void @cb.map.gone(ptr %desc, ptr %taken)
  br label %done
done:
  ret void
}

; Removes every entry, and frees what they own. The positions given out so far stay
; behind, empty. A map that never gave one out is left alone: it may be the empty one,
; which is not written to.
define internal void @cb.map.clear(ptr %m, ptr %desc) {
entry:
  %usedp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 2
  %used = load i64, ptr %usedp
  %untouched = icmp eq i64 %used, 0
  br i1 %untouched, label %done, label %wipe
wipe:
  call void @cb.map.wipe(ptr %m, ptr %desc)
  %stride = load i64, ptr %desc
  %entries = load ptr, ptr %m
  %indexp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 1
  %index = load ptr, ptr %indexp
  %capp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 4
  %cap = load i64, ptr %capp
  %bytes = mul i64 %used, %stride
  call void @llvm.memset.p0.i64(ptr %entries, i8 0, i64 %bytes, i1 false)
  %ibytes = shl i64 %cap, 4
  call void @llvm.memset.p0.i64(ptr %index, i8 0, i64 %ibytes, i1 false)
  %livep = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 3
  store i64 0, ptr %livep
  %firstp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 5
  store i64 %used, ptr %firstp
  br label %done
done:
  ret void
}

; The first position from one on, and before end, that holds an entry, or -1. The
; map has given out at least end positions if it is the map end was taken from; the
; search stops at what this map has given out whichever map it is.
define internal i64 @cb.map.next(ptr %m, i64 %stride, i64 %from, i64 %end) {
entry:
  %entries = load ptr, ptr %m
  %usedp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 2
  %used = load i64, ptr %usedp
  %limit = call i64 @llvm.umin.i64(i64 %end, i64 %used)
  %firstp = getelementptr inbounds { ptr, ptr, i64, i64, i64, i64 }, ptr %m, i32 0, i32 5
  %first = load i64, ptr %firstp
  %start = call i64 @llvm.umax.i64(i64 %from, i64 %first)
  br label %loop
loop:
  %p = phi i64 [ %start, %entry ], [ %pnext, %step ]
  %more = icmp ult i64 %p, %limit
  br i1 %more, label %look, label %none
look:
  %offset = mul i64 %p, %stride
  %e = getelementptr inbounds i8, ptr %entries, i64 %offset
  %h = load i64, ptr %e
  %lives = icmp ne i64 %h, 0
  br i1 %lives, label %found, label %step
step:
  %pnext = add i64 %p, 1
  br label %loop
found:
  ret i64 %p
none:
  ret i64 -1
}
`
