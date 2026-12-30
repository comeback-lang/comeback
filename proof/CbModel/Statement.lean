import CbModel.Mir

/-!
# The statement: what the proof promises

This file is the part of the model that has to be read and trusted (decision 5 of
`plans/proof-01.md`). It holds four things, each written from the specification:

* which types are copy types and which are move types (Memory model, Copy types and move
  types);
* the machine: what running the MIR of one function does to its places and its loans
  (Memory model, Ownership and moves; Places and borrows);
* what counts as an error of the machine;
* `Sound`, the theorem the proof establishes for the checker: no run of the machine on a
  function the checker accepts ever meets an error.

The checker itself, the reader of the JSON form and the proofs live in other files and need
no reading: Lean's kernel checks that the proofs prove `Sound` as it is written here. A
checker that refuses too much also satisfies `Sound`; the oracle, which compares the
checker's verdicts with those of `cb`, shows that (decision 11).

## The machine, in short

The machine runs the MIR that lowering gives the ownership checker, before drop
elaboration. It does not compute values: a branch goes either way, a switch to any of its
targets, a call returns or unwinds, so the runs of the machine cover every path of the
function, and some that no real run takes. An index is not computed either: two elements of
one slice are taken to be the same element. The specification tells two parts apart where the
brackets show that they share nothing (Places and borrows); the machine does not, so a
function that needs that rule is outside of the model.

It keeps two things.

* **Which places hold no value.** A local starts without a value, except a parameter. A
  move takes the value out of a place; a write puts one in; the end of a local's scope
  takes it away. Reading, moving, borrowing or changing in place a place that holds no
  value, or a part of one, is an error.
* **The loans.** A local that borrows (a borrow made with `&`, a window, a parameter lent
  by the caller, a local that stands for a map entry) holds one loan of a place. A write,
  a move or the end of a place makes every loan of a place that overlaps it stale, except
  the loan the write goes through and the loans that one was made from (Places and borrows,
  Chaining). A loan made to hold the slice of a `range` loop is made stale only by what
  changes the slice itself, not by a write to its elements; an entry put into a map, or
  taken out, changes its entries and not the map, so a `range` over a map may do so
  (Places and borrows, Maps). Using a stale loan is an error.

A read never makes a loan stale. The aliasing rule asks more: while a place is borrowed for
writing, nothing else may even read it (Memory model, Aliasing rule). Reading it does not
break memory, so the machine does not count it; the checker keeps the rule all the same,
since `cb` does, and the oracle holds the two to it (decision 11).

A value of a move type has one owner. A move leaves its place empty, so a value is never
owned twice, unless a copy makes a second owner, and that is an error of its own. Every
owner frees what it still holds where it dies: so a value is freed once, by its one owner,
which is how part 1 meets the promise that nothing is freed twice (decision 1).

## Calls

A call is taken by its signature, not by its body (decision 2). Its arguments are read
where they stand. A `sink` argument is moved into the call, and a copy argument is a copy
the call owns. What the call is lent, for reading or, `inout`, for writing, is lent by
loans made at the call; the call may write each place it is lent for writing, through its
own loan, and reads every place it is lent, so a place lent for reading that overlaps one
lent for writing is a use of a stale loan. A slice lent to a parameter declared `inout`
without `var` has its elements written, and not the slice itself; the program, which the
machine is given with the function, says how each function declares its parameters. What a
function literal captured is declared in no mode, and MIR does not say whether the literal
gives it another value. So where a literal is called where it is written, each place that
the call is lent for writing for what the literal captured is taken to be written whole, a
slice too (Decision log, 2026-12-22). The call then returns, with fresh values in its
results, or unwinds.

A function value is lent like any other value, with one rule of its own (Escape hatches, The
two function types). A call through a `mutating func` is a write of the place that holds it,
and lending the value to a parameter counts as calling it. So a place whose type is a
`mutating func`, or an optional of one, that a call is lent in the default mode is changed
by the call, through the loan made for it: every other loan of what overlaps it is made
stale, those of the same call included, which is how one such function is never lent twice
to one call. The type of the place decides, not the type the value is read as: a place of a
type that promises, `func`, is read. That such a place never holds a function which changes
what it captured is trusted here, and not checked: a place of type `func` may be lent with
`&` to a parameter of a `mutating func` type that is declared `inout` without `var`, which
"never puts another function value in its place" (Places and borrows, Slices), a rule that
every program is held to before there is MIR (E0806) and that the machine holds no function
to. A parameter that MIR marks as only read by the called function is the exception,
whatever earns it the mark, as the receiver of a method of a function type does, and a
parameter of the type of a type parameter: what it is lent is read. What is lent with `&` is
lent for writing whatever its type, and the call writes it through its own loan, as it does
any other place.

The same contract binds the function the machine runs: it writes nothing it was lent for
reading, gives no slice it was lent without `var` another value, never leaves a place it
was lent empty, and returns with a value in every result and in what every `inout`
parameter stands for. It lends a `mutating func` to be called only through a place it may
write, or through a parameter in the default mode whose own type is a `mutating func` or an
optional of one and which MIR does not mark as only read. To such a parameter a call site
lends what a place of a `mutating func` type holds to be called, and what a place of a type
that promises holds to be read, under the trust named above. Only the lend is checked: a
call through a function value is no step of the machine, and a function that makes one is
outside its scope.
-/

namespace CbModel
open CbModel.Mir

/-! ## Copy types and move types -/

/-- The entry of a type in the program's table, if the index names one. -/
def typeAt (types : Array TypeEntry) (t : Int) : Option TypeEntry :=
  if t < 0 then none else types[t.toNat]?

/-- Whether a type declares a cleanup method (Memory model, Cleanup methods). -/
def hasCleanup (types : Array TypeEntry) (t : Int) : Bool :=
  match typeAt types t with
  | some (.named _ _ _ _ methods) => methods.any (·.name == "cleanup")
  | _ => false

/-- Whether a type is a move type, looking at most `depth` types deep.

Memory model, Copy types and move types: integers, floats, booleans and `string` are copy
types, and so are arrays, structs, optionals, results and unions built only from copy
types. Slices, maps, owning pointers, owned interface values and values of function type
are move types, and so is a struct or array that contains one, a struct with a field of
type `nocopy`, and a type with a cleanup method. A closed enum is a number and a copy type
(Enums), and a raw pointer is copied as an assignment copies it (Escape hatches). So is a
shared value, whatever it leads to: the copy is one more owner. So is a channel, whatever it
carries: the copy is one more handle.

A type the table does not have, the invalid type, and a type nested deeper than the table
is long are taken to be move types: whatever is unclear is held to the stricter rule. So is a
borrow, though no function in scope has a value with one in it (`holdsBorrow`). -/
def isMoveWithin : Nat → Array TypeEntry → Int → Bool
  | 0, _, _ => true
  | depth + 1, types, t =>
    match typeAt types t with
    | none => true
    | some (.basic kind) => kind == .nocopy || kind == .invalid
    | some (.array elem _) => isMoveWithin depth types elem
    | some (.slice _) => true
    | some (.map _ _) => true
    | some (.pointer _) => true
    | some (.func _ _ _ _ _) => true
    | some (.raw _) => false
    | some (.enum _ _) => false
    | some (.borrow _ _ _) => true
    | some (.shared _) => false
    | some (.chan _ _) => false
    | some (.struct _ fields) => fields.any fun fd => isMoveWithin depth types fd.type
    | some (.tuple elems) => elems.any (isMoveWithin depth types)
    | some (.optional elem) => isMoveWithin depth types elem
    | some (.result value err) => isMoveWithin depth types value || isMoveWithin depth types err
    | some (.interface _ members) => members.isEmpty || members.any (isMoveWithin depth types)
    | some (.named _ _ underlying _ methods) =>
      methods.any (·.name == "cleanup") || isMoveWithin depth types underlying

/-- Whether a type is a move type. No type of a program holds itself but through a slice, a
map or a pointer, which are move types without looking further, so a depth of the size of
the table reaches every type that matters. -/
def isMove (types : Array TypeEntry) (t : Int) : Bool :=
  isMoveWithin (types.size + 1) types t

/-- Whether a value of a type is a borrow or has one in it, looking at most `depth` types
deep. A borrow is what a function with a `from` clause returns when it lends its caller a
place, as it is or in an optional or a result. It "exists only as a parameter, a receiver, or
a local" (Memory model, References are second class), so what a slice, a map or a pointer
keeps elsewhere is not looked at. A type nested deeper than the table is long is taken to
have one. -/
def holdsBorrowWithin : Nat → Array TypeEntry → Int → Bool
  | 0, _, _ => true
  | depth + 1, types, t =>
    match typeAt types t with
    | some (.borrow _ _ _) => true
    | some (.array elem _) => holdsBorrowWithin depth types elem
    | some (.struct _ fields) => fields.any fun fd => holdsBorrowWithin depth types fd.type
    | some (.tuple elems) => elems.any (holdsBorrowWithin depth types)
    | some (.optional elem) => holdsBorrowWithin depth types elem
    | some (.result value err) => holdsBorrowWithin depth types value || holdsBorrowWithin depth types err
    | some (.interface _ members) => members.any (holdsBorrowWithin depth types)
    | some (.named _ _ underlying _ _) => holdsBorrowWithin depth types underlying
    | _ => false

/-- Whether a value of a type is a borrow or has one in it. The depth is that of `isMove`. -/
def holdsBorrow (types : Array TypeEntry) (t : Int) : Bool :=
  holdsBorrowWithin (types.size + 1) types t

/-- The type a named type is made of, and any other type itself. -/
def underlyingOf (types : Array TypeEntry) (t : Int) : Int :=
  match typeAt types t with
  | some (.named _ _ underlying _ _) => underlying
  | _ => t

/-- The type a step of a place leads to from a value of type `t`, and `-1`, which names no
type, where the step does not apply. -/
def stepType (types : Array TypeEntry) (t : Int) (p : Proj) : Int :=
  match p.kind, typeAt types (underlyingOf types t) with
  | .field, some (.struct _ fields) =>
    if p.field < 0 then -1 else (fields[p.field.toNat]?.map (·.type)).getD (-1)
  | .field, some (.tuple elems) => if p.field < 0 then -1 else elems[p.field.toNat]?.getD (-1)
  | .index, some (.array elem _) => elem
  | .index, some (.slice elem) => elem
  | .deref, some (.pointer elem) => elem
  | .shared, some (.shared elem) => elem
  | .payload, some (.optional elem) => if p.field == 1 then elem else -1
  | .payload, some (.result value err) => if p.field == 1 then value else err
  | .payload, some (.interface _ members) =>
    if p.field < 0 then -1 else members[p.field.toNat]?.getD (-1)
  | _, _ => -1

/-- The types along a place: of the local it starts at, then after each of its steps. -/
def typesAlong (prog : Program) (f : Func) (p : Place) : List Int :=
  let root := if p.root < 0 then -1 else ((f.locals[p.root.toNat]?).map (·.type)).getD (-1)
  p.proj.toList.foldl (fun acc step => acc ++ [stepType prog.types (acc.getLast?.getD root) step]) [root]

/-- The type of what a place holds. -/
def placeType (prog : Program) (f : Func) (p : Place) : Int :=
  (typesAlong prog f p).getLast?.getD (-1)

/-- The type of the elements of a slice or an array, or of the values of a map, or `none`
for a string, whose bytes are copied. -/
def elemType (types : Array TypeEntry) (t : Int) : Option Int :=
  match typeAt types (underlyingOf types t) with
  | some (.slice elem) => some elem
  | some (.array elem _) => some elem
  | some (.map _ value) => some value
  | _ => none

/-- The type of the keys of a map, or `-1`. -/
def keyType (types : Array TypeEntry) (t : Int) : Int :=
  match typeAt types (underlyingOf types t) with
  | some (.map key _) => key
  | _ => -1

/-- Whether two types are of one kind once their names are taken off: both slices, both
maps, both strings, and so on. A conversion between two such types gives the value another
name and keeps its storage; a conversion between two kinds, as from a string to a slice of
bytes, makes a new value (Places and borrows, Slices). -/
def sameKind (types : Array TypeEntry) (a b : Int) : Bool :=
  match typeAt types (underlyingOf types a), typeAt types (underlyingOf types b) with
  | some (.basic x), some (.basic y) => x == y
  | some (.array _ _), some (.array _ _) => true
  | some (.slice _), some (.slice _) => true
  | some (.map _ _), some (.map _ _) => true
  | some (.struct _ _), some (.struct _ _) => true
  | some (.tuple _), some (.tuple _) => true
  | some (.func _ _ _ _ _), some (.func _ _ _ _ _) => true
  | some (.optional _), some (.optional _) => true
  | some (.result _ _), some (.result _ _) => true
  | some (.interface _ _), some (.interface _ _) => true
  | some (.pointer _), some (.pointer _) => true
  | some (.raw _), some (.raw _) => true
  | some (.shared _), some (.shared _) => true
  | some (.chan _ _), some (.chan _ _) => true
  | some (.enum _ _), some (.enum _ _) => true
  | _, _ => false

/-- Whether a type is `string`, or a type made of it. -/
def isString (types : Array TypeEntry) (t : Int) : Bool :=
  match typeAt types (underlyingOf types t) with
  | some (.basic .string) => true
  | _ => false

/-- Whether a type is a `mutating func` type, or a type made of one. -/
def isMutating (types : Array TypeEntry) (t : Int) : Bool :=
  match typeAt types (underlyingOf types t) with
  | some (.func _ _ _ mutating _) => mutating
  | _ => false

/-- Whether a type is a `mutating func` type or an optional of one: the types whose values
a call is lent in order to call the function, which may change what it captured (Escape
hatches, The two function types). -/
def holdsMutating (types : Array TypeEntry) (t : Int) : Bool :=
  isMutating types t ||
    match typeAt types (underlyingOf types t) with
    | some (.optional elem) => isMutating types elem
    | _ => false

/-! ## Where values live -/

/-- One step from a value to a part of it. An index is not computed: every element of a
slice or an array, every entry of a map and every byte of a string is the step `elem`. -/
inductive Step
  | field (n : Int)
  | payload
  | elem
  | deref
  deriving Repr, BEq, DecidableEq, Inhabited

/-- Two steps from one value that reach parts with no storage in common: two different
fields of a struct (Places and borrows, Liveness and freezing). Every other pair may share
storage. -/
def Step.apart : Step → Step → Bool
  | .field a, .field b => a != b
  | _, _ => false

/-- Two steps from one value that reach the same part. -/
def Step.same : Step → Step → Bool
  | .field a, .field b => a == b
  | .payload, .payload => true
  | .elem, .elem => true
  | .deref, .deref => true
  | _, _ => false

/-- Where a value lives: the storage of a local, then steps into it. The storage of a
parameter that is lent by the caller, and of a local that borrows nothing, is that local's
own root. -/
structure Path where
  root : Nat
  steps : List Step
  deriving Repr, BEq, DecidableEq, Inhabited

/-- Whether two lists of steps from one root may share storage. -/
def overlapSteps : List Step → List Step → Bool
  | a :: as, b :: bs => !a.apart b && overlapSteps as bs
  | _, _ => true

/-- Whether the first list of steps reaches the part the second one does, or a part that
holds it. -/
def coverSteps : List Step → List Step → Bool
  | [], _ => true
  | a :: as, b :: bs => a.same b && coverSteps as bs
  | _ :: _, [] => false

/-- Whether two paths may share storage. -/
def Path.overlaps (p q : Path) : Bool :=
  p.root == q.root && overlapSteps p.steps q.steps

/-- Whether the path `p` is `q` or holds it. -/
def Path.covers (p q : Path) : Bool :=
  p.root == q.root && coverSteps p.steps q.steps

/-- A loan: the local `holder` borrows the place `path`. A loan made for the length of a
call has no holder. `through` names the loans it was made through, the newest first: a loan
made from a place that is reached through another loan is made through that one and
everything that one was made through (Places and borrows, Chaining). A `hold` is the loan
of a `range` loop that copies its elements (Places and borrows, Slices). -/
structure Loan where
  id : Nat
  holder : Option Nat
  path : Path
  hold : Bool
  through : List Nat
  stale : Bool
  deriving Repr, BEq, Inhabited

/-- A new loan of what a target reaches, made through the loan the target is reached
through. -/
def Loan.make (id : Nat) (holder : Option Nat) (path : Path) (hold : Bool)
    (through : List Nat) : Loan :=
  { id := id, holder := holder, path := path, hold := hold, through := through, stale := false }

/-- The state of the machine: where it is, which places hold no value, and the loans. -/
structure State where
  block : Nat
  index : Nat
  empty : List Path
  loans : List Loan
  nextLoan : Nat
  deriving Repr, BEq, Inhabited

/-! ## Errors -/

/-- What the machine counts as an error. The first five are what the theorem rules out
(decision 1); `outside` and `malformed` are refused so that the checker must refuse them
too, and the theorem cannot hold by leaving something out. -/
inductive Error
  /-- A place that holds no value, or a part of one, is read, moved, borrowed or changed in
  place, or a part of a value that is not there is written: a value that was moved out,
  never given, or whose scope ended (Memory model, Ownership and moves; Zero values and
  initialization). A local that borrows is used before it holds a loan. -/
  | noValue
  /-- A loan is used after a write, a move or the end of what it borrows made it stale
  (Memory model, Aliasing rule; Places and borrows, Liveness and freezing). -/
  | staleLoan
  /-- A value of a move type is copied to a second owner: stored, returned or given away
  while it stays where it was, or a borrow is stored where an owner belongs (Memory
  model, Copy types and move types; Places and borrows, What a place yields). -/
  | copiedMove
  /-- A value is moved out of a place that must keep one: an element, an entry, a place
  reached through a loan, or a part of a value whose type has a cleanup method (Places
  and borrows, What a place yields; Memory model, Ownership and moves and Cleanup
  methods). -/
  | leftEmpty
  /-- The function writes what its caller lent it for reading, or gives a slice it was lent
  for writing without `var` another value as a whole (Memory model, Parameter modes; Places
  and borrows, Slices), or lends to be called a `mutating func` that it reaches through what
  it was lent for reading (Escape hatches, The two function types): the contract of a call
  seen from the callee (decision 2). -/
  | writesLent
  /-- At a return, a result or what an `inout` parameter stands for holds no value. -/
  | emptyAtReturn
  /-- `swap` is given a place and a part of it. Two places it exchanges must be one place
  or apart; two that are written alike and differ only in their indices are (Places and
  borrows, `swap` on parts of two elements). -/
  | overlap
  /-- The function uses something part 1 leaves out (decision 3). -/
  | outside (what : String)
  /-- The MIR names a local, a block or a step that it does not have. -/
  | malformed (what : String)
  deriving Repr, BEq, Inhabited

/-- What a step of the machine can lead to: another state, the end of the run, or an
error. -/
inductive Next
  | go (s : State)
  | stop
  | fail (e : Error)
  deriving Repr, BEq, Inhabited

/-- An action of the machine on its state, which an error stops. -/
abbrev M := StateT State (Except Error)

/-! ## Places -/

/-- A local of the function. -/
def localAt (f : Func) (r : Int) : M Local :=
  if r < 0 then throw (.malformed "a local that does not exist") else
  match f.locals[r.toNat]? with
  | some l => pure l
  | none => throw (.malformed "a local that does not exist")

/-- Whether a local borrows rather than owns: it stands for a place (`ref`), or holds the
bits of a value another binding owns (`dependent`). -/
def borrows (l : Local) : Bool := l.ref || l.dependent

/-- Whether the function may write what a path reaches, as far as its caller lent it
(Memory model, Parameter modes; Places and borrows, Slices): nothing of a parameter of a move
type in the default mode, which is lent for reading, and of a slice lent for writing without
`var` its elements, never the slice itself. -/
def mayWrite (prog : Program) (f : Func) (p : Path) : Bool :=
  match f.locals[p.root]? with
  | none => true
  | some l =>
    if l.kind != .param then true
    else if l.dependent && !l.ref then false
    else if l.ref && !l.whole && p.steps.isEmpty then
      match typeAt prog.types (underlyingOf prog.types l.type) with
      | some (.slice _) => false
      | _ => true
    else true

/-- Whether a local is a parameter through which the function may call: a parameter in the
default mode whose type is a `mutating func` or an optional of one, which the call site lends
to be called (Escape hatches, The two function types: "Such a parameter is lent to the call
for writing by the call site", and "The rule on parameters reaches through one optional").
Not one that MIR marks as only read (`readOnly`), whatever earns it the mark. Among those
that carry it are the receiver of a method of a function type, which "is lent for reading
and is not called through", and a parameter of the type of a type parameter, since "lending
a value of a type parameter is no call" (Decision log, 2026-12-17, decision 29). The machine
goes by the mark, and by no list of the parameters that have it. -/
def calledParam (prog : Program) (l : Local) : Bool :=
  l.kind == .param && l.dependent && !l.ref && !l.readOnly && holdsMutating prog.types l.type

/-- Whether the function may lend to be called a `mutating func` that a path reaches, which
counts as calling it and so is a write of the place that holds it (Escape hatches, The two
function types): wherever it may write, and through a parameter that it was lent to call
(`calledParam`), of which the function is the only part. Not through any other place that it
was lent for reading, as a field of a parameter in the default mode is (Escape hatches,
Decisions of 2026-12-11: "A function value in a place that can only be read cannot" be
called). Only a lend asks this: a call through a function value is no step of the machine
(see Calls, in the header). -/
def mayCall (prog : Program) (f : Func) (p : Path) : Bool :=
  mayWrite prog f p || (f.locals[p.root]?).any (calledParam prog)

/-- The loan a local holds, which must be there and must not be stale. -/
def loanOf (d : Nat) : M Loan := do
  match (← get).loans.find? (·.holder == some d) with
  | none => throw .noValue
  | some loan => if loan.stale then throw .staleLoan else pure loan

/-- Where a place leads, and the loan it is reached through, if it starts at a local that
borrows. -/
structure Target where
  path : Path
  via : Option Loan
  deriving Repr, Inhabited

/-- The loans a write through a target leaves as they are: the loan it goes through and
the loans that one was made through. -/
def Target.spared (t : Target) : List Nat :=
  match t.via with
  | some loan => loan.id :: loan.through
  | none => []

/-- The part of a target that its elements, or its entries, are. -/
def Target.elem (t : Target) : Target :=
  { t with path := { t.path with steps := t.path.steps ++ [.elem] } }

/-- The step a projection of MIR takes. What an interface value holds is left out. -/
def toStep (p : Proj) : M Step :=
  match p.kind with
  | .field => pure (.field p.field)
  | .index => pure .elem
  | .payload => pure .payload
  | .deref => pure .deref
  | .concrete => throw (.outside "what an interface value holds")
  | .lent => throw (.outside "a place that a call lends")
  | .shared => throw (.outside "what a shared value leads to")

/-- Where a place leads. A place that starts at a local that borrows is reached through the
loan of that local, which is a use of the loan. -/
def resolve (f : Func) (p : Place) : M Target := do
  if p.global then throw (.outside "a package variable")
  let steps ← p.proj.toList.mapM toStep
  let l ← localAt f p.root
  if borrows l then
    let loan ← loanOf p.root.toNat
    pure { path := { loan.path with steps := loan.path.steps ++ steps }, via := some loan }
  else
    pure { path := { root := p.root.toNat, steps }, via := none }

/-- The place must hold a value, all of it. -/
def mustHold (t : Target) : M Unit := do
  if (← get).empty.any (·.overlaps t.path) then throw .noValue

/-- A write, a move or a change of what a target reaches makes the loans of what overlaps
it stale. A hold is made stale only by a change of what it holds or of what holds it. -/
def makeStale (t : Target) : M Unit :=
  modify fun s => { s with loans := s.loans.map fun loan =>
    if !loan.stale && !t.spared.contains loan.id && loan.path.overlaps t.path &&
        (!loan.hold || t.path.steps.length ≤ loan.path.steps.length)
    then { loan with stale := true } else loan }

/-- A new value is stored in a place. What it held is freed; every loan of what overlaps it
is made stale; it and every part of it hold a value afterwards. A part is written only into
a value that is there: a field of a variable that was moved as a whole is not (Memory model,
Ownership and moves: a moved variable may be assigned again, as a whole). -/
def write (prog : Program) (f : Func) (t : Target) : M Unit := do
  if !mayWrite prog f t.path then throw .writesLent
  if (← get).empty.any fun e => e.covers t.path && e.steps.length < t.path.steps.length then
    throw .noValue
  makeStale t
  modify fun s => { s with empty := s.empty.filter fun e => !t.path.covers e }

/-- A place that holds a value is changed in place: grown, cut short, given another value
by `replace` or `swap`, or given or rid of an entry. -/
def change (prog : Program) (f : Func) (t : Target) : M Unit := do
  mustHold t
  write prog f t

/-- The value of a place is moved out of it, which leaves the place empty. Only a whole
local, or a part of one reached through fields, alternatives and owning pointers, may be
left empty, and not a part of a value whose type has a cleanup method. -/
def move (prog : Program) (f : Func) (p : Place) : M Unit := do
  let t ← resolve f p
  mustHold t
  if t.via.isSome || t.path.steps.contains .elem then throw .leftEmpty
  if ((typesAlong prog f p).dropLast.any (hasCleanup prog.types)) then throw .leftEmpty
  makeStale t
  modify fun s => { s with empty := t.path :: s.empty.filter fun e => !t.path.covers e }

/-- An operand is used: a place is read where it is, or moved out of. -/
def use (prog : Program) (f : Func) (o : Operand) : M Unit :=
  match o.kind with
  | .copy => do mustHold (← resolve f o.place)
  | .move => move prog f o.place
  | _ => pure ()

/-- An operand becomes a value that something else owns: as `use`, and a copy of a value of
a move type is an error. -/
def give (prog : Program) (f : Func) (o : Operand) : M Unit :=
  if o.kind == .copy && isMove prog.types o.type then throw .copiedMove else use prog f o

/-- The local `d` borrows what a target reaches, through the loan the target is reached
through. A loan it held before is let go. -/
def bind (d : Nat) (t : Target) (hold : Bool) : M Unit :=
  modify fun s =>
    { s with
      loans := s.loans.filter (·.holder != some d) ++
        [Loan.make s.nextLoan (some d) t.path hold t.spared]
      nextLoan := s.nextLoan + 1 }

/-- The scope of a local ends. An owner frees what it still holds, every loan of it is
made stale, and it holds no value afterwards. A local that borrows lets its loan go; what
was borrowed through it stays borrowed (Places and borrows, Chaining). -/
def endLocal (f : Func) (x : Int) : M Unit := do
  let l ← localAt f x
  if borrows l then
    modify fun s => { s with loans := s.loans.filter (·.holder != some x.toNat) }
  else
    modify fun s =>
      { s with
        loans := s.loans.map fun loan =>
          if loan.path.root == x.toNat then { loan with stale := true } else loan
        empty := { root := x.toNat, steps := [] } :: s.empty.filter (·.root != x.toNat) }

/-! ## Statements -/

/-- What an rvalue makes, for its destination. -/
inductive Made
  /-- A value the destination owns. -/
  | value
  /-- Bits that borrow what a target reaches: a window, or a copy of a value of a move
  type, which only a local that borrows may hold. -/
  | borrow (t : Target) (hold : Bool)
  /-- The destination, a local that stands for a place, is to stand for this one. -/
  | stands (t : Target)
  /-- Nothing: the destination was changed in place. -/
  | changed

/-- What an rvalue does to the places it reads, and what it makes. -/
def rvalue (prog : Program) (f : Func) (s : Stmt) : M Made := do
  let copyOf (o : Operand) (result : Int) : M Made := do
    if o.kind == .copy && isMove prog.types o.type && isMove prog.types result &&
        sameKind prog.types o.type result then
      let t ← resolve f o.place
      mustHold t
      pure (.borrow t s.flag)
    else
      use prog f o
      pure .value
  match s.rv with
  | .use => copyOf s.a s.a.type
  | .convert => copyOf s.a (placeType prog f s.dest)
  | .unary | .binary | .len | .cap | .decode | .member | .makeSlice => do
    use prog f s.a
    use prog f s.b
    pure .value
  | .makeMap => pure .value
  | .window => do
    use prog f s.a
    use prog f s.b
    let t ← resolve f s.base
    if s.flag then
      change prog f t
      pure .changed
    else
      mustHold t
      if isString prog.types (placeType prog f s.base) then pure .value else pure (.borrow t false)
  | .grow => do
    use prog f s.a
    use prog f s.b
    change prog f (← resolve f s.dest)
    pure .changed
  | .append => do
    if s.b.kind == .copy && ((elemType prog.types s.b.type).map (isMove prog.types)).getD false then
      throw .copiedMove
    use prog f s.b
    use prog f s.a
    change prog f (← resolve f s.dest)
    pure .changed
  | .copy => do
    if ((elemType prog.types s.b.type).map (isMove prog.types)).getD false then throw .copiedMove
    use prog f s.b
    let t ← resolve f s.a.place
    mustHold t
    write prog f t.elem
    pure .value
  | .mapEntry => do
    give prog f s.a
    let t ← resolve f s.base
    change prog f t.elem
    pure (.stands t.elem)
  | .mapEnd => do
    mustHold (← resolve f s.base)
    pure .value
  | .mapNext => do
    mustHold (← resolve f s.base)
    use prog f s.a
    use prog f s.b
    pure .value
  | .mapKey | .mapValue => do
    use prog f s.a
    let t ← resolve f s.base
    mustHold t
    if s.flag then pure (.stands t.elem) else
      let mapType := placeType prog f s.base
      let copied := if s.rv == .mapKey then keyType prog.types mapType
        else ((elemType prog.types mapType).getD (-1))
      if isMove prog.types copied then throw .copiedMove else pure .value
  | .mapLookup => do
    use prog f s.a
    mustHold (← resolve f s.base)
    if isMove prog.types ((elemType prog.types (placeType prog f s.base)).getD (-1)) then
      throw .copiedMove
    pure .value
  | .mapTake => do
    use prog f s.a
    change prog f (← resolve f s.base).elem
    pure .value
  | .pop => do
    -- The last element, or in a loop that takes the slice over the first one that is left, is
    -- moved out and the slice is cut short by one, in one step (Design gaps, a value moved
    -- out of the end of a slice). The slice itself is changed, as by the cut `s = s[:n]`
    -- (Places and borrows, Slices), and no element of it is left empty.
    change prog f (← resolve f s.base)
    pure .value
  | .build =>
    -- A value with alternatives built around a value of a move type that stays where it
    -- is borrows it, as a lookup that lends its key does (Places and borrows, Maps): only a
    -- local that borrows may hold it, and it has one source.
    match s.args.toList.filter fun o => o.kind == .copy && isMove prog.types o.type with
    | [] => do
      s.args.forM (give prog f)
      pure .value
    | [o] => do
      s.args.forM fun a => if a == o then pure () else give prog f a
      let t ← resolve f o.place
      mustHold t
      pure (.borrow t false)
    | _ => throw .copiedMove
  | .tag => do
    mustHold (← resolve f s.base)
    pure .value
  | .new => do
    give prog f s.a
    pure .value
  | .replace => do
    give prog f s.a
    change prog f (← resolve f s.base)
    pure .value
  | .clone => do
    use prog f s.a
    pure .value
  | .interface | .as => throw (.outside "an interface value")
  | .share => throw (.outside "what a shared value leads to")
  | .makeChan | .send | .receive | .close | .select | .sent | .received => throw (.outside "a channel")
  | .closure => throw (.outside "a function literal")
  | .defer | .runDefers => throw (.outside "a deferred call")
  | .addr | .data | .offset | .pointee | .read | .rawSlice | .atomic | .extern | .errno =>
    throw (.outside "unsafe code")

/-- What an assignment's destination does with what its rvalue made. A local that stands
for a place is written through, or made to stand for another place; a local that holds the
bits of a borrow takes the new loan; any other place is written, and may not be given a
borrow. -/
def store (prog : Program) (f : Func) (dest : Place) : Made → M Unit
  | .changed => pure ()
  | made => do
    if dest.global then throw (.outside "a package variable")
    let l ← localAt f dest.root
    let whole := dest.proj.isEmpty
    match made with
    | .stands t =>
      if whole && l.ref then bind dest.root.toNat t false
      else throw (.malformed "a place stands for a place that is no local")
    | .borrow t hold =>
      if whole && l.dependent && !l.ref then bind dest.root.toNat t hold
      else throw .copiedMove
    | _ =>
      if whole && l.dependent && !l.ref then
        bind dest.root.toNat { path := { root := dest.root.toNat, steps := [] }, via := none } false
      else write prog f (← resolve f dest)

/-- What a statement does. -/
def statement (prog : Program) (f : Func) (s : Stmt) : M Unit :=
  match s.kind with
  | .assign => do store prog f s.dest (← rvalue prog f s)
  | .print => s.args.forM (use prog f)
  | .delete => do
    use prog f s.a
    change prog f (← resolve f s.base).elem
  | .clear => do change prog f (← resolve f s.base).elem
  | .borrow => do
    let t ← resolve f s.base
    mustHold t
    if s.dest.global || !s.dest.proj.isEmpty then
      throw (.malformed "a borrow into a place that is no local")
    let l ← localAt f s.dest.root
    if !borrows l then throw (.malformed "a borrow into a local that owns")
    bind s.dest.root.toNat t s.flag
  | .«end» => s.locals.forM (endLocal f)
  | .drop => throw (.outside "a drop, which only drop elaboration writes")
  | .swap => do
    let a ← resolve f s.dest
    let b ← resolve f s.base
    if a.path.overlaps b.path && a.path.steps.length != b.path.steps.length then
      throw .overlap
    change prog f a
    change prog f b
  | .held => throw (.outside "a place that a call lends")

/-! ## Terminators -/

/-- Whether the parameter `i` of the function `callee` stands for what a function literal
captured from the functions around it, or for the receiver that a method value holds: the
first parameters of a function are those, as many as `captures` counts (the definition of
MIR, `Func.Captures`). -/
def forCapture (prog : Program) (callee : Int) (i : Nat) : Bool :=
  (if callee < 0 then none else prog.funcs[callee.toNat]?).any fun g => (i : Int) < g.captures

/-- Whether the function `callee` may give its parameter `i`, which it is lent for writing,
a value as a whole. A slice parameter declared `inout` without `var` is a window: the callee
writes its elements and nothing else (Places and borrows, Slices), and the one that is
declared with `var` carries the mark `whole`. A parameter that stands for what a function
literal captured (`forCapture`) is declared in no mode and carries no such mark, whatever
the literal does: a literal may assign a variable of a function around it (Escape hatches,
The two function types), so it may grow a slice that it captured, cut it short or give it
another value. What is lent for writing to such a parameter is therefore taken to be written
whole, a slice too, for as long as MIR does not mark a capture that the literal gives
another value (Decision log, 2026-12-22). What cannot be told is taken to be written
whole. -/
def writesWhole (prog : Program) (callee : Int) (i : Nat) : Bool :=
  let param : Option Local := do
    let g ← if callee < 0 then none else prog.funcs[callee.toNat]?
    let p ← g.params[i]?
    if p < 0 then none else g.locals[p.toNat]?
  match param with
  | none => true
  | some l =>
    l.whole || forCapture prog callee i ||
      match typeAt prog.types (underlyingOf prog.types l.type) with
      | some (.slice _) => false
      | _ => true

/-- Whether MIR marks the parameter `i` of the function `callee` as only read (`readOnly`),
whatever the type of that parameter and whatever earns it the mark (see `calledParam`). What
cannot be told is taken to be called. -/
def readsOnly (prog : Program) (callee : Int) (i : Nat) : Bool :=
  let param : Option Local := do
    let g ← if callee < 0 then none else prog.funcs[callee.toNat]?
    let p ← g.params[i]?
    if p < 0 then none else g.locals[p.toNat]?
  match param with
  | none => false
  | some l => l.readOnly

/-- Whether a call of `callee` that is lent what an operand reads, in the default mode, for
its parameter `i`, is lent it to be called, which counts as calling it (Escape hatches, The
two function types: "lending the value to a parameter counts as calling it"). The place
that holds the value is of a `mutating func` type or of an optional of one. The type of the
place decides, and the type the value is read as only where the place has no type of its
own: "Both go by the type of the place that holds the function, not by the type it is read
as", so a place whose type promises is read. A parameter that the callee only reads
(`readsOnly`) is lent nothing to call. -/
def lentToBeCalled (prog : Program) (f : Func) (callee : Int) (i : Nat) (o : Operand) : Bool :=
  let held := placeType prog f o.place
  let type := match typeAt prog.types held with
    | none | some (.basic .invalid) => o.type
    | _ => held
  holdsMutating prog.types type && !readsOnly prog callee i

/-- What a call of `callee` does to its arguments, as its signature says (decision 2). A
function value that the call is lent to be called (`lentToBeCalled`) is called, which is a
write of the place that holds it: the function must be allowed to call through that place
(`mayCall`), and every loan of what overlaps it is made stale but the loan made for the
argument and the loans that one was made through. -/
def callArgs (prog : Program) (f : Func) (callee : Int) (args : Array Arg) : M Unit := do
  let mut lent : List (Nat × Option Target) := []
  let mut called : List Target := []
  let mut i := 0
  for arg in args do
    match arg.pass with
    | .copy | .move => give prog f arg.value
    | .lend =>
      if arg.value.kind == .copy then
        let t ← resolve f arg.value.place
        mustHold t
        let id := (← get).nextLoan
        let loan := Loan.make id none t.path false t.spared
        modify fun s => { s with loans := s.loans ++ [loan], nextLoan := id + 1 }
        lent := lent ++ [(id, none)]
        if lentToBeCalled prog f callee i arg.value then
          if !mayCall prog f t.path then throw .writesLent
          called := called ++ [{ path := t.path, via := some loan }]
      else use prog f arg.value
    | .inout =>
      let t ← resolve f arg.value.place
      mustHold t
      let id := (← get).nextLoan
      let loan := Loan.make id none t.path false t.spared
      modify fun s => { s with loans := s.loans ++ [loan], nextLoan := id + 1 }
      let through : Target := { path := t.path, via := some loan }
      lent := lent ++ [(id, some (if writesWhole prog callee i then through else through.elem))]
    | .ref => throw (.outside "a capture")
    i := i + 1
  for (_, written) in lent do
    if let some t := written then write prog f t
  for t in called do makeStale t
  for (id, _) in lent do
    if ((← get).loans.find? (·.id == id)).any (·.stale) then throw .staleLoan
  modify fun s => { s with loans := s.loans.filter fun loan => !lent.any (·.1 == loan.id) }

/-- At a return, every result and what every `inout` parameter stands for hold a value. -/
def returns (f : Func) : M Unit := do
  let s ← get
  for r in f.results do
    if r < 0 then throw (.malformed "a result that is no local")
    if s.empty.any (·.root == r.toNat) then throw .emptyAtReturn
  for p in f.params do
    let l ← localAt f p
    if l.ref then
      match s.loans.find? (·.holder == some p.toNat) with
      | none => throw .emptyAtReturn
      | some loan => if s.empty.any (·.overlaps loan.path) then throw .emptyAtReturn

/-- Runs an action of the machine, and goes on from the state it leaves. -/
def andThen (s : State) (m : M α) (k : α → State → List Next) : List Next :=
  match m.run s with
  | .ok (a, s') => k a s'
  | .error e => [.fail e]

/-- The machine goes on at the start of a block. -/
def goTo (b : Int) (s : State) : Next :=
  if b < 0 then .fail (.malformed "a block that does not exist")
  else .go { s with block := b.toNat, index := 0 }

/-- Where a panic goes: to the block that unwinds, or, where there is none, out of the
function. -/
def unwinds (t : Term) (s : State) : Next :=
  if t.unwind == 0 then .stop else goTo t.unwind s

/-- What a terminator does, and where the machine may go from it. -/
def terminator (prog : Program) (f : Func) (t : Term) (s : State) : List Next :=
  match t.kind with
  | .goto => [goTo t.next s]
  | .branch => andThen s (use prog f t.a) fun _ s => [goTo t.next s, goTo t.other s]
  | .«return» => andThen s (returns f) fun _ _ => [.stop]
  | .call =>
    andThen s (callArgs prog f t.func t.args) fun _ s =>
      andThen s (t.dests.forM fun d => store prog f d .value) (fun _ s => [goTo t.next s]) ++
        [unwinds t s]
  | .assert => andThen s (do use prog f t.x; use prog f t.y) fun _ s =>
      [goTo t.next s, unwinds t s]
  | .panic => andThen s (use prog f t.a) fun _ s => [unwinds t s]
  | .switch => andThen s (use prog f t.a) fun _ s => t.targets.toList.map (goTo · s)
  | .find =>
    andThen s (do
        let m ← resolve f t.a.place
        mustHold m
        use prog f t.x
        pure m) fun m s =>
      match t.dests[0]? with
      | none => [.fail (.malformed "a lookup with no destination")]
      | some d => andThen s (store prog f d (.stands m.elem)) (fun _ s => [goTo t.next s]) ++
          [goTo t.other s]
  | .unreachable | .resume | .trap => [.stop]
  | .none => [.fail (.malformed "a block with no terminator")]
  | .callMethod | .is | .compare => [.fail (.outside "an interface value")]
  | .callValue => [.fail (.outside "a function value")]

/-! ## Runs -/

/-- Whether a call hands on, to a function literal that is called where it is written, a
place that the function may be unable to write whole: an argument of any type that is passed
by `inout` for a parameter of the callee which stands for what it captured (`forCapture`),
and that is read from a place which starts at a parameter that the function may not write
whole, or at another local that borrows, in a function that has such a parameter.

The machine takes what is lent for writing to a capture to be written whole (`writesWhole`),
since the form does not say what the literal does with what it captured: whether it gives
the place another value, or only writes the elements of a slice, as the function itself may
where the slice was lent to it without `var`, or only calls a function value, as the function
itself may through a parameter that it was lent to call (`calledParam`). A slice parameter
that is declared says it by the mark `whole`, and what a literal captured carries no mark
(Decision log, 2026-12-22); of a function type the machine reads no such mark at all (see
Calls, in the header). Where the function may write the place whole, that reading is the
careful one, and the function is judged by it. Where it may not, the machine would refuse
the function for a write of what it was lent, though the literal may do no more than the
function may itself: the function is left outside.

Which place an argument reaches is known to a run of the machine and not to this test, which
reads the form alone. A parameter that the function may not write whole (`mayWrite`) is one
of a move type in the default mode, which a parameter that was lent to be called is too, or a
slice parameter declared `inout` without `var`. A place that starts at a local which owns
is the function's own. Any other local that borrows, a window or a borrow made with `&`,
may reach what any parameter was lent: an argument that starts at one is taken where the
function has a parameter which it may not write whole, and nowhere else, since a function
with no such parameter may write every place it reaches. -/
def handsOnToCapture (prog : Program) (f : Func) (t : Term) : Bool :=
  let lent (r : Nat) : Bool := !mayWrite prog f { root := r, steps := [] }
  t.kind == .call && (List.range t.args.size).any fun i =>
    forCapture prog t.func i && (t.args[i]?).any fun a =>
      a.pass == .inout && !a.value.place.global && !(a.value.place.root < 0) &&
        (f.locals[a.value.place.root.toNat]?).any fun l =>
          if l.kind == .param then lent a.value.place.root.toNat
          else borrows l && (List.range f.locals.size).any lent

/-- Whether the function `callee` lends its caller a place: a result of it is a borrow, or
may hold one. -/
def lendsPlace (prog : Program) (callee : Int) : Bool :=
  (if callee < 0 then none else prog.funcs[callee.toNat]?).any fun g => g.results.any fun r =>
    (if r < 0 then none else g.locals[r.toNat]?).any fun l => holdsBorrow prog.types l.type

/-- What part 1 leaves out of a whole function (decision 3). -/
def outsideFunc (prog : Program) (f : Func) : Option String :=
  if f.captures > 0 || f.bound then some "a function literal or a method value"
  else if f.isUnsafe || f.extern != "" || !f.unsafeBlocks.isEmpty then some "unsafe code"
  else if !f.flags.isEmpty then some "drop flags, which only drop elaboration makes"
  else if f.locals.any fun l => l.ref &&
      match typeAt prog.types (underlyingOf prog.types l.type) with
      | some (.interface _ _) => true
      | _ => false
  then some "an interface value lent for writing"
  else if f.blocks.any fun b => handsOnToCapture prog f b.term
  then some "a borrowed place handed on to a function literal that captured it, in a function that may not write all it was lent"
  else if f.locals.any (fun l => holdsBorrow prog.types l.type) ||
      f.blocks.any fun b => b.term.kind == .call && lendsPlace prog b.term.func
  then some "a place that a call lends"
  else none

/-- The state a run starts in: at the entry block, with a value in every parameter that
owns one, a loan of the caller's storage in every parameter that borrows, and nothing in
any other local. -/
def initial (f : Func) : State :=
  let ids := List.range f.locals.size
  let param (i : Nat) := ((f.locals[i]?).map (·.kind == .param)).getD false
  let borrowing (i : Nat) := ((f.locals[i]?).map borrows).getD false
  { block := 0, index := 0,
    empty := (ids.filter fun i => !param i && !borrowing i).map fun i => { root := i, steps := [] }
    loans := (ids.filter fun i => param i && borrowing i).map fun i =>
      Loan.make i (some i) { root := i, steps := [] } false []
    nextLoan := f.locals.size }

/-- One step of the machine: the next statement, or the terminator of the block. -/
def step (prog : Program) (f : Func) (s : State) : List Next :=
  match outsideFunc prog f with
  | some what => [.fail (.outside what)]
  | none =>
    match f.blocks[s.block]? with
    | none => [.fail (.malformed "a block that does not exist")]
    | some b =>
      match b.stmts[s.index]? with
      | some st => andThen s (statement prog f st) fun _ s' => [.go { s' with index := s.index + 1 }]
      | none => terminator prog f b.term s

/-- The states a run of the machine on `f` can reach. -/
inductive Reaches (prog : Program) (f : Func) : State → Prop
  | start : Reaches prog f (initial f)
  | next {s s' : State} : Reaches prog f s → Next.go s' ∈ step prog f s → Reaches prog f s'

/-- No run of the machine on `f` meets an error. -/
def Safe (prog : Program) (f : Func) : Prop :=
  ∀ s, Reaches prog f s → ∀ e, Next.fail e ∉ step prog f s

/-! ## The theorem -/

/-- What the proof establishes for the checker `accepts`: every function it accepts, in any
program, is safe. The program gives the machine its table of types and the signatures of
the functions that are called. The theorem of part 1 is `Sound Checker.accepts`, for the
checker of the next step. -/
def Sound (accepts : Program → Func → Bool) : Prop :=
  ∀ prog f, accepts prog f = true → Safe prog f

end CbModel
