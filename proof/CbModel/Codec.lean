import Lean.Data.Json
import CbModel.Format
import CbModel.Mir

/-!
# The JSON form of MIR, read and written

`cb` writes a program's MIR as JSON (`internal/mir/json.go` in the compiler), and the model
reads that JSON into its own MIR (`CbModel.Mir`). This file holds the reader and its inverse,
the writer. The two are checked together: the model reads every program of the corpus and
writes it back, and the JSON it writes must be the JSON it read (`cbmodel roundtrip`). A
field the reader drops, misreads or invents shows there as a difference.

The reader is strict. A record that lacks a field, a field of the wrong kind, a name that
names nothing, a format other than `comeback-mir`, or a version other than the one the
model knows, is refused with the path of what is wrong. Five fields may be missing, since `cb`
writes them only where they say something, and one that is written and says nothing is refused:
`lends` of a function type and `part` of a statement where they are `0`, `only` of a source of
a clause where it names no result, and `drain` of a local where it is false. The fifth is
`clause` of a function type, which is written only where `borrows` and `lends` do not say all
of it.
-/

namespace CbModel.Codec

open Lean (Json JsonNumber)
open CbModel.Mir

/-- What is wrong with the JSON, and where: the path from the top of the program, as field
names and list positions. -/
structure Problem where
  path : List String
  message : String

/-- The problem as one line: the path, then what is wrong there. -/
def Problem.render (p : Problem) : String :=
  let path := p.path.foldl (fun acc step =>
    if acc.isEmpty || step.startsWith "[" then acc ++ step else acc ++ "." ++ step) ""
  if path.isEmpty then p.message else path ++ ": " ++ p.message

/-- A reader of JSON: a value, or the problem that stops it. -/
abbrev Read := Except Problem

/-- Refuses the JSON at hand. -/
def fail (message : String) : Read α :=
  .error { path := [], message }

/-- Runs a reader one step down the path, so that a problem it meets names that step. -/
def within (step : String) (r : Read α) : Read α :=
  r.mapError fun p => { p with path := step :: p.path }

/-! ## Reading -/

/-- Reads the field `key` of an object with `f`. -/
def get (j : Json) (key : String) (f : Json → Read α) : Read α :=
  match j with
  | .obj _ =>
    match j.getObjVal? key with
    | .ok v => within key (f v)
    | .error _ => fail s!"the field \"{key}\" is missing"
  | _ => fail "an object is expected"

def readInt (j : Json) : Read Int :=
  match j.getInt? with
  | .ok i => .ok i
  | .error _ => fail "an integer is expected"

/-- Reads the number `key` of an object, a field that `cb` writes only where it is not `0`. -/
def getOrZero (j : Json) (key : String) : Read Int :=
  match j.getObjVal? key with
  | .ok v => within key do
    let i ← readInt v
    if i == 0 then fail "0 is expected to be left out" else return i
  | .error _ => return 0

def readBool (j : Json) : Read Bool :=
  match j with
  | .bool b => .ok b
  | _ => fail "true or false is expected"

/-- Reads the mark `key` of an object, a field that `cb` writes only where it is set. -/
def getOrFalse (j : Json) (key : String) : Read Bool :=
  match j.getObjVal? key with
  | .ok v => within key do
    if ← readBool v then return true else fail "false is expected to be left out"
  | .error _ => return false

def readStr (j : Json) : Read String :=
  match j with
  | .str s => .ok s
  | _ => fail "a string is expected"

/-- Reads a list, each item with `f`. -/
def readArray (f : Json → Read α) (j : Json) : Read (Array α) :=
  match j with
  | .arr xs => do
    let mut out := Array.mkEmpty xs.size
    let mut i := 0
    for x in xs do
      out := out.push (← within s!"[{i}]" (f x))
      i := i + 1
    return out
  | _ => fail "a list is expected"

/-- Reads the numbers `key` of an object, a field that `cb` writes only where there are any. -/
def getOrEmpty (j : Json) (key : String) : Read (Array Int) :=
  match j.getObjVal? key with
  | .ok v => within key do
    let xs ← readArray readInt v
    if xs.isEmpty then fail "an empty list is expected to be left out" else return xs
  | .error _ => return #[]

/-- Reads a name with `ofName?`; `what` says what the name should name. -/
def readName (ofName? : String → Option α) (what : String) (j : Json) : Read α :=
  match j with
  | .str s =>
    match ofName? s with
    | some a => .ok a
    | none => fail s!"\"{s}\" names no {what}"
  | _ => fail s!"the name of a {what} is expected"

def readSpan (j : Json) : Read Span :=
  match j with
  | .arr #[a, b] => do
    return { start := ← within "[0]" (readInt a), stop := ← within "[1]" (readInt b) }
  | _ => fail "a span of two offsets is expected"

/-! ## Writing -/

def int (i : Int) : Json := .num (JsonNumber.fromInt i)

def ints (xs : Array Int) : Json := .arr (xs.map int)

def span (s : Span) : Json := .arr #[int s.start, int s.stop]

end CbModel.Codec

/-! ## Names

Each name is the one `cb` gives, the name of the Go constant without its prefix and with a
lower case first letter. The writer is a `match` on every constructor, so Lean refuses one
that is missing there; a name the reader lacks is refused at its first use.

A reader says `Option.none` in full: in the body of `TermKind.ofName?` a bare `none` is
`TermKind.none`, which Lean would quietly wrap in `some`, and a name that names nothing
would be read as the constructor `none`. -/

namespace CbModel.Mir

def BasicKind.name : BasicKind → String
  | .invalid => "invalid" | .bool => "bool" | .int => "int" | .int8 => "int8"
  | .int16 => "int16" | .int32 => "int32" | .int64 => "int64" | .uint => "uint"
  | .uint8 => "uint8" | .uint16 => "uint16" | .uint32 => "uint32" | .uint64 => "uint64"
  | .uintptr => "uintptr" | .float32 => "float32" | .float64 => "float64"
  | .string => "string" | .nocopy => "nocopy" | .untypedBool => "untypedBool"
  | .untypedInt => "untypedInt" | .untypedRune => "untypedRune"
  | .untypedFloat => "untypedFloat" | .untypedString => "untypedString"
  | .untypedNull => "untypedNull"

def BasicKind.ofName? : String → Option BasicKind
  | "invalid" => some .invalid | "bool" => some .bool | "int" => some .int
  | "int8" => some .int8 | "int16" => some .int16 | "int32" => some .int32
  | "int64" => some .int64 | "uint" => some .uint | "uint8" => some .uint8
  | "uint16" => some .uint16 | "uint32" => some .uint32 | "uint64" => some .uint64
  | "uintptr" => some .uintptr | "float32" => some .float32 | "float64" => some .float64
  | "string" => some .string | "nocopy" => some .nocopy
  | "untypedBool" => some .untypedBool | "untypedInt" => some .untypedInt
  | "untypedRune" => some .untypedRune | "untypedFloat" => some .untypedFloat
  | "untypedString" => some .untypedString | "untypedNull" => some .untypedNull
  | _ => Option.none

def Mode.name : Mode → String
  | .byDefault => "default" | .inout => "inout" | .sink => "sink"

def Mode.ofName? : String → Option Mode
  | "default" => some .byDefault | "inout" => some .inout | "sink" => some .sink
  | _ => Option.none

def ChanDir.name : ChanDir → String
  | .both => "both" | .sends => "sends" | .receives => "receives"

def ChanDir.ofName? : String → Option ChanDir
  | "both" => some .both | "sends" => some .sends | "receives" => some .receives
  | _ => Option.none

def LocalKind.name : LocalKind → String
  | .param => "param" | .result => "result" | .var => "var" | .temp => "temp"

def LocalKind.ofName? : String → Option LocalKind
  | "param" => some .param | "result" => some .result | "var" => some .var
  | "temp" => some .temp | _ => Option.none

def ProjKind.name : ProjKind → String
  | .field => "field" | .index => "index" | .payload => "payload"
  | .concrete => "concrete" | .deref => "deref" | .lent => "lent" | .shared => "shared"

def ProjKind.ofName? : String → Option ProjKind
  | "field" => some .field | "index" => some .index | "payload" => some .payload
  | "concrete" => some .concrete | "deref" => some .deref | "lent" => some .lent
  | "shared" => some .shared | _ => Option.none

def OperandKind.name : OperandKind → String
  | .none => "none" | .const => "const" | .copy => "copy" | .zero => "zero"
  | .move => "move"

def OperandKind.ofName? : String → Option OperandKind
  | "none" => some .none | "const" => some .const | "copy" => some .copy
  | "zero" => some .zero | "move" => some .move | _ => Option.none

def PassKind.name : PassKind → String
  | .copy => "copy" | .move => "move" | .lend => "lend" | .inout => "inout" | .ref => "ref"

def PassKind.ofName? : String → Option PassKind
  | "copy" => some .copy | "move" => some .move | "lend" => some .lend
  | "inout" => some .inout | "ref" => some .ref | _ => Option.none

def StmtKind.name : StmtKind → String
  | .assign => "assign" | .print => "print" | .delete => "delete" | .clear => "clear"
  | .borrow => "borrow" | .«end» => "end" | .drop => "drop" | .swap => "swap"
  | .held => "held"

def StmtKind.ofName? : String → Option StmtKind
  | "assign" => some .assign | "print" => some .print | "delete" => some .delete
  | "clear" => some .clear | "borrow" => some .borrow | "end" => some .«end»
  | "drop" => some .drop | "swap" => some .swap | "held" => some .held
  | _ => Option.none

def RvalueKind.name : RvalueKind → String
  | .use => "use" | .unary => "unary" | .binary => "binary" | .convert => "convert"
  | .len => "len" | .cap => "cap" | .makeSlice => "makeSlice" | .makeMap => "makeMap"
  | .window => "window" | .grow => "grow" | .append => "append" | .copy => "copy"
  | .mapEntry => "mapEntry" | .mapEnd => "mapEnd" | .mapNext => "mapNext"
  | .mapKey => "mapKey" | .mapValue => "mapValue" | .mapLookup => "mapLookup"
  | .mapTake => "mapTake" | .pop => "pop"
  | .build => "build" | .tag => "tag" | .interface => "interface"
  | .«as» => "as" | .decode => "decode" | .new => "new" | .share => "share" | .replace => "replace"
  | .clone => "clone" | .closure => "closure" | .defer => "defer"
  | .runDefers => "runDefers" | .addr => "addr" | .data => "data" | .offset => "offset"
  | .pointee => "pointee" | .read => "read" | .rawSlice => "rawSlice"
  | .atomic => "atomic" | .extern => "extern" | .errno => "errno" | .member => "member"
  | .makeChan => "makeChan" | .send => "send" | .receive => "receive" | .close => "close"
  | .select => "select" | .sent => "sent" | .received => "received"

def RvalueKind.ofName? : String → Option RvalueKind
  | "use" => some .use | "unary" => some .unary | "binary" => some .binary
  | "convert" => some .convert | "len" => some .len | "cap" => some .cap
  | "makeSlice" => some .makeSlice | "makeMap" => some .makeMap | "window" => some .window
  | "grow" => some .grow | "append" => some .append | "copy" => some .copy
  | "mapEntry" => some .mapEntry | "mapEnd" => some .mapEnd | "mapNext" => some .mapNext
  | "mapKey" => some .mapKey | "mapValue" => some .mapValue
  | "mapLookup" => some .mapLookup | "mapTake" => some .mapTake | "pop" => some .pop
  | "build" => some .build
  | "tag" => some .tag | "interface" => some .interface | "as" => some .«as»
  | "decode" => some .decode | "new" => some .new | "share" => some .share
  | "replace" => some .replace
  | "clone" => some .clone | "closure" => some .closure | "defer" => some .defer
  | "runDefers" => some .runDefers | "addr" => some .addr | "data" => some .data
  | "offset" => some .offset | "pointee" => some .pointee | "read" => some .read
  | "rawSlice" => some .rawSlice | "atomic" => some .atomic | "extern" => some .extern
  | "errno" => some .errno | "member" => some .member | "makeChan" => some .makeChan
  | "send" => some .send | "receive" => some .receive | "close" => some .close
  | "select" => some .select | "sent" => some .sent | "received" => some .received
  | _ => Option.none

def Op.name : Op → String
  | .none => "none" | .neg => "neg" | .not => "not" | .compl => "compl" | .add => "add"
  | .sub => "sub" | .mul => "mul" | .div => "div" | .rem => "rem" | .and => "and"
  | .or => "or" | .xor => "xor" | .andNot => "andNot" | .shl => "shl" | .shr => "shr"
  | .eq => "eq" | .ne => "ne" | .lt => "lt" | .le => "le" | .gt => "gt" | .ge => "ge"
  | .min => "min" | .max => "max"

def Op.ofName? : String → Option Op
  | "none" => some .none | "neg" => some .neg | "not" => some .not
  | "compl" => some .compl | "add" => some .add | "sub" => some .sub | "mul" => some .mul
  | "div" => some .div | "rem" => some .rem | "and" => some .and | "or" => some .or
  | "xor" => some .xor | "andNot" => some .andNot | "shl" => some .shl | "shr" => some .shr
  | "eq" => some .eq | "ne" => some .ne | "lt" => some .lt | "le" => some .le
  | "gt" => some .gt | "ge" => some .ge | "min" => some .min | "max" => some .max
  | _ => Option.none

def AtomicOp.name : AtomicOp → String
  | .none => "none" | .load => "load" | .store => "store" | .swap => "swap"
  | .compareAndSwap => "compareAndSwap" | .add => "add" | .and => "and" | .or => "or"

def AtomicOp.ofName? : String → Option AtomicOp
  | "none" => some .none | "load" => some .load | "store" => some .store
  | "swap" => some .swap | "compareAndSwap" => some .compareAndSwap | "add" => some .add
  | "and" => some .and | "or" => some .or | _ => Option.none

def PanicKind.name : PanicKind → String
  | .none => "none" | .index => "index" | .sliceHigh => "sliceHigh"
  | .sliceLow => "sliceLow" | .divide => "divide" | .shift => "shift"
  | .makeLen => "makeLen" | .makeCap => "makeCap" | .hash => "hash"
  | .deferred => "deferred" | .injected => "injected" | .held => "held"
  | .makeChan => "makeChan" | .send => "send" | .close => "close"

def PanicKind.ofName? : String → Option PanicKind
  | "none" => some .none | "index" => some .index | "sliceHigh" => some .sliceHigh
  | "sliceLow" => some .sliceLow | "divide" => some .divide | "shift" => some .shift
  | "makeLen" => some .makeLen | "makeCap" => some .makeCap | "hash" => some .hash
  | "deferred" => some .deferred | "injected" => some .injected | "held" => some .held
  | "makeChan" => some .makeChan | "send" => some .send | "close" => some .close
  | _ => Option.none

def HolderKind.name : HolderKind → String
  | .none => "none" | .«open» => "open" | .returned => "returned" | .full => "full"

def HolderKind.ofName? : String → Option HolderKind
  | "none" => some .none | "open" => some .«open» | "returned" => some .returned
  | "full" => some .full | _ => Option.none

def TermKind.name : TermKind → String
  | .none => "none" | .goto => "goto" | .branch => "branch" | .«return» => "return"
  | .call => "call" | .assert => "assert" | .panic => "panic"
  | .unreachable => "unreachable" | .switch => "switch" | .callMethod => "callMethod"
  | .is => "is" | .compare => "compare" | .find => "find" | .resume => "resume"
  | .callValue => "callValue" | .trap => "trap"

def TermKind.ofName? : String → Option TermKind
  | "none" => some .none | "goto" => some .goto | "branch" => some .branch
  | "return" => some .«return» | "call" => some .call | "assert" => some .assert
  | "panic" => some .panic | "unreachable" => some .unreachable | "switch" => some .switch
  | "callMethod" => some .callMethod | "is" => some .is | "compare" => some .compare
  | "find" => some .find | "resume" => some .resume | "callValue" => some .callValue
  | "trap" => some .trap | _ => Option.none

/- A name that names nothing is refused by every reader, `none` constructors or not. -/
#guard (BasicKind.ofName? "?").isNone && (Mode.ofName? "?").isNone &&
  (LocalKind.ofName? "?").isNone && (ProjKind.ofName? "?").isNone &&
  (OperandKind.ofName? "?").isNone && (PassKind.ofName? "?").isNone &&
  (StmtKind.ofName? "?").isNone && (RvalueKind.ofName? "?").isNone &&
  (Op.ofName? "?").isNone && (AtomicOp.ofName? "?").isNone &&
  (PanicKind.ofName? "?").isNone && (TermKind.ofName? "?").isNone &&
  (HolderKind.ofName? "?").isNone && (ChanDir.ofName? "?").isNone

end CbModel.Mir

namespace CbModel.Codec

open Lean (Json JsonNumber)
open CbModel.Mir

/-! ## Types -/

def readField (j : Json) : Read Field := do
  return {
    name := ← get j "name" readStr
    type := ← get j "type" readInt
    embedded := ← get j "embedded" readBool
    pkg := ← get j "pkg" readInt }

def writeField (f : Field) : Json :=
  Json.mkObj [("name", .str f.name), ("type", int f.type), ("embedded", .bool f.embedded),
    ("pkg", int f.pkg)]

def readParam (j : Json) : Read Param := do
  return {
    type := ← get j "type" readInt
    mode := ← get j "mode" (readName Mode.ofName? "mode")
    whole := ← get j "whole" readBool
    reads := ← get j "reads" readBool }

def writeParam (p : Param) : Json :=
  Json.mkObj [("type", int p.type), ("mode", .str p.mode.name), ("whole", .bool p.whole),
    ("reads", .bool p.reads)]

def readIMethod (j : Json) : Read IMethod := do
  return {
    name := ← get j "name" readStr
    sig := ← get j "sig" readInt
    mode := ← get j "mode" (readName Mode.ofName? "mode")
    whole := ← get j "whole" readBool
    pkg := ← get j "pkg" readInt }

def writeIMethod (m : IMethod) : Json :=
  Json.mkObj [("name", .str m.name), ("sig", int m.sig), ("mode", .str m.mode.name),
    ("whole", .bool m.whole), ("pkg", int m.pkg)]

def readMethod (j : Json) : Read Method := do
  return {
    name := ← get j "name" readStr
    mode := ← get j "mode" (readName Mode.ofName? "mode")
    whole := ← get j "whole" readBool
    isUnsafe := ← get j "unsafe" readBool
    sig := ← get j "sig" readInt }

def writeMethod (m : Method) : Json :=
  Json.mkObj [("name", .str m.name), ("mode", .str m.mode.name), ("whole", .bool m.whole),
    ("unsafe", .bool m.isUnsafe), ("sig", int m.sig)]

def readEnumMember (j : Json) : Read EnumMember := do
  return { name := ← get j "name" readStr, value := ← get j "value" readInt }

def writeEnumMember (m : EnumMember) : Json :=
  Json.mkObj [("name", .str m.name), ("value", int m.value)]

def readClauseSource (j : Json) : Read ClauseSource := do
  return { param := ← get j "param" readInt, self := ← get j "self" readBool,
           path := ← get j "path" (readArray readInt), only := ← getOrEmpty j "only" }

def writeClauseSource (s : ClauseSource) : Json :=
  Json.mkObj ([("param", int s.param), ("self", .bool s.self), ("path", ints s.path)] ++
    (if s.only.isEmpty then [] else [("only", ints s.only)]))

/-- Reads the clause of a function type, a field that `cb` leaves out where it adds nothing. -/
def readClause (j : Json) : Read (Option Clause) :=
  match j.getObjVal? "clause" with
  | .ok v => within "clause" do
    return some { sources := ← get v "from" (readArray readClauseSource),
                  lends := ← get v "lends" (readArray readInt) }
  | .error _ => return none

def writeClause (c : Clause) : Json :=
  Json.mkObj [("from", .arr (c.sources.map writeClauseSource)), ("lends", ints c.lends)]

def readTypeEntry (j : Json) : Read TypeEntry := do
  let kind ← get j "kind" readStr
  match kind with
  | "array" => return .array (← get j "elem" readInt) (← get j "len" readInt)
  | "slice" => return .slice (← get j "elem" readInt)
  | "optional" => return .optional (← get j "elem" readInt)
  | "pointer" => return .pointer (← get j "elem" readInt)
  | "raw" => return .raw (← get j "elem" readInt)
  | "shared" => return .shared (← get j "elem" readInt)
  | "chan" =>
    return .chan (← get j "elem" readInt)
      (← get j "dir" (readName ChanDir.ofName? "direction of a channel"))
  | "borrow" =>
    return .borrow (← get j "elem" readInt) (← get j "writes" readBool) (← get j "bits" readBool)
  | "map" => return .map (← get j "key" readInt) (← get j "value" readInt)
  | "result" => return .result (← get j "value" readInt) (← get j "err" readInt)
  | "tuple" => return .tuple (← get j "elems" (readArray readInt))
  | "struct" => return .struct (← get j "cell" readBool) (← get j "fields" (readArray readField))
  | "func" =>
    return .func (← get j "params" (readArray readParam)) (← get j "variadic" readBool)
      (← get j "results" readInt) (← get j "mutating" readBool)
      { source := ← get j "borrows" readInt, lends := ← getOrZero j "lends",
        clause := ← readClause j }
  | "interface" =>
    return .interface (← get j "methods" (readArray readIMethod))
      (← get j "members" (readArray readInt))
  | "enum" =>
    return .enum (← get j "base" readInt) (← get j "members" (readArray readEnumMember))
  | "named" =>
    return .named (← get j "name" readStr) (← get j "pkg" readInt) (← get j "underlying" readInt)
      (← get j "ofC" readInt) (← get j "methods" (readArray readMethod))
  | other =>
    match BasicKind.ofName? other with
    | some k => return .basic k
    | none => within "kind" (fail s!"\"{other}\" names no kind of type")

def writeTypeEntry : TypeEntry → Json
  | .basic k => Json.mkObj [("kind", .str k.name)]
  | .array elem len => Json.mkObj [("kind", .str "array"), ("elem", int elem), ("len", int len)]
  | .slice elem => Json.mkObj [("kind", .str "slice"), ("elem", int elem)]
  | .optional elem => Json.mkObj [("kind", .str "optional"), ("elem", int elem)]
  | .pointer elem => Json.mkObj [("kind", .str "pointer"), ("elem", int elem)]
  | .raw elem => Json.mkObj [("kind", .str "raw"), ("elem", int elem)]
  | .shared elem => Json.mkObj [("kind", .str "shared"), ("elem", int elem)]
  | .chan elem dir =>
    Json.mkObj [("kind", .str "chan"), ("elem", int elem), ("dir", .str dir.name)]
  | .borrow elem writes bits =>
    Json.mkObj [("kind", .str "borrow"), ("elem", int elem), ("writes", .bool writes),
      ("bits", .bool bits)]
  | .map key value => Json.mkObj [("kind", .str "map"), ("key", int key), ("value", int value)]
  | .result value err => Json.mkObj [("kind", .str "result"), ("value", int value), ("err", int err)]
  | .tuple elems => Json.mkObj [("kind", .str "tuple"), ("elems", ints elems)]
  | .struct cell fields =>
    Json.mkObj [("kind", .str "struct"), ("cell", .bool cell), ("fields", .arr (fields.map writeField))]
  | .func params variadic results mutating borrows =>
    Json.mkObj ([("kind", .str "func"), ("params", .arr (params.map writeParam)),
      ("variadic", .bool variadic), ("results", int results), ("mutating", .bool mutating),
      ("borrows", int borrows.source)] ++
      (if borrows.lends == 0 then [] else [("lends", int borrows.lends)]) ++
      (borrows.clause.map fun c => ("clause", writeClause c)).toList)
  | .interface methods members =>
    Json.mkObj [("kind", .str "interface"), ("methods", .arr (methods.map writeIMethod)),
      ("members", ints members)]
  | .enum base members =>
    Json.mkObj [("kind", .str "enum"), ("base", int base),
      ("members", .arr (members.map writeEnumMember))]
  | .named name pkg underlying ofC methods =>
    Json.mkObj [("kind", .str "named"), ("name", .str name), ("pkg", int pkg),
      ("underlying", int underlying), ("ofC", int ofC), ("methods", .arr (methods.map writeMethod))]

/-! ## Places, operands and constants -/

def readProj (j : Json) : Read Proj := do
  return {
    kind := ← get j "kind" (readName ProjKind.ofName? "kind of projection")
    field := ← get j "field" readInt
    loc := ← get j "local" readInt
    const := ← get j "const" readInt
    type := ← get j "type" readInt }

def writeProj (p : Proj) : Json :=
  Json.mkObj [("kind", .str p.kind.name), ("field", int p.field), ("local", int p.loc),
    ("const", int p.const), ("type", int p.type)]

def readPlace (j : Json) : Read Place := do
  return {
    global := ← get j "global" readBool
    root := ← get j "root" readInt
    proj := ← get j "proj" (readArray readProj) }

def writePlace (p : Place) : Json :=
  Json.mkObj [("global", .bool p.global), ("root", int p.root),
    ("proj", .arr (p.proj.map writeProj))]

def readValue (j : Json) : Read Value := do
  match ← get j "kind" readStr with
  | "unknown" => return .unknown
  | "bool" => return .bool (← get j "bool" readBool)
  | "int" => return .int (← get j "int" readInt)
  | "float" => return .float (← get j "bits" readStr)
  | "string" => return .string (← get j "bytes" readStr)
  | other => within "kind" (fail s!"\"{other}\" names no kind of constant")

def writeValue : Value → Json
  | .unknown => Json.mkObj [("kind", .str "unknown")]
  | .bool b => Json.mkObj [("kind", .str "bool"), ("bool", .bool b)]
  | .int i => Json.mkObj [("kind", .str "int"), ("int", int i)]
  | .float bits => Json.mkObj [("kind", .str "float"), ("bits", .str bits)]
  | .string bytes => Json.mkObj [("kind", .str "string"), ("bytes", .str bytes)]

def readOperand (j : Json) : Read Operand := do
  return {
    kind := ← get j "kind" (readName OperandKind.ofName? "kind of operand")
    type := ← get j "type" readInt
    value := ← get j "value" readValue
    place := ← get j "place" readPlace
    span := ← get j "span" readSpan }

def writeOperand (o : Operand) : Json :=
  Json.mkObj [("kind", .str o.kind.name), ("type", int o.type), ("value", writeValue o.value),
    ("place", writePlace o.place), ("span", span o.span)]

/-! ## Statements and terminators -/

def readStmt (j : Json) : Read Stmt := do
  return {
    kind := ← get j "kind" (readName StmtKind.ofName? "kind of statement")
    span := ← get j "span" readSpan
    dest := ← get j "dest" readPlace
    rv := ← get j "rv" (readName RvalueKind.ofName? "kind of rvalue")
    op := ← get j "op" (readName Op.ofName? "operator")
    atomic := ← get j "atomic" (readName AtomicOp.ofName? "atomic operation")
    a := ← get j "a" readOperand
    b := ← get j "b" readOperand
    base := ← get j "base" readPlace
    args := ← get j "args" (readArray readOperand)
    flag := ← get j "flag" readBool
    alt := ← get j "alt" readInt
    isMut := ← get j "mut" readBool
    locals := ← get j "locals" (readArray readInt)
    func := ← get j "func" readInt
    passes := ← get j "passes" (readArray (readName PassKind.ofName? "way to pass"))
    drops := ← get j "drops" readBool
    fresh := ← get j "fresh" readBool
    part := ← getOrZero j "part" }

def writeStmt (s : Stmt) : Json :=
  Json.mkObj ([("kind", .str s.kind.name), ("span", span s.span), ("dest", writePlace s.dest),
    ("rv", .str s.rv.name), ("op", .str s.op.name), ("atomic", .str s.atomic.name),
    ("a", writeOperand s.a), ("b", writeOperand s.b), ("base", writePlace s.base),
    ("args", .arr (s.args.map writeOperand)), ("flag", .bool s.flag), ("alt", int s.alt),
    ("mut", .bool s.isMut), ("locals", ints s.locals), ("func", int s.func),
    ("passes", .arr (s.passes.map fun p => .str p.name)), ("drops", .bool s.drops),
    ("fresh", .bool s.fresh)] ++
    (if s.part == 0 then [] else [("part", int s.part)]))

def readArg (j : Json) : Read Arg := do
  return {
    value := ← get j "value" readOperand
    pass := ← get j "pass" (readName PassKind.ofName? "way to pass") }

def writeArg (a : Arg) : Json :=
  Json.mkObj [("value", writeOperand a.value), ("pass", .str a.pass.name)]

def readTerm (j : Json) : Read Term := do
  return {
    kind := ← get j "kind" (readName TermKind.ofName? "kind of terminator")
    span := ← get j "span" readSpan
    a := ← get j "a" readOperand
    next := ← get j "then" readInt
    other := ← get j "else" readInt
    unwind := ← get j "unwind" readInt
    func := ← get j "func" readInt
    args := ← get j "args" (readArray readArg)
    dests := ← get j "dests" (readArray readPlace)
    panic := ← get j "panic" (readName PanicKind.ofName? "kind of panic")
    x := ← get j "x" readOperand
    y := ← get j "y" readOperand
    targets := ← get j "targets" (readArray readInt)
    op := ← get j "op" (readName Op.ofName? "operator")
    slot := ← get j "slot" readInt
    type := ← get j "type" readInt
    isMut := ← get j "mut" readBool }

def writeTerm (t : Term) : Json :=
  Json.mkObj [("kind", .str t.kind.name), ("span", span t.span), ("a", writeOperand t.a),
    ("then", int t.next), ("else", int t.other), ("unwind", int t.unwind),
    ("func", int t.func), ("args", .arr (t.args.map writeArg)),
    ("dests", .arr (t.dests.map writePlace)), ("panic", .str t.panic.name),
    ("x", writeOperand t.x), ("y", writeOperand t.y), ("targets", ints t.targets),
    ("op", .str t.op.name), ("slot", int t.slot), ("type", int t.type),
    ("mut", .bool t.isMut)]

/-! ## Functions -/

def readLocal (j : Json) : Read Local := do
  return {
    kind := ← get j "kind" (readName LocalKind.ofName? "kind of local")
    name := ← get j "name" readStr
    type := ← get j "type" readInt
    ref := ← get j "ref" readBool
    dependent := ← get j "dependent" readBool
    readOnly := ← get j "readOnly" readBool
    pinned := ← get j "pinned" readBool
    whole := ← get j "whole" readBool
    lent := ← get j "lent" readBool
    part := ← get j "part" readBool
    receiver := ← get j "receiver" readBool
    holder := ← get j "holder" (readName HolderKind.ofName? "kind of holder")
    given := ← get j "given" readStr
    drain := ← getOrFalse j "drain"
    span := ← get j "span" readSpan }

def writeLocal (l : Local) : Json :=
  Json.mkObj ([("kind", .str l.kind.name), ("name", .str l.name), ("type", int l.type),
    ("ref", .bool l.ref), ("dependent", .bool l.dependent), ("readOnly", .bool l.readOnly),
    ("pinned", .bool l.pinned), ("whole", .bool l.whole), ("lent", .bool l.lent),
    ("part", .bool l.part), ("receiver", .bool l.receiver),
    ("holder", .str l.holder.name), ("given", .str l.given),
    ("span", span l.span)] ++
    (if l.drain then [("drain", .bool true)] else []))

def readFlag (j : Json) : Read Flag := do
  return { loc := ← get j "local" readInt, place := ← get j "place" readPlace }

def writeFlag (f : Flag) : Json :=
  Json.mkObj [("local", int f.loc), ("place", writePlace f.place)]

def readBlock (j : Json) : Read Block := do
  return { stmts := ← get j "stmts" (readArray readStmt), term := ← get j "term" readTerm }

def writeBlock (b : Block) : Json :=
  Json.mkObj [("stmts", .arr (b.stmts.map writeStmt)), ("term", writeTerm b.term)]

def readFunc (j : Json) : Read Func := do
  return {
    name := ← get j "name" readStr
    pkg := ← get j "pkg" readInt
    file := ← get j "file" readInt
    span := ← get j "span" readSpan
    params := ← get j "params" (readArray readInt)
    results := ← get j "results" (readArray readInt)
    captures := ← get j "captures" readInt
    bound := ← get j "bound" readBool
    isUnsafe := ← get j "unsafe" readBool
    noPreempt := ← get j "noPreempt" readBool
    unwinds := ← get j "unwinds" readBool
    noPanic := ← get j "noPanic" readBool
    made := ← get j "made" readBool
    recovers := ← get j "recovers" readBool
    stops := ← get j "stops" readBool
    extern := ← get j "extern" readStr
    unsafeBlocks := ← get j "unsafeBlocks" (readArray readSpan)
    kept := ← get j "kept" readSpan
    locals := ← get j "locals" (readArray readLocal)
    flags := ← get j "flags" (readArray readFlag)
    blocks := ← get j "blocks" (readArray readBlock) }

def writeFunc (f : Func) : Json :=
  Json.mkObj [("name", .str f.name), ("pkg", int f.pkg), ("file", int f.file),
    ("span", span f.span), ("params", ints f.params), ("results", ints f.results),
    ("captures", int f.captures), ("bound", .bool f.bound), ("unsafe", .bool f.isUnsafe),
    ("noPreempt", .bool f.noPreempt), ("unwinds", .bool f.unwinds),
    ("noPanic", .bool f.noPanic), ("made", .bool f.made), ("recovers", .bool f.recovers),
    ("stops", .bool f.stops), ("extern", .str f.extern),
    ("unsafeBlocks", .arr (f.unsafeBlocks.map span)), ("kept", span f.kept),
    ("locals", .arr (f.locals.map writeLocal)), ("flags", .arr (f.flags.map writeFlag)),
    ("blocks", .arr (f.blocks.map writeBlock))]

/-! ## The program -/

def readPackage (j : Json) : Read Package := do
  return {
    pfx := ← get j "prefix" readStr
    name := ← get j "name" readStr
    held := ← get j "held" readBool }

def writePackage (p : Package) : Json :=
  Json.mkObj [("prefix", .str p.pfx), ("name", .str p.name), ("held", .bool p.held)]

def readImport (j : Json) : Read Import := do
  return { name := ← get j "name" readStr, pkg := ← get j "pkg" readInt }

def writeImport (i : Import) : Json :=
  Json.mkObj [("name", .str i.name), ("pkg", int i.pkg)]

def readFile (j : Json) : Read File := do
  return {
    pkg := ← get j "pkg" readInt
    name := ← get j "name" readStr
    imports := ← get j "imports" (readArray readImport) }

def writeFile (f : File) : Json :=
  Json.mkObj [("pkg", int f.pkg), ("name", .str f.name),
    ("imports", .arr (f.imports.map writeImport))]

def readGlobal (j : Json) : Read Global := do
  return {
    pkg := ← get j "pkg" readInt
    name := ← get j "name" readStr
    type := ← get j "type" readInt
    span := ← get j "span" readSpan }

def writeGlobal (g : Global) : Json :=
  Json.mkObj [("pkg", int g.pkg), ("name", .str g.name), ("type", int g.type),
    ("span", span g.span)]

/-- Reads a whole program, after checking that the JSON is MIR in the one format and the
one version the model knows. -/
def readProgram (j : Json) : Read Program := do
  let format ← get j "format" readStr
  if format != formatName then
    within "format" (fail s!"\"{format}\" is not {formatName}, the form of MIR the model reads")
  let version ← get j "version" readInt
  if version != formatVersion then
    within "version"
      (fail s!"the model reads version {formatVersion} of {formatName}, and this is version {version}")
  return {
    main := ← get j "main" readInt
    library := ← get j "library" readBool
    start := ← get j "start" (readArray readInt)
    packages := ← get j "packages" (readArray readPackage)
    files := ← get j "files" (readArray readFile)
    globals := ← get j "globals" (readArray readGlobal)
    types := ← get j "types" (readArray readTypeEntry)
    funcs := ← get j "funcs" (readArray readFunc) }

/-- Writes a whole program, the inverse of `readProgram`. -/
def writeProgram (p : Program) : Json :=
  Json.mkObj [("format", .str formatName), ("version", int formatVersion),
    ("main", int p.main), ("library", .bool p.library), ("start", ints p.start),
    ("packages", .arr (p.packages.map writePackage)), ("files", .arr (p.files.map writeFile)),
    ("globals", .arr (p.globals.map writeGlobal)),
    ("types", .arr (p.types.map writeTypeEntry)), ("funcs", .arr (p.funcs.map writeFunc))]

end CbModel.Codec
