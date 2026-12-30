/-!
# MIR, as the model reads it

The middle representation that `cb` lowers a program to (`internal/mir/mir.go` in the
compiler), field for field: every function as a control flow graph of basic blocks whose
statements read and write places. The model reads all of it, whatever part of it the proof
covers, so that a construct it does not judge is named and never misread.

Numbers are kept as `cb` writes them, as integers: an index of a local, a block, a function,
a package or a type, and `-1` where `cb` means none. A type is named everywhere by its index
in the program's table of types.
-/

namespace CbModel.Mir

/-- Where something is in the source: the offset of its first byte and of the byte after its
last, in the program's file. -/
structure Span where
  start : Int
  stop : Int
  deriving Repr, BEq, Inhabited

/-- The kinds of the predeclared types, `nocopy` and the untyped kinds included. -/
inductive BasicKind
  | invalid | bool | int | int8 | int16 | int32 | int64
  | uint | uint8 | uint16 | uint32 | uint64 | uintptr
  | float32 | float64 | string | nocopy
  | untypedBool | untypedInt | untypedRune | untypedFloat | untypedString | untypedNull
  deriving Repr, BEq, Inhabited

/-- How a function takes a parameter, or a method its receiver. -/
inductive Mode
  | byDefault | inout | sink
  deriving Repr, BEq, Inhabited

/-- What may be done with a channel through a handle of its type: `chan T` is `both`,
`chan<- T` is `sends` and `<-chan T` is `receives`. -/
inductive ChanDir
  | both | sends | receives
  deriving Repr, BEq, Inhabited

/-- One field of a struct type. -/
structure Field where
  name : String
  type : Int
  embedded : Bool
  pkg : Int
  deriving Repr, BEq, Inhabited

/-- One parameter of a function type. `whole` marks one declared `inout var`, and `reads` one
that is lent for reading only: a function of the type never calls what such a parameter
holds. -/
structure Param where
  type : Int
  mode : Mode
  whole : Bool
  reads : Bool
  deriving Repr, BEq, Inhabited

/-- One method that an interface type asks for. -/
structure IMethod where
  name : String
  sig : Int
  mode : Mode
  whole : Bool
  pkg : Int
  deriving Repr, BEq, Inhabited

/-- One method of a named type. `sig` is its function type, without the receiver. -/
structure Method where
  name : String
  mode : Mode
  whole : Bool
  isUnsafe : Bool
  sig : Int
  deriving Repr, BEq, Inhabited

/-- One member of a closed enum, with its value as 64 bits. -/
structure EnumMember where
  name : String
  value : Int
  deriving Repr, BEq, Inhabited

/-- One thing that a clause names: a parameter, counted as `Borrowing.source` counts it, and
the fields that lead from there to what is lent, which are none for the whole of it. `self` is
set where the parameter holds what borrows, and the clause names the variable that has it.
`only` names the results that borrow from it, counted from `0`, and is empty where every
result that borrows does. -/
structure ClauseSource where
  param : Int
  self : Bool
  path : Array Int
  only : Array Int
  deriving Repr, BEq, Inhabited

/-- What a clause says that names several things or a field, or that stands on several
results: each source, and for each result how it borrows. `4` is in that sum where the result
is a place that the caller is lent, and not a value of its own. -/
structure Clause where
  sources : Array ClauseSource
  lends : Array Int
  deriving Repr, BEq, Inhabited

/-- What the result of a function type borrows. `source` says from what: `0` is nothing, `1`
the receiver of the method, and `i + 2` parameter `i`. `lends` says how a result borrows that
is no function value. It is a sum: `1` is in it where the result is written as a type
parameter, and stands for a place of the caller whatever the type argument is, and `2` where
the result is written as an optional, and holds a borrow or nothing. -/
structure Borrowing where
  source : Int
  lends : Int
  clause : Option Clause
  deriving Repr, BEq, Inhabited

/-- One entry of the table of types, by its structure. A function type is `mutating` where it
is written `mutating func`. A `borrow` is a borrow of a value that something else owns: what
a function with a `from` clause returns when it lends its caller a place. It is written
through where `writes` is set, and it is a window, the bits of a slice, where `bits` is set,
and otherwise the address of the place. A `shared` is one owner of a value that any number of
owners read, and a `chan` is one handle of a channel, which any number of handles lead to. -/
inductive TypeEntry
  | basic (kind : BasicKind)
  | array (elem : Int) (len : Int)
  | slice (elem : Int)
  | map (key : Int) (value : Int)
  | struct (cell : Bool) (fields : Array Field)
  | named (name : String) (pkg : Int) (underlying : Int) (ofC : Int) (methods : Array Method)
  | tuple (elems : Array Int)
  | func (params : Array Param) (variadic : Bool) (results : Int) (mutating : Bool)
      (borrows : Borrowing)
  | optional (elem : Int)
  | result (value : Int) (err : Int)
  | interface (methods : Array IMethod) (members : Array Int)
  | pointer (elem : Int)
  | raw (elem : Int)
  | enum (base : Int) (members : Array EnumMember)
  | borrow (elem : Int) (writes : Bool) (bits : Bool)
  | shared (elem : Int)
  | chan (elem : Int) (dir : ChanDir)
  deriving Repr, BEq, Inhabited

/-- What a local of a function is. -/
inductive LocalKind
  | param | result | var | temp
  deriving Repr, BEq, Inhabited

/-- How a projection goes from a value to a part of it. The step `lent` goes from a borrow to
the place that is borrowed, which something else owns, and the step `shared` from one owner of
a shared value to the value. -/
inductive ProjKind
  | field | index | payload | concrete | deref | lent | shared
  deriving Repr, BEq, Inhabited

/-- One step from a value to a part of it. `loc` is the local that holds the index of an
`index` step; where it is negative, the index is the constant `const`. -/
structure Proj where
  kind : ProjKind
  field : Int
  loc : Int
  const : Int
  type : Int
  deriving Repr, BEq, Inhabited

/-- A local or a package variable, or a part of one. -/
structure Place where
  global : Bool
  root : Int
  proj : Array Proj
  deriving Repr, BEq, Inhabited

/-- A constant. A float is the bits of its float64, and a string its bytes, both in
hexadecimal, as `cb` writes them. -/
inductive Value
  | unknown
  | bool (b : Bool)
  | int (i : Int)
  | float (bits : String)
  | string (bytes : String)
  deriving Repr, BEq, Inhabited

/-- How an operand gets its value. -/
inductive OperandKind
  | none | const | copy | zero | move
  deriving Repr, BEq, Inhabited

/-- A value a statement or a terminator uses. -/
structure Operand where
  kind : OperandKind
  type : Int
  value : Value
  place : Place
  span : Span
  deriving Repr, BEq, Inhabited

/-- How an argument reaches the function that is called. -/
inductive PassKind
  | copy | move | lend | inout | ref
  deriving Repr, BEq, Inhabited

/-- What a statement does. The statement `held` computes nothing: it says that the local
`dest`, which the call before it filled, holds borrows of parts of the place `base`. -/
inductive StmtKind
  | assign | print | delete | clear | borrow | «end» | drop | swap | held
  deriving Repr, BEq, Inhabited

/-- How the value of an assignment is computed. -/
inductive RvalueKind
  | use | unary | binary | convert | len | cap | makeSlice | makeMap | window | grow
  | append | copy | mapEntry | mapEnd | mapNext | mapKey | mapValue | mapLookup | mapTake | pop
  | build | tag | interface | «as» | decode | new | share | replace | clone | closure | defer
  | runDefers | addr | data | offset | pointee | read | rawSlice | atomic | extern | errno
  | member | makeChan | send | receive | close | select | sent | received
  deriving Repr, BEq, Inhabited

/-- An operator of a unary or binary rvalue, or of a comparison. -/
inductive Op
  | none | neg | not | compl | add | sub | mul | div | rem | and | or | xor | andNot
  | shl | shr | eq | ne | lt | le | gt | ge | min | max
  deriving Repr, BEq, Inhabited

/-- An atomic operation. -/
inductive AtomicOp
  | none | load | store | swap | compareAndSwap | add | and | or
  deriving Repr, BEq, Inhabited

/-- One statement, with every field `cb` gives it, whatever its kind. `part` is set for a
statement `held` about one of several values that `dest` has together: the place of the value
among them, from `1`. It is `0` everywhere else. -/
structure Stmt where
  kind : StmtKind
  span : Span
  dest : Place
  rv : RvalueKind
  op : Op
  atomic : AtomicOp
  a : Operand
  b : Operand
  base : Place
  args : Array Operand
  flag : Bool
  alt : Int
  isMut : Bool
  locals : Array Int
  func : Int
  passes : Array PassKind
  drops : Bool
  fresh : Bool
  part : Int
  deriving Repr, BEq, Inhabited

/-- Which check of an assertion failed. `deferred` follows the running of the deferred calls,
`injected` is the panic a build for tests puts at the start of every function, and `held`
needs a holder to hold a value. The last three are those of channels: the room of a new one,
a send and a `close`. -/
inductive PanicKind
  | none | index | sliceHigh | sliceLow | divide | shift | makeLen | makeCap | hash
  | deferred | injected | held | makeChan | send | close
  deriving Repr, BEq, Inhabited

/-- How a block ends. -/
inductive TermKind
  | none | goto | branch | «return» | call | assert | panic | unreachable | switch
  | callMethod | is | compare | find | resume | callValue | trap
  deriving Repr, BEq, Inhabited

/-- One argument of a call, and how it is passed. -/
structure Arg where
  value : Operand
  pass : PassKind
  deriving Repr, BEq, Inhabited

/-- The terminator of a block, with every field `cb` gives it. `next` and `other` are the
blocks `cb` calls `then` and `else`; `unwind` is `0` where a panic leaves the function. -/
structure Term where
  kind : TermKind
  span : Span
  a : Operand
  next : Int
  other : Int
  unwind : Int
  func : Int
  args : Array Arg
  dests : Array Place
  panic : PanicKind
  x : Operand
  y : Operand
  targets : Array Int
  op : Op
  slot : Int
  type : Int
  isMut : Bool
  deriving Repr, BEq, Inhabited

/-- Whether a local is a holder: the optional that a function hands its deferred literals in
the place of a result whose type has no zero value. `open` may hold nothing, `returned` holds
a value wherever the function returns, `full` whenever the deferred call runs. -/
inductive HolderKind
  | none | «open» | returned | full
  deriving Repr, BEq, Inhabited

/-- A local of a function, with the marks lowering gives it. `drain` is set on the temporary in
which a loop owns what it goes through, a slice, an array or a map whose elements it gives
away: a `pop` with `flag` takes the first one that is left out of it on each turn, and what is
left when the loop ends is freed with it. Nothing else names such a local. -/
structure Local where
  kind : LocalKind
  name : String
  type : Int
  ref : Bool
  dependent : Bool
  readOnly : Bool
  pinned : Bool
  whole : Bool
  lent : Bool
  part : Bool
  receiver : Bool
  holder : HolderKind
  given : String
  drain : Bool
  span : Span
  deriving Repr, BEq, Inhabited

/-- A drop flag, which drop elaboration adds: the local `loc` says whether `place` holds a
value. -/
structure Flag where
  loc : Int
  place : Place
  deriving Repr, BEq, Inhabited

/-- A basic block: statements that run in order, then one terminator. -/
structure Block where
  stmts : Array Stmt
  term : Term
  deriving Repr, BEq, Inhabited

/-- One function. Block 0 is its entry. `unwinds` marks a function of C out of which a panic
comes, `noPanic` one that promises none does, `made` one the compiler made, `recovers` one
that calls `recover` and `stops` one that can stop a panic. -/
structure Func where
  name : String
  pkg : Int
  file : Int
  span : Span
  params : Array Int
  results : Array Int
  captures : Int
  bound : Bool
  isUnsafe : Bool
  noPreempt : Bool
  unwinds : Bool
  noPanic : Bool
  made : Bool
  recovers : Bool
  stops : Bool
  extern : String
  unsafeBlocks : Array Span
  kept : Span
  locals : Array Local
  flags : Array Flag
  blocks : Array Block
  deriving Repr, BEq, Inhabited

/-- One package of the program. `held` marks the package `runtime`, which cb compiles with
every program. -/
structure Package where
  pfx : String
  name : String
  held : Bool
  deriving Repr, BEq, Inhabited

/-- One import of a file. -/
structure Import where
  name : String
  pkg : Int
  deriving Repr, BEq, Inhabited

/-- One source file of the program. -/
structure File where
  pkg : Int
  name : String
  imports : Array Import
  deriving Repr, BEq, Inhabited

/-- A package variable. -/
structure Global where
  pkg : Int
  name : String
  type : Int
  span : Span
  deriving Repr, BEq, Inhabited

/-- A whole program in MIR. -/
structure Program where
  main : Int
  library : Bool
  start : Array Int
  packages : Array Package
  files : Array File
  globals : Array Global
  types : Array TypeEntry
  funcs : Array Func
  deriving Repr, BEq, Inhabited

end CbModel.Mir
