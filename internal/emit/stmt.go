package emit

import (
	"math"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// A map is the address of a header, or null for a map that never held an entry. The
// header has the entries in the order they were inserted, the table that finds an
// entry by its key, and four counts.
const mapType = "{ ptr, ptr, i64, i64, i64, i64 }"

// constant returns a constant operand as LLVM writes it.
func (e *emitter) constant(o mir.Operand) string {
	T := e.p.Types
	u := T.Stored(o.Type)
	switch {
	case T.IsRaw(u):
		if o.Value.I.IsZero() {
			return "null"
		}
		return "inttoptr (i64 " + o.Value.I.String() + " to ptr)"
	case T.IsBoolean(u):
		if o.Value.B {
			return "1"
		}
		return "0"
	case T.IsString(u):
		if o.Value.S == "" {
			return "zeroinitializer"
		}
		// The bytes are part of the program: no string shares them under a count.
		return "{ ptr " + e.m.Constant(o.Value.S) + ", i64 " + strconv.Itoa(len(o.Value.S)) + ", ptr null }"
	case T.IsInteger(u):
		i, ok := constant.ToInt(o.Value)
		if !ok {
			broken("the constant " + o.Value.String() + " as an integer")
		}
		return i.String()
	case T.IsFloat(u):
		f := constant.ToFloat(o.Value)
		if T.Kind(u) == types.KindFloat32 {
			f = float64(float32(f))
		}
		// The bits in hexadecimal: the one spelling LLVM reads back exactly.
		hex := strings.ToUpper(strconv.FormatUint(math.Float64bits(f), 16))
		return "0x" + strings.Repeat("0", 16-len(hex)) + hex
	}
	broken("a constant of the type " + T.String(o.Type))
	return ""
}

// stmt emits one statement. In a build for the sanitizer it also marks the storage that
// the statement leaves without a value, so that a read of it stops the program.
func (e *emitter) stmt(s mir.Stmt) {
	if !e.opts.Sanitize {
		e.plain(s)
		return
	}
	if s.Kind == mir.StmtAssign || s.Kind == mir.StmtBorrow {
		e.live(s.Dest)
	}
	e.plain(s)
	e.left(s)
}

func (e *emitter) plain(s mir.Stmt) {
	switch s.Kind {
	case mir.StmtPrint:
		e.print(s)
		return
	case mir.StmtDelete:
		e.mapDelete(s)
		return
	case mir.StmtClear:
		e.clear(s)
		return
	case mir.StmtEnd:
		// What the locals owned was freed by the drops before this statement.
		return
	case mir.StmtHeld:
		// It says what a borrow is a part of, for the passes that check the program.
		return
	case mir.StmtDrop:
		e.drop(s)
		return
	case mir.StmtSwap:
		a, t := e.address(s.Dest)
		b, _ := e.address(s.Base)
		if !e.inMemory(t) {
			ty := e.ty(t)
			x, y := e.def("load "+ty+", ptr "+a), e.def("load "+ty+", ptr "+b)
			e.line("store " + ty + " " + y + ", ptr " + a)
			e.line("store " + ty + " " + x + ", ptr " + b)
			return
		}
		// Through a third place: the two may be one, and each copy is then of a place
		// onto itself or onto one that does not overlap it.
		held := e.room(t)
		e.copy(held, a, t)
		e.copy(a, b, t)
		e.copy(b, held, t)
		return
	case mir.StmtBorrow:
		dest := s.Dest.Root
		from := e.address
		if e.f.Locals[dest].Ref && !s.Mut {
			from = e.lends
		}
		at, t := from(s.Base)
		switch {
		case e.f.Locals[dest].Ref:
			// The local stands for the place: it holds its address.
			e.line("store ptr " + at + ", ptr " + e.addr[dest])
		case e.kind(e.f.Locals[dest].Type) == types.KindBorrow && !e.p.Types.HoldsBits(e.f.Locals[dest].Type):
			// The local holds the borrow of the place, for the caller of the function. A
			// borrow is never null, and an optional of one relies on that. The elements of a
			// slice of a type without size have no storage, so their address may be null: the
			// borrow of a value without size is an address that nothing is read from.
			if e.p.Types.Size(t, e.layout) == 0 {
				at = "inttoptr (i64 " + strconv.FormatInt(e.p.Types.Align(t, e.layout), 10) + " to ptr)"
			}
			e.line("store ptr " + at + ", ptr " + e.addr[dest])
		case e.inMemory(t):
			e.put(e.addr[dest], mir.Copy(s.Base, t))
		default:
			e.line("store " + e.ty(t) + " " + e.value(mir.Copy(s.Base, t)) + ", ptr " + e.addr[dest])
		}
		return
	}
	if s.Drops {
		// The destination holds a value. It is set aside, the new value is computed
		// and stored, and then the old one is freed: what the new value was made of
		// may be the old one, or a part of it.
		at, t := e.address(s.Dest)
		old := e.room(t)
		e.move(old, at, t)
		e.assign(s)
		e.dropAt(old, t)
		return
	}
	e.assign(s)
}

// assign emits an assignment into a destination that holds nothing.
func (e *emitter) assign(s mir.Stmt) {
	T := e.p.Types
	dt := mir.PlaceType(e.p, e.f, s.Dest)
	// A local that holds the bits of a value another owns takes no count for a string
	// among them: the owner keeps the string for as long as the local is used.
	owns := !e.bits(s.Dest)
	// set stores the value an rvalue produced in the destination.
	set := func(v string) {
		at, _ := e.address(s.Dest)
		e.line("store " + e.ty(dt) + " " + v + ", ptr " + at)
	}
	// shares takes the counts for a string value that was stored in the destination
	// and that another place holds as well.
	shares := func() {
		if owns && e.shared(dt) {
			at, _ := e.address(s.Dest)
			e.keepAt(at, dt)
		}
	}
	switch s.Rv {
	case mir.RvUse:
		if e.f.Loop && e.f.Later != 0 && s.A.Kind == mir.OperandCopy && !s.A.Place.Global && s.A.Place.Root == e.f.Later-1 {
			return // what stands for deferred calls holds nothing, and the list is no number
		}
		at, _ := e.address(s.Dest)
		if !e.inMemory(dt) {
			e.line("store " + e.ty(dt) + " " + e.value(s.A) + ", ptr " + at)
		} else {
			e.put(at, s.A)
		}
		if owns {
			e.kept(s.A, at)
		}
		if e.drains(s.Dest) && e.kind(dt) != types.KindMap {
			e.line("store i64 0, ptr " + e.gone(s.Dest.Root))
		}
	case mir.RvUnary:
		x := e.value(s.A)
		ty := e.ty(dt)
		switch {
		case s.Op == mir.OpNot:
			// A byte that C wrote is true for every number but 0.
			set(e.truth(e.def("icmp eq i8 " + x + ", 0")))
		case s.Op == mir.OpCompl:
			set(e.def("xor " + ty + " " + x + ", -1"))
		case e.isFloat(dt):
			set(e.def("fneg " + ty + " " + x))
		default:
			set(e.def("sub " + ty + " 0, " + x))
		}
	case mir.RvBinary:
		set(e.binary(s))
		if s.Op == mir.OpMin || s.Op == mir.OpMax {
			shares() // the result is one of the two operands
		}
	case mir.RvConvert:
		if !s.Dest.Global && int(s.Dest.Root) < len(e.unmade) && e.unmade[s.Dest.Root] {
			// The bytes are read where they are, by a string that owns nothing.
			v := e.value(s.A)
			set(e.pack(stringType, []string{"ptr " + e.part(sliceType, v, 0), "i64 " + e.part(sliceType, v, 1), "ptr null"}))
			return
		}
		set(e.convert(s.A, dt))
		if e.kind(dt) == types.KindChan {
			shares() // one more handle of the channel
		}
	case mir.RvMember:
		e.member(s)
	case mir.RvLen:
		switch e.kind(s.A.Type) {
		case types.KindChan:
			at, _ := e.address(s.Dest)
			e.supports("waitIn", []string{"ptr " + e.value(s.A)}, at)
		case types.KindMap:
			m := e.def("call ptr " + e.rt("cb.map.view") + "(ptr " + e.value(s.A) + ")")
			live := e.def("getelementptr inbounds " + mapType + ", ptr " + m + ", i32 0, i32 3")
			set(e.def("load i64, ptr " + live))
		default:
			set(e.part(e.ty(s.A.Type), e.value(s.A), 1))
		}
	case mir.RvCap:
		if e.kind(s.A.Type) == types.KindChan {
			at, _ := e.address(s.Dest)
			e.supports("roomOf", []string{"ptr " + e.value(s.A)}, at)
			return
		}
		set(e.part(sliceType, e.value(s.A), 2))
	case mir.RvMakeChan, mir.RvSend, mir.RvReceive, mir.RvClose, mir.RvSelect, mir.RvSent, mir.RvReceived:
		e.channel(s)
	case mir.RvMakeMap:
		set(e.def("call ptr " + e.rt("cb.map.make") + "()"))
	case mir.RvMakeSlice:
		elem := T.Elem(e.under(dt))
		set(e.def("call " + sliceType + " " + e.rt("cb.slice.make") + "(i64 " + e.value(s.A) + ", i64 " + e.value(s.B) + ", i64 " + e.size(elem) + ")"))
	case mir.RvWindow:
		set(e.window(s))
		if e.kind(dt) == types.KindString {
			shares() // a part of a string shares its bytes
		}
	case mir.RvGrow:
		elem := T.Elem(e.under(dt))
		v := e.value(s.A)
		e.spare(v, elem, false)
		set(e.def("call " + sliceType + " " + e.rt("cb.slice.grow") + "(ptr " + e.part(sliceType, v, 0) + ", i64 " + e.part(sliceType, v, 1) + ", i64 " + e.part(sliceType, v, 2) + ", i64 " + e.value(s.B) + ", i64 " + e.size(elem) + ")"))
	case mir.RvAppend:
		elem := T.Elem(e.under(dt))
		v := e.value(s.A)
		length := e.part(sliceType, v, 1)
		e.spare(v, elem, false)
		if s.B.Kind == mir.OperandMove {
			// The elements are moved: the slice they come from is left with its storage.
			from := e.value(s.B)
			data := e.part(sliceType, from, 0)
			set(e.def("call " + sliceType + " " + e.rt("cb.slice.append") + "(ptr " + e.part(sliceType, v, 0) + ", i64 " + length + ", i64 " + e.part(sliceType, v, 2) + ", ptr " + data + ", i64 " + e.part(sliceType, from, 1) + ", i64 " + e.size(elem) + ")"))
			e.m.Declare("void @free(ptr)")
			e.line("call void @free(ptr " + data + ")")
			return
		}
		if !e.shared(elem) {
			more := e.text(s.B)
			set(e.def("call " + sliceType + " " + e.rt("cb.slice.append") + "(ptr " + e.part(sliceType, v, 0) + ", i64 " + length + ", i64 " + e.part(sliceType, v, 2) + ", " + more + ", i64 " + e.size(elem) + ")"))
			return
		}
		// The elements that were added are copies: each takes its counts.
		from := e.value(s.B)
		count := e.part(sliceType, from, 1)
		grown := e.def("call " + sliceType + " " + e.rt("cb.slice.append") + "(ptr " + e.part(sliceType, v, 0) + ", i64 " + length + ", i64 " + e.part(sliceType, v, 2) + ", ptr " + e.part(sliceType, from, 0) + ", i64 " + count + ", i64 " + e.size(elem) + ")")
		set(grown)
		e.each(e.part(sliceType, grown, 0), length, e.part(sliceType, grown, 1), elem, func(at string) {
			e.keepAt(at, elem)
		})
	case mir.RvCopy:
		elem := T.Elem(e.under(s.A.Type))
		to := e.value(s.A)
		from := e.value(s.B)
		ft := e.ty(s.B.Type)
		e.m.Declare("i64 @llvm.umin.i64(i64, i64)")
		e.m.Declare("void @llvm.memmove.p0.p0.i64(ptr, ptr, i64, i1)")
		count := e.def("call i64 @llvm.umin.i64(i64 " + e.part(sliceType, to, 1) + ", i64 " + e.part(ft, from, 1) + ")")
		if e.shared(elem) {
			// The copies take their counts first, then what they replace gives its
			// own back: the two stretches may overlap.
			e.each(e.part(ft, from, 0), "0", count, elem, func(at string) {
				e.keepAt(at, elem)
			})
			if e.runsCode(elem) {
				e.copyAside(e.part(sliceType, to, 0), e.part(ft, from, 0), count, elem)
				set(count)
				return
			}
			e.each(e.part(sliceType, to, 0), "0", count, elem, func(at string) {
				e.dropAt(at, elem)
			})
		}
		bytes := e.def("mul i64 " + count + ", " + e.size(elem))
		e.line("call void @llvm.memmove.p0.p0.i64(ptr " + e.part(sliceType, to, 0) + ", ptr " + e.part(ft, from, 0) + ", i64 " + bytes + ", i1 false)")
		set(count)
	case mir.RvDecode:
		if s.A.Kind == mir.OperandConst {
			e.within(e.value(s.B), strconv.Itoa(len(s.A.Value.S)))
		} else {
			e.within(e.value(s.B), e.part(stringType, e.value(s.A), 1))
		}
		set(e.def("call i64 " + e.rt("cb.utf8.decode") + "(" + e.text(s.A) + ", i64 " + e.value(s.B) + ")"))
	case mir.RvMapEntry, mir.RvMapEnd, mir.RvMapNext, mir.RvMapKey, mir.RvMapValue:
		e.mapRvalue(s, owns)
	case mir.RvMapLookup, mir.RvMapTake:
		e.mapLookup(s, owns)
	case mir.RvPop:
		if s.Flag {
			e.takeFirst(s)
		} else {
			e.pop(s)
		}
	case mir.RvBuild:
		e.build(s, owns)
	case mir.RvTag:
		at, vt := e.address(s.Base)
		set(e.def("zext i8 " + e.tag(at, vt) + " to i64"))
	case mir.RvClone:
		// The bytes of the value, which are then made a value of their own.
		at, _ := e.address(s.Dest)
		e.put(at, s.A)
		e.cloneAt(at, dt)
	case mir.RvNew:
		// Nothing is the null pointer, and a pointer is never null: a value that
		// takes no bytes gets one all the same.
		size := e.size(s.A.Type)
		if T.Size(s.A.Type, e.layout) == 0 {
			size = "1"
		}
		box := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + size + ")")
		e.put(box, s.A)
		e.kept(s.A, box)
		set(box)
	case mir.RvShare:
		set(e.share(s.A))
	case mir.RvReplace:
		// What the place held is read before the new value is written: the operand
		// is a value of its own, which lowering keeps apart from the place.
		from, bt := e.address(s.Base)
		at, _ := e.address(s.Dest)
		if e.inMemory(bt) {
			e.copy(at, from, bt)
		} else {
			e.line("store " + e.ty(bt) + " " + e.def("load "+e.ty(bt)+", ptr "+from) + ", ptr " + at)
		}
		e.put(from, s.A)
		e.kept(s.A, from)
	case mir.RvInterface:
		e.makeInterface(s, owns)
	case mir.RvAs:
		e.asInterface(s)
	case mir.RvClosure:
		e.closure(s)
	case mir.RvDefer:
		e.deferCall(s)
	case mir.RvRunDefers:
		e.runDefers(s)
	case mir.RvAddr:
		at, _ := e.address(s.Base)
		set(at)
	case mir.RvData:
		set(e.part(e.ty(s.A.Type), e.value(s.A), 0))
	case mir.RvOffset:
		// No `inbounds`: the result may point anywhere, and is no error by itself.
		step := "i8"
		if T.IsRawTyped(e.under(dt)) {
			step = e.ty(T.Elem(e.under(dt)))
		}
		by := e.value(s.B)
		if bt := e.ty(s.B.Type); bt != "i64" {
			by = e.convert(s.B, types.Int)
		}
		set(e.def("getelementptr " + step + ", ptr " + e.value(s.A) + ", i64 " + by))
	case mir.RvPointee:
		// The local stands for what the pointer points at: it holds the address the
		// pointer is. Nothing is tested, a null pointer included.
		e.line("store ptr " + e.value(s.A) + ", ptr " + e.addr[s.Dest.Root])
	case mir.RvRead:
		// The bytes as they are. No count is taken: the value leaves the storage.
		at, _ := e.address(s.Dest)
		e.move(at, e.value(s.A), dt)
	case mir.RvAtomic:
		// One instruction each, and every one sequentially consistent. The storage
		// is taken to be aligned for its type, as every read through the pointer is.
		elem := T.Elem(e.under(s.A.Type))
		et, at := e.ty(elem), e.value(s.A)
		align := ", align " + strconv.FormatInt(T.Align(elem, e.on.Layout), 10)
		values := []string{}
		for _, arg := range s.Args {
			values = append(values, et+" "+e.value(arg))
		}
		switch s.Atomic {
		case mir.AtomicLoad:
			set(e.def("load atomic " + et + ", ptr " + at + " seq_cst" + align))
		case mir.AtomicStore:
			e.line("store atomic " + values[0] + ", ptr " + at + " seq_cst" + align)
		case mir.AtomicSwap:
			set(e.def("atomicrmw xchg ptr " + at + ", " + values[0] + " seq_cst" + align))
		case mir.AtomicCompareAndSwap:
			if len(e.twoForms) > 0 && T.IsCFunc(elem) {
				set(e.def("zext i1 " + e.def("call i1 "+e.swapping(elem)+"(ptr "+at+", "+values[0]+", "+values[1]+")") + " to i8"))
				return
			}
			both := e.def("cmpxchg ptr " + at + ", " + values[0] + ", " + values[1] + " seq_cst seq_cst" + align)
			set(e.def("zext i1 " + e.def("extractvalue { "+et+", i1 } "+both+", 1") + " to i8"))
		case mir.AtomicAdd:
			// The instruction yields what was there, and the operation the sum.
			old := e.def("atomicrmw add ptr " + at + ", " + values[0] + " seq_cst" + align)
			set(e.def("add " + et + " " + old + ", " + e.value(s.Args[0])))
		case mir.AtomicAnd:
			set(e.def("atomicrmw and ptr " + at + ", " + values[0] + " seq_cst" + align))
		case mir.AtomicOr:
			set(e.def("atomicrmw or ptr " + at + ", " + values[0] + " seq_cst" + align))
		default:
			broken("an atomic operation without an emitter")
		}
	case mir.RvRawSlice:
		length := e.value(s.B)
		set(e.pack(sliceType, []string{"ptr " + e.value(s.A), "i64 " + length, "i64 " + length}))
	case mir.RvExtern:
		e.extern(s)
	case mir.RvCode:
		set(e.code(s.Func))
	case mir.RvErrno:
		// The C library of each target keeps the number where a function of its own
		// says, for the thread that asks. Nobody else ever writes it, yet to the thread
		// sanitizer the thread itself has, when it was started, and a goroutine that runs
		// on it now has not waited for that.
		where := rtir.ErrnoFunction(e.on)
		e.m.Declare(where)
		set(e.def("load i32, ptr " + e.def("call "+where) + ", !nosanitize !{}"))
	default:
		broken("an rvalue without an emitter")
	}
}

// whole returns a string operand as three arguments of a call: the pointer, the length
// and the address of the count.
func (e *emitter) whole(o mir.Operand) string {
	if o.Kind == mir.OperandConst {
		return e.text(o) + ", ptr null"
	}
	v := e.value(o)
	return "ptr " + e.part(stringType, v, 0) + ", i64 " + e.part(stringType, v, 1) + ", ptr " + e.part(stringType, v, 2)
}

// text returns the pointer and the length of a string operand, or of a slice operand,
// as two arguments of a call. A constant string needs no instruction for it.
func (e *emitter) text(o mir.Operand) string {
	if o.Kind == mir.OperandConst {
		if o.Value.S == "" {
			return "ptr null, i64 0"
		}
		return "ptr " + e.m.Constant(o.Value.S) + ", i64 " + strconv.Itoa(len(o.Value.S))
	}
	ty := e.ty(o.Type)
	v := e.value(o)
	return "ptr " + e.part(ty, v, 0) + ", i64 " + e.part(ty, v, 1)
}

// window emits `base[low:high]`.
func (e *emitter) window(s mir.Stmt) string {
	T := e.p.Types
	from := e.address
	if e.kind(mir.PlaceType(e.p, e.f, s.Base)) != types.KindArray {
		from = e.reads
	}
	base, bt := from(s.Base)
	low, high := e.value(s.A), e.value(s.B)
	e.atMost(low, high)
	size := e.def("sub i64 " + high + ", " + low)
	switch e.kind(bt) {
	case types.KindArray:
		e.atMost(high, strconv.FormatInt(T.Len(e.under(bt)), 10))
		start := e.def("getelementptr inbounds " + e.ty(bt) + ", ptr " + base + ", i64 0, i64 " + low)
		return e.pack(sliceType, []string{"ptr " + start, "i64 " + size, "i64 " + size})
	case types.KindString:
		data := e.def("load ptr, ptr " + base)
		e.atMost(high, e.def("load i64, ptr "+e.def("getelementptr inbounds "+stringType+", ptr "+base+", i32 0, i32 1")))
		start := e.def("getelementptr inbounds i8, ptr " + data + ", i64 " + low)
		owner := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+stringType+", ptr "+base+", i32 0, i32 2"))
		return e.pack(stringType, []string{"ptr " + start, "i64 " + size, "ptr " + owner})
	}
	whole := e.def("load " + sliceType + ", ptr " + base)
	data := e.part(sliceType, whole, 0)
	e.atMost(high, e.part(sliceType, whole, 1))
	elem := T.Elem(e.under(bt))
	start := e.def("getelementptr inbounds " + e.ty(elem) + ", ptr " + data + ", i64 " + low)
	// Where the window ends: the bound was compared with the length just above.
	cut := e.def("getelementptr inbounds " + e.ty(elem) + ", ptr " + data + ", i64 " + high)
	room := size
	if s.Flag {
		// A truncation in place: the owner keeps all of its buffer. The elements that
		// are cut off are freed, and their bytes set to zero. What lies past the
		// length of a buffer owns nothing, so that an element can be stored there; it
		// need not be zero, since pop leaves the bytes of what it moved out.
		room = e.part(sliceType, whole, 2)
		if T.NeedsDrop(elem) {
			length := e.part(sliceType, whole, 1)
			// The owner is shortened first: freeing an element can run a cleanup
			// method of the program, and a method that reads the slice must not find
			// the elements that are being freed.
			e.line("store " + sliceType + " " + e.pack(sliceType, []string{"ptr " + start, "i64 " + size, "i64 " + room}) + ", ptr " + base)
			e.each(data, high, length, elem, func(at string) {
				e.dropAt(at, elem)
			})
			bytes := e.def("mul i64 " + e.def("sub i64 "+length+", "+high) + ", " + e.size(elem))
			e.m.Declare("void @llvm.memset.p0.i64(ptr, i8, i64, i1)")
			e.line("call void @llvm.memset.p0.i64(ptr " + cut + ", i8 0, i64 " + bytes + ", i1 false)")
		}
		e.spare(e.pack(sliceType, []string{"ptr " + data, "i64 " + high, "i64 " + room}), elem, true)
	}
	return e.pack(sliceType, []string{"ptr " + start, "i64 " + size, "i64 " + room})
}

// truth turns the i1 of a comparison into a boolean.
func (e *emitter) truth(bit string) string {
	return e.def("zext i1 " + bit + " to i8")
}

var intCompare = map[mir.Op]string{mir.OpEq: "eq", mir.OpNe: "ne", mir.OpLt: "lt", mir.OpLe: "le", mir.OpGt: "gt", mir.OpGe: "ge"}
var floatCompare = map[mir.Op]string{mir.OpEq: "oeq", mir.OpNe: "une", mir.OpLt: "olt", mir.OpLe: "ole", mir.OpGt: "ogt", mir.OpGe: "oge"}
var plainOps = map[mir.Op]string{mir.OpAdd: "add", mir.OpSub: "sub", mir.OpMul: "mul", mir.OpAnd: "and", mir.OpOr: "or", mir.OpXor: "xor"}
var floatOps = map[mir.Op]string{mir.OpAdd: "fadd", mir.OpSub: "fsub", mir.OpMul: "fmul", mir.OpDiv: "fdiv"}

// strings returns the i1 of `x op y` for two strings, each given as the two arguments
// that are its pointer and its length.
func (e *emitter) strings(op mir.Op, x string, y string) string {
	args := "(" + x + ", " + y + ")"
	if op == mir.OpEq || op == mir.OpNe {
		equal := e.def("call i1 " + e.rt("cb.string.equal") + args)
		if op == mir.OpNe {
			return e.def("xor i1 " + equal + ", true")
		}
		return equal
	}
	order := e.def("call i32 " + e.rt("cb.string.compare") + args)
	return e.def("icmp s" + intCompare[op] + " i32 " + order + ", 0")
}

// compare returns the i1 of `x op y` for two values of one type held in registers.
func (e *emitter) compare(op mir.Op, t types.Type, x string, y string) string {
	ty := e.ty(t)
	x, y = e.firstForm(t, x), e.firstForm(t, y)
	switch {
	case e.kind(t) == types.KindString:
		args := "(ptr " + e.part(ty, x, 0) + ", i64 " + e.part(ty, x, 1) + ", ptr " + e.part(ty, y, 0) + ", i64 " + e.part(ty, y, 1) + ")"
		if op == mir.OpEq || op == mir.OpNe {
			equal := e.def("call i1 " + e.rt("cb.string.equal") + args)
			if op == mir.OpNe {
				return e.def("xor i1 " + equal + ", true")
			}
			return equal
		}
		order := e.def("call i32 " + e.rt("cb.string.compare") + args)
		return e.def("icmp s" + intCompare[op] + " i32 " + order + ", 0")
	case e.isFloat(t):
		return e.def("fcmp " + floatCompare[op] + " " + ty + " " + x + ", " + y)
	case e.kind(t) == types.KindBool:
		// A byte that C wrote is true for every number but 0.
		return e.def("icmp " + intCompare[op] + " i1 " + e.def("icmp ne i8 "+x+", 0") + ", " + e.def("icmp ne i8 "+y+", 0"))
	}
	cond := intCompare[op]
	if op != mir.OpEq && op != mir.OpNe {
		if e.isSigned(t) {
			cond = "s" + cond
		} else {
			cond = "u" + cond
		}
	}
	return e.def("icmp " + cond + " " + ty + " " + x + ", " + y)
}

func (e *emitter) binary(s mir.Stmt) string {
	t := s.A.Type
	ty := e.ty(t)
	switch s.Op {
	case mir.OpEq, mir.OpNe, mir.OpLt, mir.OpLe, mir.OpGt, mir.OpGe:
		if e.inMemory(t) {
			equal := e.def("call i1 " + e.equality(t) + "(ptr " + e.pointer(s.A) + ", ptr " + e.pointer(s.B) + ")")
			if s.Op == mir.OpNe {
				equal = e.def("xor i1 " + equal + ", true")
			}
			return e.truth(equal)
		}
		if e.kind(t) == types.KindString {
			x := e.text(s.A)
			return e.truth(e.strings(s.Op, x, e.text(s.B)))
		}
		x := e.value(s.A)
		return e.truth(e.compare(s.Op, t, x, e.value(s.B)))
	case mir.OpShl, mir.OpShr:
		return e.shift(s)
	}
	if e.kind(t) == types.KindString && s.Op == mir.OpAdd {
		x := e.whole(s.A)
		return e.def("call " + stringType + " " + e.rt("cb.string.concat") + "(" + x + ", " + e.whole(s.B) + ")")
	}
	x := e.value(s.A)
	y := e.value(s.B)
	switch {
	case e.kind(t) == types.KindString:
		// min and max: the one that sorts first, or last.
		order := e.def("call i32 " + e.rt("cb.string.compare") + "(ptr " + e.part(ty, x, 0) + ", i64 " + e.part(ty, x, 1) + ", ptr " + e.part(ty, y, 0) + ", i64 " + e.part(ty, y, 1) + ")")
		cond := "sle"
		if s.Op == mir.OpMax {
			cond = "sge"
		}
		first := e.def("icmp " + cond + " i32 " + order + ", 0")
		return e.def("select i1 " + first + ", " + ty + " " + x + ", " + ty + " " + y)
	case e.isFloat(t):
		if s.Op == mir.OpMin || s.Op == mir.OpMax {
			name := "llvm.minimum."
			if s.Op == mir.OpMax {
				name = "llvm.maximum."
			}
			suffix := "f64"
			if ty == "float" {
				suffix = "f32"
			}
			e.m.Declare(ty + " @" + name + suffix + "(" + ty + ", " + ty + ")")
			return e.def("call " + ty + " @" + name + suffix + "(" + ty + " " + x + ", " + ty + " " + y + ")")
		}
		return e.def(floatOps[s.Op] + " " + ty + " " + x + ", " + y)
	}
	signed := e.isSigned(t)
	switch s.Op {
	case mir.OpAdd, mir.OpSub, mir.OpMul, mir.OpAnd, mir.OpOr, mir.OpXor:
		// No `nsw` or `nuw`: overflow wraps, as the language says.
		return e.def(plainOps[s.Op] + " " + ty + " " + x + ", " + y)
	case mir.OpAndNot:
		return e.def("and " + ty + " " + x + ", " + e.def("xor "+ty+" "+y+", -1"))
	case mir.OpMin, mir.OpMax:
		name := "llvm.umin."
		switch {
		case s.Op == mir.OpMin && signed:
			name = "llvm.smin."
		case s.Op == mir.OpMax && signed:
			name = "llvm.smax."
		case s.Op == mir.OpMax:
			name = "llvm.umax."
		}
		e.m.Declare(ty + " @" + name + ty + "(" + ty + ", " + ty + ")")
		return e.def("call " + ty + " @" + name + ty + "(" + ty + " " + x + ", " + ty + " " + y + ")")
	case mir.OpDiv, mir.OpRem:
		// The divisor is not zero: a check before this statement saw to it.
		if !signed {
			if s.Op == mir.OpDiv {
				return e.def("udiv " + ty + " " + x + ", " + y)
			}
			return e.def("urem " + ty + " " + x + ", " + y)
		}
		// The smallest value divided by -1 does not fit, and LLVM leaves that
		// division undefined. The language says it wraps: x / -1 is 0 - x, and
		// x % -1 is 0. So -1 is never given to the instruction.
		minus := e.def("icmp eq " + ty + " " + y + ", -1")
		safe := e.def("select i1 " + minus + ", " + ty + " 1, " + ty + " " + y)
		if s.Op == mir.OpDiv {
			quotient := e.def("sdiv " + ty + " " + x + ", " + safe)
			negated := e.def("sub " + ty + " 0, " + x)
			return e.def("select i1 " + minus + ", " + ty + " " + negated + ", " + ty + " " + quotient)
		}
		remainder := e.def("srem " + ty + " " + x + ", " + safe)
		return e.def("select i1 " + minus + ", " + ty + " 0, " + ty + " " + remainder)
	}
	broken("a binary operator without an emitter")
	return ""
}

// shift emits `x << count` and `x >> count`. LLVM leaves a shift by the width or more
// undefined, and the language gives it a value: 0, or for a negative signed value
// shifted right, -1. So the count the instruction gets is always below the width.
func (e *emitter) shift(s mir.Stmt) string {
	T := e.p.Types
	t := s.A.Type
	ty := e.ty(t)
	width := T.Bits(e.under(t))
	cty := e.ty(s.B.Type)
	cwidth := T.Bits(e.under(s.B.Type))
	x := e.value(s.A)
	count := e.value(s.B)
	// The count is compared in its own type, before it is made as wide as x: cutting
	// it first could turn a large count into a small one.
	large := e.def("icmp uge " + cty + " " + count + ", " + strconv.Itoa(width))
	switch {
	case cwidth > width:
		count = e.def("trunc " + cty + " " + count + " to " + ty)
	case cwidth < width:
		count = e.def("zext " + cty + " " + count + " to " + ty)
	}
	if s.Op == mir.OpShr && e.isSigned(t) {
		// Shifting by width - 1 leaves only copies of the sign.
		capped := e.def("select i1 " + large + ", " + ty + " " + strconv.Itoa(width-1) + ", " + ty + " " + count)
		return e.def("ashr " + ty + " " + x + ", " + capped)
	}
	op := "shl"
	if s.Op == mir.OpShr {
		op = "lshr"
	}
	capped := e.def("select i1 " + large + ", " + ty + " 0, " + ty + " " + count)
	shifted := e.def(op + " " + ty + " " + x + ", " + capped)
	return e.def("select i1 " + large + ", " + ty + " 0, " + ty + " " + shifted)
}

// widen returns an integer value as an i64, by its sign.
func (e *emitter) widen(v string, t types.Type) string {
	ty := e.ty(t)
	if ty == "i64" {
		return v
	}
	if e.isSigned(t) {
		return e.def("sext " + ty + " " + v + " to i64")
	}
	return e.def("zext " + ty + " " + v + " to i64")
}

// convert emits the conversion of an operand to another type.
func (e *emitter) convert(o mir.Operand, to types.Type) string {
	T := e.p.Types
	from := o.Type
	fty, tty := e.ty(from), e.ty(to)
	fromKind, toKind := e.kind(from), e.kind(to)
	v := ""
	if fromKind != types.KindString {
		v = e.value(o)
	}
	switch {
	case fromKind == types.KindRaw && toKind == types.KindRaw, fromKind == types.KindChan && toKind == types.KindChan:
		// One address under another type. C may get it back, so it stays the one that C has to have (see firstForm).
		return v
	case fromKind == types.KindRaw:
		// A number is compared by its bits. A pointer narrower than the number gets zeros above it.
		return e.def("ptrtoint ptr " + v + " to " + tty)
	case toKind == types.KindRaw:
		return e.def("inttoptr " + fty + " " + v + " to ptr")
	case e.isInt(from) && e.isInt(to):
		fw, tw := T.Bits(e.under(from)), T.Bits(e.under(to))
		switch {
		case fw > tw:
			return e.def("trunc " + fty + " " + v + " to " + tty)
		case fw < tw && e.isSigned(from):
			return e.def("sext " + fty + " " + v + " to " + tty)
		case fw < tw:
			return e.def("zext " + fty + " " + v + " to " + tty)
		}
		return v
	case e.isInt(from) && e.isFloat(to):
		if e.isSigned(from) {
			return e.def("sitofp " + fty + " " + v + " to " + tty)
		}
		return e.def("uitofp " + fty + " " + v + " to " + tty)
	case e.isFloat(from) && e.isInt(to):
		// The saturating conversions: a value out of range becomes the nearest the
		// type has, and NaN becomes 0. The plain ones are undefined there.
		name := "llvm.fptoui.sat."
		if e.isSigned(to) {
			name = "llvm.fptosi.sat."
		}
		suffix := "f64"
		if fty == "float" {
			suffix = "f32"
		}
		e.m.Declare(tty + " @" + name + tty + "." + suffix + "(" + fty + ")")
		return e.def("call " + tty + " @" + name + tty + "." + suffix + "(" + fty + " " + v + ")")
	case e.isFloat(from) && e.isFloat(to):
		switch {
		case fty == "float" && tty == "double":
			return e.def("fpext float " + v + " to double")
		case fty == "double" && tty == "float":
			return e.def("fptrunc double " + v + " to float")
		}
		return v
	case e.isInt(from) && toKind == types.KindString:
		return e.def("call " + stringType + " " + e.rt("cb.string.fromrune") + "(i64 " + e.widen(v, from) + ")")
	case fromKind == types.KindString && toKind == types.KindSlice:
		name := "cb.string.tobytes"
		if T.Bits(e.under(T.Elem(e.under(to)))) == 32 {
			name = "cb.string.torunes"
		}
		return e.def("call " + sliceType + " " + e.rt(name) + "(" + e.text(o) + ")")
	case fromKind == types.KindSlice && toKind == types.KindString:
		name := "cb.string.frombytes"
		if T.Bits(e.under(T.Elem(e.under(from)))) == 32 {
			name = "cb.string.fromrunes"
		}
		return e.def("call " + stringType + " " + e.rt(name) + "(ptr " + e.part(sliceType, v, 0) + ", i64 " + e.part(sliceType, v, 1) + ")")
	}
	broken("a conversion from " + T.String(from) + " to " + T.String(to))
	return ""
}

// printed writes a value of a basic type.
func (e *emitter) printed(v string, t types.Type) {
	T := e.p.Types
	ty := e.ty(t)
	u := e.under(t)
	switch {
	case T.IsBoolean(u):
		e.line("call void " + e.rt("cb.print.bool") + "(i8 " + v + ")")
	case T.IsString(u):
		e.line("call void " + e.rt("cb.print.string") + "(ptr " + e.part(ty, v, 0) + ", i64 " + e.part(ty, v, 1) + ")")
	case T.IsFloat(u):
		single := "false"
		if ty == "float" {
			v = e.def("fpext float " + v + " to double")
			single = "true"
		}
		e.line("call void " + e.rt("cb.print.float") + "(double " + v + ", i1 " + single + ")")
	case e.isSigned(t):
		e.line("call void " + e.rt("cb.print.int") + "(i64 " + e.widen(v, t) + ")")
	default:
		e.line("call void " + e.rt("cb.print.uint") + "(i64 " + e.widen(v, t) + ")")
	}
}

func (e *emitter) print(s mir.Stmt) {
	T := e.p.Types
	values := []string{}
	if e.on.Threads {
		// The values are read before the output is taken, for the thread sanitizer looks away
		// from there on.
		for _, arg := range s.Args {
			if T.IsString(e.under(arg.Type)) {
				values = append(values, e.text(arg))
			} else {
				values = append(values, e.value(arg))
			}
		}
		e.line("call void " + e.rt("cb.out.take") + "()")
	}
	for i, arg := range s.Args {
		if i > 0 && s.Flag {
			e.line("call void " + e.rt("cb.print.space") + "()")
		}
		switch text := T.IsString(e.under(arg.Type)); {
		case text && e.on.Threads:
			e.line("call void " + e.rt("cb.print.string") + "(" + values[i] + ")")
		case text:
			e.line("call void " + e.rt("cb.print.string") + "(" + e.text(arg) + ")")
		case e.on.Threads:
			e.printed(values[i], arg.Type)
		default:
			e.printed(e.value(arg), arg.Type)
		}
	}
	if s.Flag {
		e.line("call void " + e.rt("cb.print.line") + "()")
	}
	if e.on.Threads {
		e.line("call void " + e.rt("cb.out.give") + "()")
		return
	}
	e.line("call void " + e.rt("cb.out.flush") + "()")
}

func (e *emitter) clear(s mir.Stmt) {
	T := e.p.Types
	at, t := e.address(s.Base)
	if e.kind(t) == types.KindMap {
		m, _ := e.header(s.Base)
		e.freeing(t, "", "void "+e.rt("cb.map.clear")+"(ptr "+m+", ptr "+e.descriptor(t)+")")
		return
	}
	v := e.def("load " + sliceType + ", ptr " + at)
	elem := T.Elem(e.under(t))
	if T.NeedsDrop(elem) {
		// Every element is taken out, its bytes are set to zero, and what was taken
		// out is freed then: freeing can run a cleanup method of the program, and a
		// method that reads the slice must find the zero value, not the element that
		// is being freed.
		e.m.Declare("void @llvm.memset.p0.i64(ptr, i8, i64, i1)")
		taken := e.room(elem)
		e.each(e.part(sliceType, v, 0), "0", e.part(sliceType, v, 1), elem, func(at string) {
			e.move(taken, at, elem)
			e.line("call void @llvm.memset.p0.i64(ptr " + at + ", i8 0, i64 " + e.size(elem) + ", i1 false)")
			e.dropAt(taken, elem)
		})
	}
	bytes := e.def("mul i64 " + e.part(sliceType, v, 1) + ", " + e.size(elem))
	e.m.Declare("void @llvm.memset.p0.i64(ptr, i8, i64, i1)")
	e.line("call void @llvm.memset.p0.i64(ptr " + e.part(sliceType, v, 0) + ", i8 0, i64 " + bytes + ", i1 false)")
}

// ---- Terminators

// arguments returns the arguments of a call, from the argument first on, as the call instruction lists
// them. sig is how the function behind the call takes them.
func (e *emitter) arguments(t mir.Term, first int, sig signature) []string {
	if len(t.Args)-first != len(sig.params) {
		broken("a call in " + e.f.Name + " with another number of arguments than the function takes")
	}
	args := []string{}
	for i := first; i < len(t.Args); i++ {
		arg := t.Args[i]
		switch {
		case sig.params[i-first].how == byPlace:
			if arg.Pass == mir.PassLend && arg.Value.Kind != mir.OperandCopy {
				// A value that lies nowhere yet.
				at := e.room(arg.Value.Type)
				e.put(at, arg.Value)
				args = append(args, "ptr "+at)
				break
			}
			from := e.address
			if arg.Pass != mir.PassInout && e.merges(t) {
				from = e.lends
			}
			at, _ := from(arg.Value.Place)
			args = append(args, "ptr "+at)
		case e.inMemory(arg.Value.Type) && sig.params[i-first].how == asValue:
			at := e.pointer(arg.Value)
			if arg.Pass == mir.PassCopy {
				e.kept(arg.Value, at) // the copy has counts of its own
			}
			args = append(args, e.from(sig.params[i-first], at))
		case e.inMemory(arg.Value.Type):
			// The callee gets the bytes in a place of its own. When it gets a copy,
			// that is its own value too, with its own counts.
			at := e.room(arg.Value.Type)
			e.put(at, arg.Value)
			if arg.Pass == mir.PassCopy {
				e.kept(arg.Value, at)
			}
			args = append(args, "ptr "+at)
		default:
			v := e.value(arg.Value)
			if arg.Pass == mir.PassCopy && arg.Value.Kind == mir.OperandCopy {
				// The copy is a value of the callee, with a count of its own.
				switch e.kind(arg.Value.Type) {
				case types.KindString:
					e.line("call void " + e.rt("cb.string.keep") + "(ptr " + e.part(stringType, v, 2) + ")")
				case types.KindShared, types.KindChan:
					e.line("call void " + e.rt("cb.shared.keep") + "(ptr " + v + ")")
				}
			}
			args = append(args, e.ty(arg.Value.Type)+" "+v)
		}
		if ty := sig.params[i-first].ty; !strings.HasPrefix(args[i-first], ty+" ") {
			broken("an argument of a call in " + e.f.Name + " that the function takes as " + ty + ": " + args[i-first])
		}
	}
	return args
}

// destinations returns the addresses of the places that the results of a call go to.
func (e *emitter) destinations(t mir.Term) []string {
	out := []string{}
	for _, d := range t.Dests {
		at, _ := e.address(d)
		out = append(out, at)
	}
	return out
}

func (e *emitter) term(t mir.Term) {
	if e.opts.Sanitize {
		// What the terminator yields is written to its destinations.
		for _, d := range t.Dests {
			e.live(d)
		}
	}
	block := func(i int32) string {
		return "label %b" + strconv.Itoa(int(i))
	}
	switch t.Kind {
	case mir.TermGoto:
		e.line("br " + block(t.Then))
	case mir.TermBranch:
		bit := e.def("icmp ne i8 " + e.value(t.A) + ", 0")
		e.line("br i1 " + bit + ", " + block(t.Then) + ", " + block(t.Else))
	case mir.TermReturn:
		if e.f.NoReturn {
			e.cameBack(t)
			return
		}
		if e.opts.Sanitize {
			e.unmark()
		}
		e.returns()
	case mir.TermUnreachable:
		e.line("unreachable")
	case mir.TermResume:
		if !e.flight.unwinds || e.sealed {
			// Nothing jumps here.
			e.line("unreachable")
			return
		}
		if e.opts.Sanitize {
			e.unmark()
		}
		e.resume(e.def("load ptr, ptr " + e.slotOfPanic()))
	case mir.TermCall:
		if at, ok := e.flight.at["rangeFailed"]; ok && at == t.Func {
			// The call raises the panic of a loop over a function: it is a failed
			// check, written where the loop stands.
			e.requests(t.Span)
			e.where(t.Span)
		}
		if at, ok := e.flight.at["start"]; ok && at == t.Func && !e.f.Noted || e.on.Threads && e.p.Funcs[t.Func].Noted && !e.f.Noted {
			at := e.site(t.Span, 0)
			if _, ok := e.madeFor(); ok && e.f.Pkg != e.flight.held {
				at = e.placed(t.Span, 0) // no trace shows this function, and the statement is where it was called
			}
			e.notes(at)
		}
		// The call of a part of this function is none that the program wrote.
		e.apartly = e.p.Funcs[t.Func].Part != ""
		name, sig := e.symbol(t.Func), e.signature(e.p.Funcs[t.Func])
		args := e.arguments(t, 0, sig)
		c := e.calls(sig, name, args, e.destinations(t))
		e.leaving(e.flight.panics.Crosses[t.Func], c.into, c.text, t.Span, t.Unwind)
		e.lands(c)
		e.apartly = false
		e.given(t)
		e.line("br " + block(t.Then))
	case mir.TermCallValue:
		e.callValue(t)
		e.given(t)
		e.line("br " + block(t.Then))
	case mir.TermCallMethod:
		// The function in the method table gets the address of the value, and makes
		// the copy the method works on before any code of the program runs.
		e.fitsSlot(t)
		at, _ := e.address(t.Args[0].Value.Place)
		function, self := e.method(at, int(t.Slot))
		sig := e.signatureOf(e.p.Types.IMethod(e.p.Types.Underlying(t.Args[0].Value.Type), int(t.Slot)).Sig)
		args := []string{"ptr " + self}
		args = append(args, e.arguments(t, 1, sig)...)
		c := e.calls(sig, function, args, e.destinations(t))
		if t.Args[0].Pass == mir.PassMove {
			// The entry of a method that the interface lists as `sink` consumes what
			// the value held, also where it panics. The box that kept it is all that is
			// left, and it is freed here: the function that owned the value knows where
			// it is.
			release := "call void " + e.rt("cb.iface.release") + "(ptr " + at + ")"
			if e.flight.unwinds && !e.sealed {
				e.invoke(c.into, c.text, e.site(t.Span, 0), func(panicked string) {
					e.line(release)
					e.onward(panicked, t.Unwind)
				})
			} else {
				e.line(c.into + "call " + c.text)
			}
			e.line(release)
		} else {
			e.leaving(true, c.into, c.text, t.Span, t.Unwind)
		}
		e.lands(c)
		e.given(t)
		e.line("br " + block(t.Then))
	case mir.TermIs:
		at, _ := e.address(t.A.Place)
		desc := e.def("load ptr, ptr " + e.table(at))
		is := ""
		if e.p.Types.IsDynamic(t.Type) {
			// The type of the value has the methods when it has a table for them.
			is = e.def("icmp ne ptr " + e.def("call ptr "+e.finder(t.Type)+"(ptr "+desc+", i64 0)") + ", null")
		} else {
			is = e.def("icmp eq ptr " + desc + ", " + e.typeDesc(t.Type))
		}
		e.line("br i1 " + is + ", " + block(t.Then) + ", " + block(t.Else))
	case mir.TermFind:
		m, mt := e.header(t.A.Place)
		key := e.held(t.X)
		found := e.def("call ptr " + e.rt("cb.map.lookup") + "(ptr " + m + ", ptr " + e.descriptor(mt) + ", ptr " + key + ")")
		have := e.label("have")
		e.line("br i1 " + e.def("icmp ne ptr "+found+", null") + ", label %" + have + ", " + block(t.Else))
		e.mark(have)
		// The local stands for what the entry holds: it gets the address.
		value := e.def("getelementptr inbounds " + e.entryType(mt) + ", ptr " + found + ", i32 0, i32 2")
		e.line("store ptr " + value + ", ptr " + e.addr[t.Dests[0].Root])
		e.line("br " + block(t.Then))
	case mir.TermCompare:
		e.requests(t.Span)
		e.where(t.Span)
		equal := e.tmp()
		e.leaving(true, equal+" = ", "i1 "+e.equality(t.X.Type)+"(ptr "+e.pointer(t.X)+", ptr "+e.pointer(t.Y)+")", t.Span, t.Unwind)
		if t.Op == mir.OpNe {
			equal = e.def("xor i1 " + equal + ", true")
		}
		at, _ := e.address(t.Dests[0])
		e.line("store i8 " + e.truth(equal) + ", ptr " + at)
		e.line("br " + block(t.Then))
	case mir.TermAssert:
		switch t.Panic {
		case mir.PanicDeferred:
			// The statement before this found it: see runDefers.
			e.line("br " + block(t.Then))
			return
		case mir.PanicHeld:
			// Every use of what the holder holds compares its tag.
			e.line("br " + block(t.Then))
			return
		case mir.PanicInjected:
			e.failing(t, "true", "0", false, "0")
			return
		case mir.PanicSend:
			// The value is still there where the channel was closed.
			at, xt := e.address(t.X.Place)
			e.failing(t, e.def("icmp eq i8 "+e.tag(at, xt)+", "+strconv.Itoa(mir.AltAbsent)), "0", false, "0")
			return
		case mir.PanicClose:
			e.failing(t, e.def("icmp ne i8 "+e.value(t.X)+", 0"), "0", false, "0")
			return
		case mir.PanicHash:
			// Hashing the key finds a value that cannot be compared, and the hash is
			// then dropped: the statement that uses the key computes it again.
			e.requests(t.Span)
			e.where(t.Span)
			e.leaving(true, e.tmp()+" = ", "i64 "+e.hashing(t.X.Type)+"(ptr "+e.held(t.X)+", i64 0)", t.Span, t.Unwind)
			e.line("br " + block(t.Then))
			return
		}
		x := e.value(t.X)
		xt := e.ty(t.X.Type)
		y := "0"
		ok := ""
		switch t.Panic {
		case mir.PanicIndex:
			// One unsigned comparison also catches a negative index.
			y = e.value(t.Y)
			ok = e.def("icmp ult i64 " + x + ", " + y)
		case mir.PanicSliceHigh, mir.PanicSliceLow:
			y = e.value(t.Y)
			ok = e.def("icmp ule i64 " + x + ", " + y)
		case mir.PanicMakeCap:
			y = e.value(t.Y)
			ok = e.def("icmp sle i64 " + x + ", " + y)
		case mir.PanicDivide:
			ok = e.def("icmp ne " + xt + " " + x + ", 0")
		case mir.PanicShift, mir.PanicMakeLen, mir.PanicMakeChan:
			ok = e.def("icmp sge " + xt + " " + x + ", 0")
		default:
			broken("a check of an unknown kind")
		}
		wrong := t.X
		if t.Panic == mir.PanicMakeCap {
			wrong = t.Y
		}
		e.failing(t, ok, e.widen(x, t.X.Type), e.above(wrong), y)
	case mir.TermSwitch:
		e.branchOnTag(t)
	case mir.TermTrap:
		e.trap(t)
	case mir.TermPanic:
		e.panicWith(t)
	default:
		broken("a block without a terminator")
	}
}
