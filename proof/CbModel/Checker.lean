import CbModel.Statement

/-!
# The checker

The model's own ownership checker: it accepts or rejects the MIR of one function, rule by
rule from the specification (decision 4 of `plans/proof-01.md`), or calls the function out
of scope with the construct it leaves out (decision 3). Nothing in this file has to be read
to trust the theorem. If the checker accepted a function that the machine of
`Statement.lean` can run into an error, `Sound accepts` could not be proven; if it refuses a
function that `cb` accepts, the oracle shows it (decision 11).

## How it works

The checker follows the machine with a summary of the states the machine can be in, instead
of the states themselves. A summary says:

* which places may hold no value;
* for each local that borrows, the ways its loan may be (a place it may reach, with the
  loans it was surely made through on that way), whether it may have no loan, and whether
  the loan may be stale.

A place a loan reaches is known exactly, or, where a loan is taken again and again through
itself (as `cur = &cur.Next` walks a list), only by the start of its path: the loan reaches
that place or a part of it.

The checker runs in two parts. The first finds a summary for the entry of every block: it
starts from the entry of the function and joins what each block leads to until nothing
changes. The second checks what the first found. From the summary of each block, every
statement and the terminator must pass their rules, and what the block leads to must lie
within the summary of each block it goes to. Only the second part needs a proof. A summary
the first part found badly is refused by the second, never trusted.

## Rules beyond the machine's

The machine counts what breaks memory. `cb` refuses two things more, and the checker
refuses them too, since the oracle holds the two to the same verdicts:

* while a borrow that the function writes through is live, its place is not read (Memory
  model, Aliasing rule: "While a value is borrowed mutably, nothing else may read or write
  it"), which is E0812;
* `swap` is not given one place twice, unless the two are written alike through an index
  (Places and borrows, `swap` on parts of two elements), which is E0814.

A function value that is lent to be called is a rule of the machine, not one of these: the
call writes the place that holds it (Escape hatches, The two function types), so the machine
itself finds one `mutating func` that is lent twice to one call (E0814) and a borrow that is
used after the function was called by another way (E0810, E0812). The first rule above only
counts such a call as a write: a borrow through which a `mutating func` is lent to be called
is a borrow that the function writes through (`termWrites`).
-/

namespace CbModel.Checker

open CbModel.Mir

/-! ## Summaries -/

/-- Whose a loan is: a local that borrows, or the argument of a call that is lent for the
length of the call. -/
inductive Key
  | holder (d : Nat)
  | temp (k : Nat)
  deriving Repr, BEq, DecidableEq, Inhabited

/-- A place a loan may reach: exactly `path`, or, where `exact` is false, `path` or any
part of it. -/
structure APath where
  path : Path
  exact : Bool
  deriving Repr, BEq, DecidableEq, Inhabited

/-- Where a loan was made: by the statement at `span`, which gives the local `d` a loan, or by
any other way the local is given one (where the run starts, a lookup, a call). It tells loans
apart for the read rules and for the chains of loans: whether a loan is held for writing is
decided for each loan made (Places and borrows, What a place yields, ruling of 2026-12-15). -/
inductive Site
  | stmt (d : Nat) (span : Span)
  | other (d : Nat)
  deriving Repr, BEq, Inhabited

/-- A loan that a loan was made through, directly or through others: where it was made, a place
it may reach, and, where they are known, the steps it took from the loan of a local, as a way
keeps them. -/
structure Link where
  site : Site
  path : APath
  rel : Option (Key × List Step) := none
  deriving Repr, BEq, Inhabited

/-- One way a loan may be: a place it may reach, and loans it was surely made through when
it reaches that place. Where it was reached through the loan of a key, it may also keep the
steps it took from the place of that loan, exactly: two ways reached through one loan by
steps that lead apart reach different places, wherever that loan is. A read and a write
use them (`readStale`, `mayStale`), and `normalize` keeps ways apart by them; where they
are not known they are `none`. A way also keeps where its loan may have been made, and the
loans that loan was made through, each with where it was made and the place it may reach:
those stay in use while the loan does (Places and borrows, Chaining). It is `inner` where its
loan was made through the loan its local held before, as by `cur = &cur.next`: the loans made
from it then count the older loan, not this one, since a value derived from another "has the
original's source, not the intermediate one" (Chaining). These serve the rules that are
stricter than memory safety, and the proof does not read them. -/
structure Way where
  path : APath
  through : List Key
  rel : Option (Key × List Step) := none
  sites : List Site := []
  chain : List Link := []
  inner : Bool := false
  deriving Repr, BEq, Inhabited

/-- The loan of one key, summed up over the states the machine can be in. -/
structure ALoan where
  key : Key
  /-- The ways the loan may be. -/
  ways : List Way
  /-- Every loan it stands for is the hold of a `range` loop. -/
  hold : Bool
  /-- The loan may be stale. -/
  stale : Bool
  /-- The key may have no loan. -/
  absent : Bool
  deriving Repr, BEq, Inhabited

/-- A summary of the states the machine can be in at one point. A key that has no entry
surely has no loan. -/
structure AState where
  /-- Every place that may hold no value is listed. -/
  empty : List Path
  loans : List ALoan
  /-- Pairs of locals whose loans surely reach places that share no storage, in either
  order. A pair is let go when either local is given another loan. -/
  apart : List (Nat × Nat) := []
  deriving Repr, BEq, Inhabited

/-- Why the checker refuses a function, or leaves it out. -/
inductive Rule
  /-- A place that may hold no value is used, or a part of it written (Memory model,
  Ownership and moves; Zero values and initialization): E0703, E0704. -/
  | noValue
  /-- A loan that may be stale is used (Memory model, Aliasing rule; Places and borrows,
  Liveness and freezing): E0809, E0810, E0811, E0812, E0813. -/
  | staleLoan
  /-- A value of a move type is copied to a second owner (Memory model, Copy types and
  move types; Places and borrows, What a place yields). -/
  | copiedMove
  /-- A value is moved out of a place that must keep one (Places and borrows, What a
  place yields; Memory model, Cleanup methods). -/
  | leftEmpty
  /-- What the caller lent for reading is written, or a slice lent without `var` is given
  another value (Memory model, Parameter modes; Places and borrows, Slices), or a `mutating
  func` that is reached through what the caller lent for reading is lent to be called (Escape
  hatches, The two function types), which `cb` refuses before there is MIR (E0808). -/
  | writesLent
  /-- A result or an `inout` parameter may hold no value at a return. -/
  | emptyAtReturn
  /-- `swap` is given a place and a part of it (Places and borrows, `swap` on parts of two
  elements): E0814. -/
  | overlap
  /-- `swap` is given one place twice, not through an index (Places and borrows, `swap`
  on parts of two elements): E0814. A rule of the checker, not of the machine. -/
  | onePlace
  /-- The first part found no summaries that the second could check. -/
  | unsettled
  /-- The function uses what part 1 leaves out (decision 3). -/
  | outside (what : String)
  /-- The MIR names what it does not have. -/
  | malformed (what : String)
  deriving Repr, BEq, Inhabited

/-- What the checker knows of the function it checks. -/
structure Ctx where
  prog : Program
  f : Func
  /-- Where the loans that are held for writing are made: see `marked`. -/
  marked : List Site
  /-- How many steps a place a loan reaches is known by exactly. -/
  limit : Nat

/-- An action on a summary, which a rule may stop. -/
abbrev AM := StateT AState (Except Rule)

/-! ## Lists as sets -/

/-- The items of the second list added to the first, each once. -/
def union [BEq α] (xs ys : List α) : List α :=
  ys.foldl (fun acc y => if acc.contains y then acc else acc ++ [y]) xs

/-- Whether every place `a` stands for is one `b` stands for. -/
def APath.within (a b : APath) : Bool :=
  if b.exact then a.exact && a.path == b.path
  else a.path.root == b.path.root && b.path.steps.isPrefixOf a.path.steps

/-- The longest start two lists of steps have in common. -/
def commonStart : List Step → List Step → List Step
  | a :: as, b :: bs => if a == b then a :: commonStart as bs else []
  | _, _ => []

/-- Whether a list of loans of a chain stands for the loan `l` stands for. -/
def chainCovers (ch : List Link) (l : Link) : Bool :=
  ch.any fun m => m.site == l.site && l.path.within m.path && (m.rel.isNone || m.rel == l.rel)

/-- Whether every loan the way `a` stands for is one `b` stands for. -/
def Way.within (a b : Way) : Bool :=
  a.path.within b.path && b.through.all a.through.contains && (b.rel.isNone || b.rel == a.rel) &&
    (a.sites.all b.sites.contains && a.chain.all (chainCovers b.chain) && (a.inner || !b.inner))

/-- A place that stands for both: either, where they are one, or else the start of the two
paths, where they start at one local. -/
def joinPlace (p q : APath) : Option APath :=
  if p == q then some p
  else if p.path.root == q.path.root then
    some { path := { root := p.path.root, steps := commonStart p.path.steps q.path.steps }, exact := false }
  else none

/-- The entry `m` of a chain once the loan `e` is added to it: one entry that stands for both,
where they were made at one site and start at one local. -/
def Link.merge (e m : Link) : Link :=
  if m.site == e.site then
    match joinPlace m.path e.path with
    | some q => { m with path := q, rel := if m.rel == e.rel then m.rel else none }
    | none => m
  else m

/-- A loan added to a list of the loans of a chain: one entry for the loans made at one site
that start at one local. -/
def addChain (acc : List Link) (e : Link) : List Link :=
  if acc.any (fun m => m.site == e.site && (joinPlace m.path e.path).isSome) then acc.map e.merge
  else acc ++ [e]

/-- The loans of two chains. -/
def joinChains (a b : List Link) : List Link := b.foldl addChain a

/-- Whether two ways stand for loans of the same places, made through the same loans. -/
def Way.sameCore (a b : Way) : Bool := a.path == b.path && a.through == b.through && a.rel == b.rel

/-- A way with the sites and the chain of another one of the same core. -/
def Way.absorb (a b : Way) : Way :=
  { a with sites := union a.sites b.sites, chain := joinChains a.chain b.chain, inner := a.inner && b.inner }

/-- How many places a loan may reach before the checker keeps only where they start. -/
def maxPaths : Nat := 32

/-- A way added to a list of ways, unless one of them stands for it already; one with the same
core takes in its sites and chain; otherwise those it stands for leave. -/
def addWay (acc : List Way) (w : Way) : List Way :=
  if acc.any w.within then acc
  else if acc.any (·.sameCore w) then acc.map fun v => if v.sameCore w then v.absorb w else v
  else (acc.filter fun v => !v.within w) ++ [w]

/-- The ways that `normalize` cuts back to one: those that start at one local and were
reached by the same steps from the same loan, or by steps not known. -/
def Way.group (w : Way) : Nat × Option (Key × List Step) := (w.path.path.root, w.rel)

/-- A list of ways with none that another one stands for already, and, past `maxPaths`, cut
back for each group (see `Way.group`) to what its places have in common, made through what
they all were. -/
def normalize (ws : List Way) : List Way :=
  let kept := ws.foldl addWay []
  if kept.length ≤ maxPaths then kept
  else
    let groups := kept.foldl (fun acc w => if acc.contains w.group then acc else acc ++ [w.group]) []
    groups.map fun g =>
      let mine := kept.filter (·.group == g)
      match mine with
      | [] => { path := { path := { root := g.1, steps := [] }, exact := false }, through := [] }
      | w :: rest =>
        { path := { path := { root := g.1,
                              steps := rest.foldl (fun acc v => commonStart acc v.path.path.steps) w.path.path.steps },
                    exact := false },
          through := rest.foldl (fun acc v => acc.filter v.through.contains) w.through,
          rel := if rest.all (·.rel == w.rel) then w.rel else none,
          sites := rest.foldl (fun acc v => union acc v.sites) w.sites,
          chain := rest.foldl (fun acc v => joinChains acc v.chain) w.chain,
          inner := w.inner && rest.all (·.inner) }

/-- A place reached by further steps, known exactly while its path is at most `limit` steps
long. -/
def APath.extend (limit : Nat) (steps : List Step) (ap : APath) : APath :=
  if !ap.exact then ap
  else
    let all := ap.path.steps ++ steps
    if all.length ≤ limit then { ap with path := { ap.path with steps := all } }
    else { path := { ap.path with steps := all.take limit }, exact := false }

/-! ## Joining and comparing summaries -/

/-- Whether every loan `a` stands for is one `b` stands for. -/
def ALoan.le (a b : ALoan) : Bool :=
  a.ways.all (fun w => b.ways.any w.within) && (!a.absent || b.absent) &&
    (!a.stale || b.stale) && (!b.hold || a.hold)

/-- Whether a list of pairs holds the pair of `d` and `e`, in either order. -/
def isApart (ps : List (Nat × Nat)) (d e : Nat) : Bool := ps.contains (d, e) || ps.contains (e, d)

/-- Whether every state `a` stands for is one `b` stands for: every place that may hold no
value under `a` may under `b`, every key with an entry in `a` has one in `b`, and each entry
of `b` stands for the loan the first entry of its key in `a` stands for, or, where `a` has
none, may have no loan. -/
def AState.le (a b : AState) : Bool :=
  a.empty.all b.empty.contains && b.apart.all (fun (d, e) => isApart a.apart d e) &&
    a.loans.all (fun la => b.loans.any (·.key == la.key)) &&
    b.loans.all fun lb => match a.loans.find? (·.key == lb.key) with
      | some la => la.le lb
      | none => lb.absent

/-- A loan that stands for every loan of either. -/
def ALoan.join (a b : ALoan) : ALoan :=
  { key := a.key, ways := normalize (a.ways ++ b.ways), hold := a.hold && b.hold,
    stale := a.stale || b.stale, absent := a.absent || b.absent }

/-- A summary that stands for every state of either. -/
def AState.join (a b : AState) : AState :=
  { empty := union a.empty b.empty,
    apart := a.apart.filter fun (d, e) => isApart b.apart d e,
    loans := (a.loans.map fun la => match b.loans.find? (·.key == la.key) with
        | some lb => la.join lb
        | none => { la with absent := true }) ++
      ((b.loans.filter fun lb => !a.loans.any (·.key == lb.key)).map fun lb =>
        { lb with absent := true }) }

/-- Whether two lists hold the same items, as sets. -/
def sameItems [BEq α] (xs ys : List α) : Bool := xs.all ys.contains && ys.all xs.contains

/-- Whether the loan of a key can still play a part where only the locals `named` are named
again (`namedAt`): the loan of a local that no statement names any more is neither used nor
given again, so nothing that is decided later depends on it. -/
def Key.counts (named : List Nat) : Key → Bool
  | .holder d => named.contains d
  | .temp _ => true

/-- The keys whose loans matter where only the locals `live` may still use theirs and only the
locals `named` are named again: the loans of the first, and of the loans that those were made
through, which tell where they are apart, those that still count (`Key.counts`). -/
def AState.matters (live named : List Nat) (s : AState) : List Key :=
  let used := live.map Key.holder
  (s.loans.filter fun l => used.contains l.key).foldl
    (fun acc l => l.ways.foldl (fun acc w => union acc (w.through.filter (·.counts named))) acc) used

/-- Whether two summaries have one shape: the same places that may hold no value, the same
keys, each as surely there and as surely not stale in both, with ways made through the same
sets of loans. A join of two summaries of different shapes is where a summary of one block
forgets which path a run took: whether a local still holds the loan another was made through,
or whether a place was moved out of on the way where a loan does not reach it. Only the loans
that matter count (`AState.matters`), and of the places that may hold no value only those of
locals that are named again or that one of those loans may reach in either summary, since a
place moved out of is still asked for by a use through a loan that reaches it, and joined
with a summary where a loan reaches it the place would be taken for one that a loan reaches
and that may hold no value: what a path left in the borrows and in the temporaries of a loop
that is over tells no two paths apart, and a function with several loops in a row would
otherwise keep apart every way through each of them, times every way through the others. -/
def AState.sameShape (live named : List Nat) (a b : AState) : Bool :=
  let loans (s : AState) := let keys := s.matters live named; s.loans.filter fun l => keys.contains l.key
  let throughs (l : ALoan) := l.ways.map fun w => w.through.filter (·.counts named)
  let reached (acc : List Nat) (s : AState) : List Nat := (loans s).foldl (fun acc l =>
    l.ways.foldl (fun acc w => if acc.contains w.path.path.root then acc else w.path.path.root :: acc) acc) acc
  let roots := reached (reached [] a) b
  let empties (s : AState) := s.empty.filter fun p => named.contains p.root || roots.contains p.root
  let same (xs ys : List (List Key)) :=
    xs.all (fun x => ys.any (sameItems x)) && ys.all (fun y => xs.any (sameItems y))
  sameItems (empties a) (empties b) && (loans a).length == (loans b).length &&
    (loans a).all fun la => (loans b).any fun lb =>
      la.key == lb.key && la.absent == lb.absent && la.stale == lb.stale && same (throughs la) (throughs lb)

/-- How many summaries of different shapes a block keeps apart. -/
def maxSummaries : Nat := 16

/-- How much two summaries have in common: the pairs of locals both know apart, and the
locals whose loans both know the same steps for, from the loan of the same local. -/
def AState.affinity (a b : AState) : Nat :=
  let rels (l : ALoan) := l.ways.filterMap (·.rel)
  (a.apart.filter fun (d, e) => isApart b.apart d e).length +
    (a.loans.filter fun la => !(rels la).isEmpty && b.loans.any fun lb =>
      lb.key == la.key && sameItems (rels la) (rels lb)).length

/-- A summary added to the summaries of a block, and whether they changed: left out where
one of them stands for it already, joined with the one of its shape (`AState.sameShape`, with
the locals that are `live` at the block and those that are `named` from it on), kept apart from the
others up to `maxSummaries`, and past that joined with the one it has most in common with
(`AState.affinity`), the last of those where several are alike. -/
def addSummary (live named : List Nat) (as : List AState) (s : AState) : List AState × Bool :=
  if as.any (s.le ·) then (as, false)
  else match as.findIdx? (·.sameShape live named s) with
    | some i => (as.set i ((as[i]?.getD s).join s), true)
    | none =>
      if as.length < maxSummaries then (as ++ [s], true)
      else
        let best := (List.range as.length).foldl (fun (acc : Nat × Nat) i =>
          let n := ((as[i]?).map (·.affinity s)).getD 0
          if n ≥ acc.2 then (i, n) else acc) (0, 0)
        (as.set best.1 ((as[best.1]?.getD s).join s), true)

/-! ## Places -/

/-- A local of the function. -/
def localAt (f : Func) (r : Int) : AM Local :=
  if r < 0 then throw (.malformed "a local that does not exist") else
  match f.locals[r.toNat]? with
  | some l => pure l
  | none => throw (.malformed "a local that does not exist")

/-- The step a projection of MIR takes, as the machine takes it. -/
def toStep (p : Proj) : AM Step :=
  match p.kind with
  | .field => pure (.field p.field)
  | .index => pure .elem
  | .payload => pure .payload
  | .deref => pure .deref
  | .concrete => throw (.outside "what an interface value holds")
  | .lent => throw (.outside "a place that a call lends")
  | .shared => throw (.outside "what a shared value leads to")

/-- The loan a local holds, which must surely be there and surely not be stale. -/
def loanOf (d : Nat) : AM ALoan := do
  match (← get).loans.find? (·.key == .holder d) with
  | none => throw .noValue
  | some loan =>
    if loan.absent then throw .noValue
    else if loan.stale then throw .staleLoan
    else pure loan

/-- Where a place may lead, and the loan it is reached through. Each way it may lead names
the loans a write through it leaves as they are: the loan it is reached through and those
that one was made through. -/
structure ATarget where
  ways : List Way
  via : Option Key
  deriving Repr, Inhabited

/-- The places a target may lead to. -/
def ATarget.paths (t : ATarget) : List APath := t.ways.map (·.path)

/-- The part of a target that its elements, or its entries, are. -/
def ATarget.elem (limit : Nat) (t : ATarget) : ATarget :=
  { t with ways := t.ways.map fun w =>
      { w with path := w.path.extend limit [.elem], rel := w.rel.map fun (k, xs) => (k, xs ++ [.elem]) } }

/-- Whether a local is a temporary that the compiler makes for an operand: a borrow the
program did not name, which is lent when the operation runs (Places and borrows, Liveness
and freezing: "A borrow that the program named keeps its value to itself until its last
use", and "What a call is lent for writing is lent when every operand is computed"). The
window of `copy(xs[1:], clone(xs))` is made before `clone(xs)` reads `xs`. -/
def isTemp (f : Func) (d : Nat) : Bool := ((f.locals[d]?).map (·.kind == .temp)).getD false

/-- The steps a place reached from the way `w` of the loan of `k` by `steps` took: relative to
the loan of `k`, or, where `k` is a temporary (`isTemp`) and `w` keeps steps from the loan of a
local, relative to that loan. A borrow the compiler makes on its way to a named one, as for
`nx := &cur.next or { break }`, then leaves the named one relative to `cur`. -/
def Way.relOn (f : Func) (w : Way) (k : Key) (steps : List Step) : Option (Key × List Step) :=
  match k, w.rel with
  | .holder e, some (.holder d, xs) => if isTemp f e then some (.holder d, xs ++ steps) else some (k, steps)
  | _, _ => some (k, steps)

/-- The loans a loan made through the way `w` is made through, innermost first: the loan of
`w` itself, made where `w` says, which may reach `w`'s place, unless `w` is `inner`, then those
`w` was made through. -/
def Way.chainOn (w : Way) : List Link :=
  joinChains ((if w.inner then [] else w.sites).foldl
    (fun acc s => addChain acc { site := s, path := w.path, rel := w.rel }) []) w.chain

/-- Where a place reached from the way `w` of the loan of `k` by `steps` may lead. -/
def Way.reach (f : Func) (limit : Nat) (k : Key) (steps : List Step) (w : Way) : Way :=
  { path := w.path.extend limit steps, through := k :: w.through, rel := w.relOn f k steps,
    chain := w.chainOn }

/-- Where a place may lead. A place that starts at a local that borrows is reached through
the loan of that local, which is a use of the loan. -/
def resolve (c : Ctx) (p : Place) : AM ATarget := do
  if p.global then throw (.outside "a package variable")
  let steps ← p.proj.toList.mapM toStep
  let l ← localAt c.f p.root
  if borrows l then
    let loan ← loanOf p.root.toNat
    pure { ways := normalize (loan.ways.map (Way.reach c.f c.limit loan.key steps)), via := some loan.key }
  else
    pure { ways := [{ path := APath.extend c.limit steps { path := { root := p.root.toNat, steps := [] }, exact := true },
                      through := [] }],
           via := none }

/-! ## Rules on places -/

/-- A place that may hold no value, or a part of one, is not used (Memory model, Ownership
and moves: "Using the source afterwards is a compile error"; Zero values and
initialization: a variable "must be assigned on every path before it is used"). -/
def mustHold (t : ATarget) : AM Unit := do
  if (← get).empty.any fun e => t.paths.any fun ap => e.overlaps ap.path then throw .noValue

/-- How many locals back `anchors` follows the steps of a way. -/
def maxLift : Nat := 3

/-- The local whose loan the loan of the local `d` keeps steps from, with those steps, where
every way of it keeps the same ones. -/
def relOf (st : AState) (d : Nat) : Option (Nat × List Step) :=
  match st.loans.find? (·.key == .holder d) with
  | some A => match A.ways with
    | w :: ws => match w.rel with
      | some (.holder d', zs) => if ws.all (·.rel == w.rel) then some (d', zs) else none
      | _ => none
    | [] => none
  | none => none

/-- The loans of locals that places are known relative to, each with the steps from the place
of that loan: `rs`, and, for a local whose loan keeps steps from the loan of another local
(`relOf`), those steps followed by its own, up to `n` locals back. -/
def liftRels (st : AState) : Nat → List (Nat × List Step) → List (Nat × List Step)
  | 0, rs => rs
  | n + 1, rs =>
    let more := rs.filterMap fun (d, xs) => (relOf st d).map fun (d', zs) => (d', zs ++ xs)
    if more.isEmpty then rs else rs ++ liftRels st n more

/-- The loans of locals that the place a way reaches is known relative to (see `liftRels`):
the loan of the local the way was reached from, with the steps it kept, and, for the way of
the loan of a local `k`, that loan itself, with no steps. -/
def anchors (st : AState) (k : Option Key) (w : Way) : List (Nat × List Step) :=
  let own := match k with
    | some (.holder e) => [(e, [])]
    | _ => []
  let r := match w.rel with
    | some (.holder d, xs) => [(d, xs)]
    | _ => []
  liftRels st maxLift (own ++ r)

/-- Whether the way `tw` and the way `lw` of the loan of `k` surely reach places apart: both are
known relative to the loan of one local, by steps that lead apart (Places and borrows,
Liveness and freezing: "Borrows of different fields of one struct do not conflict"), or
relative to the loans of two locals that are apart (`AState.apart`). -/
def surelyApart (st : AState) (k : Key) (lw tw : Way) : Bool :=
  let la := anchors st (some k) lw
  (anchors st none tw).any fun (d, xs) => la.any fun (d', ys) =>
    (d == d' && !overlapSteps xs ys) || isApart st.apart d d'

/-- Whether the way `tw` surely misses what the loan `m` of a chain may reach: both are known
relative to the loan of one local, by steps that lead apart, or to the loans of two locals that
are apart (as `surelyApart`). -/
def chainApart (st : AState) (m : Link) (tw : Way) : Bool :=
  match m.rel with
  | some (.holder d, xs) =>
    let ma := liftRels st maxLift [(d, xs)]
    (anchors st none tw).any fun (e, ys) => ma.any fun (e', zs) =>
      (e == e' && !overlapSteps ys zs) || isApart st.apart e e'
  | _ => false

/-- Whether an access through the way `tw` meets what the loan `m` of a chain holds: a loan
known by its steps from the loan of a local holds what it reaches against the accesses through
that local; one by any other way meets a loan further out in the chain, up to the owner at the
root, which holds it (Places and borrows, Chaining). -/
def Link.meets (m : Link) (tw : Way) : Bool :=
  match m.rel with
  | some (.holder k, _) => tw.through.contains (.holder k)
  | _ => true

/-- Whether the way `tw` goes through the loan made at `s`, or a loan made through it: the loan
of a local it was reached through is that loan, or was made through it. -/
def goesVia (st : AState) (tw : Way) (s : Site) : Bool :=
  tw.through.any fun h => (st.loans.find? (·.key == h)).any fun hl =>
    hl.ways.any fun w => w.sites.contains s || w.chain.any (·.site == s)

/-- Whether a read through the way `tw` breaks the hold that the loan `l` of a named local has
through its way `lw`. A loan held for writing (made where `marked` says) holds what it reaches
to itself, and only a read through it keeps to that (Memory model, Aliasing rule: "While a value
is borrowed mutably, nothing else may read or write it"; Places and borrows, Liveness and
freezing: "While a mutable borrow is live, its source may not be used at all"), but where the
two are surely apart. A loan keeps in use the loans it was made through, with all they reach
(Places and borrows, Chaining: "the root owner stays frozen until every value derived from it
is dead"), and a read breaks the hold of each of those held for writing that it meets
(`Link.meets`) and does not go through (`goesVia`). -/
def readBreaks (c : Ctx) (st : AState) (l : ALoan) (lw tw : Way) : Bool :=
  let held (s : Site) : Bool := c.marked.contains s && !goesVia st tw s
  !tw.through.contains l.key &&
    match l.key with
    | .temp _ => false
    | .holder d =>
      !isTemp c.f d &&
        ((lw.sites.any held && !surelyApart st l.key lw tw && lw.path.path.overlaps tw.path.path) ||
         lw.chain.any fun m =>
           held m.site && m.meets tw && m.path.path.overlaps tw.path.path && !chainApart st m tw)

/-- A read of a place makes stale every loan whose hold on what it reads it breaks (see
`readBreaks`). A loan made for a call is not touched: what a call is lent for writing is lent
when every argument is computed, and an argument may read it before (Places and borrows,
Liveness and freezing, ruling of 2026-12-14). -/
def readStale (c : Ctx) (t : ATarget) : AM Unit :=
  modify fun s =>
    let broken (l : ALoan) : Bool := l.ways.any fun lw => t.ways.any (readBreaks c s l lw)
    { s with loans := s.loans.map fun l => if broken l then { l with stale := true } else l }

/-- A place is read where it is: it must hold a value, and what borrows it for writing is
made stale. -/
def read (c : Ctx) (t : ATarget) : AM Unit := do
  mustHold t
  readStale c t

/-- Whether a write, a move or a change through `tw` changes what a loan the way `lw` was made
through may reach, while that loan stays in use (Places and borrows, Chaining: a borrow made
from another keeps in use what the first one borrowed), where the write meets that loan
(`Link.meets`) and does not go through it (`goesVia`). -/
def chainStale (st : AState) (lw tw : Way) : Bool :=
  lw.chain.any fun m =>
    !goesVia st tw m.site && m.meets tw && m.path.path.overlaps tw.path.path && !chainApart st m tw

/-- Whether a write, a move or a change through `t` may make the loan `l` stale, in the
summary `st`. Two ways that are surely apart (`surelyApart`) reach different places, and a
loan is also made stale where what a loan it was made through reaches changes (`chainStale`). -/
def mayStale (st : AState) (t : ATarget) (l : ALoan) : Bool :=
  l.ways.any fun lw => t.ways.any fun tw =>
    !tw.through.contains l.key &&
      ((!surelyApart st l.key lw tw && lw.path.path.overlaps tw.path.path &&
        (!l.hold || !lw.path.exact || tw.path.path.steps.length ≤ lw.path.path.steps.length)) ||
       chainStale st lw tw)

/-- A write, a move or a change of what a target reaches makes the loans of what overlaps
it stale, but the loan it goes through and the loans that one was made through (Memory
model, Aliasing rule: while a value is borrowed, "nothing may mutate, move or free it";
Places and borrows, Chaining). The hold of a `range` loop is made stale only by a change of
what it holds or of what holds it (Places and borrows, Slices: the body "may assign `s[i]`,
and may not grow, truncate, replace or move `s`"). -/
def makeStale (t : ATarget) : AM Unit :=
  modify fun s => { s with loans := s.loans.map fun l =>
    if (mayStale s t l) then { l with stale := true } else l }

/-- Whether a place `e` that may hold no value may be a part of what `ap` reaches that
holds it. -/
def mayCoverPart (e : Path) (ap : APath) : Bool :=
  if ap.exact then e.covers ap.path && e.steps.length < ap.path.steps.length
  else e.overlaps ap.path

/-- A new value is stored in a place (Memory model, Ownership and moves: "A moved variable
may be assigned again"). The function may write it (Memory model, Parameter modes; Places
and borrows, Slices), a part is written only into a value that is there, and every loan of
what overlaps it is made stale. Afterwards every part of it holds a value, where the place
is known. -/
def write (c : Ctx) (t : ATarget) : AM Unit := do
  if !(t.paths.all fun ap => mayWrite c.prog c.f ap.path) then throw .writesLent
  if (← get).empty.any fun e => t.paths.any (mayCoverPart e) then throw .noValue
  makeStale t
  modify fun s => { s with empty := s.empty.filter fun e =>
    t.paths.isEmpty || !(t.paths.all fun ap => ap.exact && ap.path.covers e) }

/-- A place that holds a value is changed in place: grown, cut short, given another value
by `replace` or `swap`, or given or rid of an entry. -/
def change (c : Ctx) (t : ATarget) : AM Unit := do
  mustHold t
  write c t

/-- A value is moved out of a place, which leaves it empty (Memory model, Ownership and
moves). Only a whole local, or a part of one reached through fields, alternatives and
owning pointers, may be left empty (Places and borrows, What a place yields: a move is
"allowed only from a whole local, a `sink` parameter, or a movable field of one"), and not a
part of a value whose type has a cleanup method (Memory model, Ownership and moves: "Fields
may be moved out of a local struct that has no cleanup method"). -/
def move (c : Ctx) (p : Place) : AM Unit := do
  let t ← resolve c p
  mustHold t
  if t.via.isSome || t.paths.any (fun ap => !ap.exact || ap.path.steps.contains .elem) then
    throw .leftEmpty
  if (typesAlong c.prog c.f p).dropLast.any (hasCleanup c.prog.types) then throw .leftEmpty
  makeStale t
  match t.paths with
  | [ap] => modify fun s => { s with empty := ap.path :: s.empty.filter fun e => !ap.path.covers e }
  | _ => throw (.malformed "a move of more than one place")

/-- An operand is used: a place is read where it is, or moved out of. -/
def use (c : Ctx) (o : Operand) : AM Unit :=
  match o.kind with
  | .copy => do read c (← resolve c o.place)
  | .move => move c o.place
  | _ => pure ()

/-- An operand is used as the source of `copy`, which may be a window of the slice it
copies into, so it leaves what borrows that slice for writing as it is (Places and borrows,
Builtins that write: "`copy` accepts a destination and a source that are windows of one
slice ... These are the two exceptions to the aliasing rule"). -/
def useSource (c : Ctx) (o : Operand) : AM Unit :=
  match o.kind with
  | .copy => do mustHold (← resolve c o.place)
  | .move => move c o.place
  | _ => pure ()

/-- An operand becomes a value that something else owns. A value of a move type is moved,
never copied (Memory model, Copy types and move types: "Copying a move type is always
explicit"). -/
def give (c : Ctx) (o : Operand) : AM Unit :=
  if o.kind == .copy && isMove c.prog.types o.type then throw .copiedMove else use c o

/-- A loan once the loan of `k` is let go: no way of it counts as made through that loan any
longer, or keeps steps from it. A way, or a loan of its chain, that kept such steps no longer
holds anything back by itself: what it reached is held back by the loans further out in the
chain, up to the owner at the root (Places and borrows, Chaining: "A dependent value derived
from another dependent value has the original's source, not the intermediate one"), and the
loan the local is given next is checked against it when it is made. -/
def forget (k : Key) (l : ALoan) : ALoan :=
  { l with ways := l.ways.map fun w =>
      { w with through := w.through.filter (· != k), rel := w.rel.filter (·.1 != k),
               sites := if w.rel.any (·.1 == k) then [] else w.sites,
               chain := w.chain.filter fun m => !m.rel.any (·.1 == k) } }

/-- Whether the way `tw` of a target and the way `ew` of the loan of the local `e` surely reach
places apart, in the summary `st`: by where they are, or by `surelyApart`. -/
def waysApart (st : AState) (e : Nat) (tw ew : Way) : Bool :=
  !tw.path.path.overlaps ew.path.path || surelyApart st (.holder e) ew tw

/-- The locals other than `d` whose loans surely reach places apart from every place the
target `t` may reach. -/
def apartFrom (s : AState) (d : Nat) (t : ATarget) : List (Nat × Nat) :=
  s.loans.filterMap fun l =>
    match l.key with
    | .holder e =>
      if e != d && t.ways.all (fun tw => l.ways.all (waysApart s e tw)) then some (d, e) else none
    | .temp _ => none

/-- Where the loan of the local `d` is made: by the statement at `sp`, if one made it (see
`Site`). -/
def bindSite (d : Nat) : Option Span → Site
  | some p => .stmt d p
  | none => .other d

/-- A way of what a target reaches, as a way of the loan the local `d` is given, made at
`site`: not through a loan `d` held before, nor kept as steps from it, and made from the loans
it was made through but those `d` held before; `inner` where it was reached by steps from the
loan `d` held before. -/
def Way.rebind (d : Nat) (site : Site) (w : Way) : Way :=
  { w with through := w.through.filter (· != .holder d), rel := w.rel.filter (·.1 != .holder d),
           sites := [site], chain := w.chain.filter fun m => !m.rel.any (·.1 == .holder d),
           inner := w.rel.any (·.1 == .holder d) }

/-- The local `d` borrows what a target reaches, made by the statement at `sp`, if one made it
(see `Site`). A loan it held before is let go, and no other loan counts as made through it any
longer; the pairs it was in are let go, and it is apart from what the target surely is apart
from. -/
def bind (d : Nat) (t : ATarget) (hold : Bool) (sp : Option Span := none) : AM Unit :=
  modify fun s =>
    { s with
      loans :=
        ((s.loans.filter (·.key != .holder d)).map (forget (.holder d))) ++
        [{ key := .holder d, ways := normalize (t.ways.map (Way.rebind d (bindSite d sp))),
           hold := hold, stale := false, absent := false }]
      apart := (s.apart.filter fun (x, y) => x != d && y != d) ++ apartFrom s d t }

/-- The scope of a local ends (Memory model, Ownership and moves: "An owner frees its value
on every way out of its scope"). An owner frees what it still holds and every loan of it is
made stale; a local that borrows lets its loan go, and what was borrowed through it stays
borrowed (Places and borrows, Chaining). -/
def endLocal (f : Func) (x : Int) : AM Unit := do
  let l ← localAt f x
  if borrows l then
    modify fun s => { s with
      loans := (s.loans.filter (·.key != .holder x.toNat)).map (forget (.holder x.toNat))
      apart := s.apart.filter fun (y, z) => y != x.toNat && z != x.toNat }
  else
    modify fun s =>
      { s with
        loans := s.loans.map fun loan =>
          if loan.ways.any (·.path.path.root == x.toNat) then { loan with stale := true } else loan
        empty := { root := x.toNat, steps := [] } :: s.empty.filter (·.root != x.toNat) }

/-! ## Statements -/

/-- What an rvalue makes, for its destination. -/
inductive AMade
  | value
  | borrow (t : ATarget) (hold : Bool)
  | stands (t : ATarget)
  | changed

/-- What an rvalue does to the places it reads, and what it makes. -/
def rvalue (c : Ctx) (s : Stmt) : AM AMade := do
  let prog := c.prog
  let copyOf (o : Operand) (result : Int) : AM AMade := do
    if o.kind == .copy && isMove prog.types o.type && isMove prog.types result &&
        sameKind prog.types o.type result then
      let t ← resolve c o.place
      read c t
      pure (.borrow t s.flag)
    else
      use c o
      pure .value
  match s.rv with
  | .use => copyOf s.a s.a.type
  | .convert => copyOf s.a (placeType prog c.f s.dest)
  | .unary | .binary | .len | .cap | .decode | .member | .makeSlice => do
    use c s.a
    use c s.b
    pure .value
  | .makeMap => pure .value
  | .window => do
    use c s.a
    use c s.b
    let t ← resolve c s.base
    if s.flag then
      change c t
      pure .changed
    else
      read c t
      if isString prog.types (placeType prog c.f s.base) then pure .value else pure (.borrow t false)
  | .grow => do
    use c s.a
    use c s.b
    change c (← resolve c s.dest)
    pure .changed
  | .append => do
    if s.b.kind == .copy && ((elemType prog.types s.b.type).map (isMove prog.types)).getD false then
      throw .copiedMove
    use c s.b
    use c s.a
    change c (← resolve c s.dest)
    pure .changed
  | .copy => do
    if ((elemType prog.types s.b.type).map (isMove prog.types)).getD false then throw .copiedMove
    useSource c s.b
    let t ← resolve c s.a.place
    mustHold t
    write c (t.elem c.limit)
    pure .value
  | .mapEntry => do
    give c s.a
    let t ← resolve c s.base
    change c (t.elem c.limit)
    pure (.stands (t.elem c.limit))
  | .mapEnd => do
    mustHold (← resolve c s.base)
    pure .value
  | .mapNext => do
    mustHold (← resolve c s.base)
    use c s.a
    use c s.b
    pure .value
  | .mapKey | .mapValue => do
    use c s.a
    let t ← resolve c s.base
    -- A walk over a map reads its keys and its order, not the values it lends: only the
    -- value of an entry is read where it is (Places and borrows, Maps: "`range &m` lends
    -- each entry in place").
    if s.rv == .mapValue && !s.flag then read c t else mustHold t
    if s.flag then pure (.stands (t.elem c.limit)) else
      let mapType := placeType prog c.f s.base
      let copied := if s.rv == .mapKey then keyType prog.types mapType
        else ((elemType prog.types mapType).getD (-1))
      if isMove prog.types copied then throw .copiedMove else pure .value
  | .mapLookup => do
    use c s.a
    read c (← resolve c s.base)
    if isMove prog.types ((elemType prog.types (placeType prog c.f s.base)).getD (-1)) then
      throw .copiedMove
    pure .value
  | .mapTake => do
    use c s.a
    change c ((← resolve c s.base).elem c.limit)
    pure .value
  | .pop => do
    -- A cut of the slice itself, which only a slice that may grow allows and which a `range`
    -- loop over the slice does not go on past (Places and borrows, Slices).
    --
    -- With `flag` it is the turn of a loop that has taken over a slice, an array or a map:
    -- "Each turn gives one element to `v`, which owns it; what is left when the loop is left
    -- early is freed there" (Places and borrows, Slices, and Maps for a key with its value).
    -- The rule is the same. What is left is one value, in a local that the loop owns: it is
    -- changed, and never empty, so it is freed once where the local ends, by whichever way the
    -- loop is left, and what was given away has one owner, the optional that is made here. That
    -- nothing else looks at the local, which would find elements there that are gone, is seen
    -- to by `drainOutside`.
    change c (← resolve c s.base)
    pure .value
  | .build =>
    match s.args.toList.filter fun o => o.kind == .copy && isMove prog.types o.type with
    | [] => do
      s.args.forM (give c)
      pure .value
    | [o] => do
      s.args.forM fun a => if a == o then pure () else give c a
      let t ← resolve c o.place
      read c t
      pure (.borrow t false)
    | _ => throw .copiedMove
  | .tag => do
    read c (← resolve c s.base)
    pure .value
  | .new => do
    give c s.a
    pure .value
  | .replace => do
    give c s.a
    change c (← resolve c s.base)
    pure .value
  | .clone => do
    use c s.a
    pure .value
  | .interface | .as => throw (.outside "an interface value")
  | .share => throw (.outside "what a shared value leads to")
  | .makeChan | .send | .receive | .close | .select | .sent | .received => throw (.outside "a channel")
  | .closure => throw (.outside "a function literal")
  | .defer | .runDefers => throw (.outside "a deferred call")
  | .addr | .data | .offset | .pointee | .read | .rawSlice | .atomic | .extern | .errno =>
    throw (.outside "unsafe code")

/-- What an assignment's destination does with what its rvalue made (Places and borrows,
Dependent locals, `&` and wrapping; Variables that hold dependent values). -/
def store (c : Ctx) (dest : Place) (sp : Option Span := none) : AMade → AM Unit
  | .changed => pure ()
  | made => do
    if dest.global then throw (.outside "a package variable")
    let l ← localAt c.f dest.root
    let whole := dest.proj.isEmpty
    match made with
    | .stands t =>
      if whole && l.ref then bind dest.root.toNat t false sp
      else throw (.malformed "a place stands for a place that is no local")
    | .borrow t hold =>
      if whole && l.dependent && !l.ref then bind dest.root.toNat t hold sp
      else throw .copiedMove
    | _ =>
      if whole && l.dependent && !l.ref then
        bind dest.root.toNat
          { ways := [{ path := { path := { root := dest.root.toNat, steps := [] }, exact := true },
                       through := [] }],
            via := none } false sp
      else write c (← resolve c dest)

/-- Whether two places given to `swap` are one place, not through an index. -/
def onePlace (a b : ATarget) : Bool :=
  a.paths.any fun p => b.paths.any fun q =>
    p.path.overlaps q.path && !(p.exact && q.exact && p.path.steps.contains .elem)

/-- What a statement does. -/
def statement (c : Ctx) (s : Stmt) : AM Unit :=
  match s.kind with
  | .assign => do store c s.dest (some s.span) (← rvalue c s)
  | .print => s.args.forM (use c)
  | .delete => do
    use c s.a
    change c ((← resolve c s.base).elem c.limit)
  | .clear => do change c ((← resolve c s.base).elem c.limit)
  | .borrow => do
    let t ← resolve c s.base
    read c t
    if s.dest.global || !s.dest.proj.isEmpty then
      throw (.malformed "a borrow into a place that is no local")
    let l ← localAt c.f s.dest.root
    if !borrows l then throw (.malformed "a borrow into a local that owns")
    bind s.dest.root.toNat t s.flag (some s.span)
  | .«end» => s.locals.forM (endLocal c.f)
  | .drop => throw (.outside "a drop, which only drop elaboration writes")
  | .swap => do
    let a ← resolve c s.dest
    let b ← resolve c s.base
    if a.paths.any fun p => b.paths.any fun q =>
        p.path.overlaps q.path && (!p.exact || !q.exact || p.path.steps.length != q.path.steps.length)
    then throw .overlap
    if onePlace a b then throw .onePlace
    change c a
    change c b
  | .held => throw (.outside "a place that a call lends")

/-! ## Terminators -/

/-- A summary with no loan made for a call and no way made through one. Every call lets go
of the loans it makes, so none is left when the next call starts. -/
def dropTemps (a : AState) : AState :=
  { a with loans := (a.loans.filter fun l => l.key matches .holder _).map fun l =>
      { l with ways := l.ways.map fun w =>
          { w with through := w.through.filter (· matches .holder _), rel := w.rel.filter (·.1 matches .holder _) } } }

/-- What a call of `callee` does to its arguments, as its signature says (decision 2): what
is lent is lent by loans made for the call, what is lent for writing is written through its
own loan, and every loan made for the call must still be good at the end (Places and
borrows, Liveness and freezing: "What an argument lends stays lent while the arguments after
it are computed"). Whether a place lent for writing is written whole or in its elements is
the machine's own answer (`writesWhole`), also for what a function literal captured: a
`range` loop over a slice or a map goes on past a call of a literal that only assigns an
element or an entry, and not past a call of one that gives the slice or the map another value
(E0809). A function value that is lent to be called (`lentToBeCalled`), or that a literal
captured and only calls, is called, which is a write of the place that holds it (Escape
hatches, The two function types): the function must be allowed to call through that place
(`mayCall`), and the place is changed through the loan made for the argument, as what is
lent for writing is. So one `mutating func` is not lent twice to one call, nor beside
what the call reads or writes (E0814), and a borrow of it that is used afterwards has gone
stale (E0810, E0812). -/
def callArgs (c : Ctx) (callee : Int) (args : Array Arg) : AM Unit := do
  modify dropTemps
  let mut lent : List (Key × Option ATarget) := []
  let mut called : List ATarget := []
  let mut i := 0
  for arg in args do
    match arg.pass with
    | .copy | .move => give c arg.value
    | .lend =>
      if arg.value.kind == .copy then
        let t ← resolve c arg.value.place
        if lentToBeCalled c.prog c.f callee i arg.value then
          if !(t.paths.all fun ap => mayCall c.prog c.f ap.path) then throw .writesLent
          mustHold t
          modify fun s => { s with loans := s.loans.filter (·.key != .temp i) ++
            [{ key := .temp i, ways := t.ways, hold := false, stale := false, absent := false }] }
          lent := lent ++ [(.temp i, none)]
          called := called ++
            [{ ways := t.ways.map fun w => { w with through := .temp i :: w.through }, via := some (.temp i) }]
        else
          read c t
          modify fun s => { s with loans := s.loans.filter (·.key != .temp i) ++
            [{ key := .temp i, ways := t.ways, hold := false, stale := false, absent := false }] }
          lent := lent ++ [(.temp i, none)]
      else use c arg.value
    | .inout =>
      let t ← resolve c arg.value.place
      mustHold t
      modify fun s => { s with loans := s.loans.filter (·.key != .temp i) ++
        [{ key := .temp i, ways := t.ways, hold := false, stale := false, absent := false }] }
      let through : ATarget :=
        { ways := t.ways.map fun w => { w with through := .temp i :: w.through }, via := some (.temp i) }
      if !writesWhole c.prog callee i && isMutating c.prog.types (placeType c.prog c.f arg.value.place) then
        if !(t.paths.all fun ap => mayCall c.prog c.f ap.path) then throw .writesLent
        lent := lent ++ [(.temp i, none)]
        called := called ++ [through]
      else
        lent := lent ++ [(.temp i, some (if writesWhole c.prog callee i then through else through.elem c.limit))]
    | .ref => throw (.outside "a capture")
    i := i + 1
  for (_, written) in lent do
    if let some t := written then write c t
  for t in called do makeStale t
  for (k, _) in lent do
    if ((← get).loans.find? (·.key == k)).any (·.stale) then throw .staleLoan
  modify fun s => { s with loans := s.loans.filter fun l => !lent.any (·.1 == l.key) }

/-- At a return, every result and what every `inout` parameter stands for hold a value
(Memory model, Parameter modes; decision 2: the contract of a call seen from the callee). -/
def returns (f : Func) : AM Unit := do
  let s ← get
  for r in f.results do
    if r < 0 then throw (.malformed "a result that is no local")
    if s.empty.any (·.root == r.toNat) then throw .emptyAtReturn
  for p in f.params do
    let l ← localAt f p
    if l.ref then
      match s.loans.find? (·.key == .holder p.toNat) with
      | none => throw .emptyAtReturn
      | some loan =>
        if loan.absent || s.empty.any (fun e => loan.ways.any fun w => e.overlaps w.path.path) then
          throw .emptyAtReturn

/-- The blocks a terminator leads to, each with the summary it leads there with. -/
abbrev Succs := List (Nat × AState)

/-- The machine goes on at the start of a block. -/
def goTo (b : Int) (s : AState) : Except Rule Succs :=
  if b < 0 then .error (.malformed "a block that does not exist") else .ok [(b.toNat, s)]

/-- Where a panic goes: to the block that unwinds, or out of the function. -/
def unwinds (t : Term) (s : AState) : Except Rule Succs :=
  if t.unwind == 0 then .ok [] else goTo t.unwind s

/-- What a terminator does, and where it may lead. -/
def terminator (c : Ctx) (t : Term) (s : AState) : Except Rule Succs := do
  match t.kind with
  | .goto => goTo t.next s
  | .branch =>
    let (_, s) ← (use c t.a).run s
    return (← goTo t.next s) ++ (← goTo t.other s)
  | .«return» =>
    let _ ← (returns c.f).run s
    return []
  | .call =>
    let (_, s) ← (callArgs c t.func t.args).run s
    let (_, s') ← (t.dests.forM fun d => store c d none .value).run s
    return (← goTo t.next s') ++ (← unwinds t s)
  | .assert =>
    let (_, s) ← (do use c t.x; use c t.y).run s
    return (← goTo t.next s) ++ (← unwinds t s)
  | .panic =>
    let (_, s) ← (use c t.a).run s
    unwinds t s
  | .switch =>
    let (_, s) ← (use c t.a).run s
    t.targets.toList.foldlM (fun acc b => do return acc ++ (← goTo b s)) []
  | .find =>
    let (m, s) ← (do
        let m ← resolve c t.a.place
        read c m
        use c t.x
        pure m).run s
    match t.dests[0]? with
    | none => throw (.malformed "a lookup with no destination")
    | some d =>
      let (_, s') ← (store c d none (.stands (m.elem c.limit))).run s
      return (← goTo t.next s') ++ (← goTo t.other s)
  | .unreachable | .resume | .trap => return []
  | .none => throw (.malformed "a block with no terminator")
  | .callMethod | .is | .compare => throw (.outside "an interface value")
  | .callValue => throw (.outside "a function value")

/-- Statements run from a summary, then a terminator: where they lead. -/
def runList (c : Ctx) (term : Term) : List Stmt → AState → Except Rule Succs
  | [], a => terminator c term a
  | st :: rest, a =>
    match (statement c st).run a with
    | .ok (_, a') => runList c term rest a'
    | .error r => .error r

/-- A block run from a summary: where it leads, or the statement that broke a rule, with
the terminator counted as the statement after the last. It gives the position of what
`runList` refuses, for the message. -/
def runBlock (c : Ctx) (b : Block) (s : AState) : Except (Nat × Rule) Succs := do
  let mut s := s
  let mut i := 0
  for st in b.stmts do
    match (statement c st).run s with
    | .ok (_, s') => s := s'
    | .error r => throw (i, r)
    i := i + 1
  match terminator c b.term s with
  | .ok succ => pure succ
  | .error r => throw (b.stmts.size, r)

/-! ## What the function holds -/

/-- The local a place starts at, if that local borrows. -/
def borrowRoot (f : Func) (p : Place) : Option Nat :=
  if p.global || p.root < 0 then none else
  match f.locals[p.root.toNat]? with
  | some l => if borrows l then some p.root.toNat else none
  | none => none

/-- Whether a local stands for a place. -/
def isRef (f : Func) (d : Nat) : Bool := ((f.locals[d]?).map (·.ref)).getD false

/-- The locals that borrow and that a store of a value into `dest` writes through. -/
def storeWrites (f : Func) (dest : Place) (stands : Bool) : List Nat :=
  match borrowRoot f dest with
  | some d => if !dest.proj.isEmpty || (isRef f d && !stands) then [d] else []
  | none => []

/-- The locals that borrow and that a statement writes through, directly. -/
def stmtWrites (f : Func) (s : Stmt) : List Nat :=
  let rootOf (p : Place) := (borrowRoot f p).toList
  match s.kind with
  | .assign =>
    let stands := s.rv == .mapEntry || ((s.rv == .mapKey || s.rv == .mapValue) && s.flag)
    let dest := if s.rv == .grow || s.rv == .append then rootOf s.dest else storeWrites f s.dest stands
    let other := match s.rv with
      | .copy => rootOf s.a.place
      | .mapEntry | .mapTake | .pop | .replace => rootOf s.base
      | .window => if s.flag then rootOf s.base else []
      | _ => []
    dest ++ other
  | .delete | .clear => rootOf s.base
  | .swap => rootOf s.dest ++ rootOf s.base
  | _ => []

/-- The locals that borrow and that a terminator writes through, directly. A function value
that is lent to be called through a borrow is written through it, since lending it counts as
calling it and a call is a write of the place that holds it (Escape hatches, The two function
types). -/
def termWrites (prog : Program) (f : Func) (t : Term) : List Nat :=
  match t.kind with
  | .call =>
    ((List.range t.args.size).flatMap fun i =>
      match t.args[i]? with
      | some a =>
        if a.pass == .inout ||
            (a.pass == .lend && a.value.kind == .copy && lentToBeCalled prog f t.func i a.value)
        then (borrowRoot f a.value.place).toList else []
      | none => []) ++
      t.dests.toList.flatMap fun d => storeWrites f d false
  | _ => []

/-- Where a statement gives a local a loan, as `store` and the statement `borrow` do, and the
local that borrows which the place it is given starts at, if any: the loan is made through
that local's loan (Places and borrows, Chaining). -/
def bindsOf (prog : Program) (f : Func) (s : Stmt) : Option (Nat × Option Nat) :=
  if s.dest.global || s.dest.root < 0 then none else
  let d := s.dest.root.toNat
  let src (p : Place) := borrowRoot f p
  match s.kind with
  | .borrow => some (d, src s.base)
  | .assign =>
    if !s.dest.proj.isEmpty then none else
    match f.locals[d]? with
    | none => none
    | some l =>
      if l.ref then
        if s.rv == .mapEntry || ((s.rv == .mapKey || s.rv == .mapValue) && s.flag) then
          some (d, src s.base)
        else none
      else if !l.dependent then none
      else match s.rv with
        | .grow | .append => none
        | .window =>
          if s.flag then none
          else if isString prog.types (placeType prog f s.base) then some (d, none)
          else some (d, src s.base)
        | .use | .convert =>
          let result := if s.rv == .use then s.a.type else placeType prog f s.dest
          if s.a.kind == .copy && isMove prog.types s.a.type && isMove prog.types result &&
              sameKind prog.types s.a.type result then some (d, src s.a.place)
          else some (d, none)
        | .mapEntry => some (d, src s.base)
        | .mapKey | .mapValue => some (d, if s.flag then src s.base else none)
        | .build =>
          match s.args.toList.filter fun o => o.kind == .copy && isMove prog.types o.type with
          | [o] => some (d, src o.place)
          | _ => some (d, none)
        | _ => some (d, none)
  | _ => none

/-- For each local that borrows, where the loans it may hold were made, with where the loans
they were made through were made. -/
abbrev Carried := List (Nat × List Site)

/-- What the local `d` carries: none where it has no entry. -/
def Carried.get (m : Carried) (d : Nat) : List Site := ((m.find? (·.1 == d)).map (·.2)).getD []

/-- The local `d` carries `v`, and nothing it carried before. -/
def Carried.put (m : Carried) (d : Nat) (v : List Site) : Carried := (m.filter (·.1 != d)) ++ [(d, v)]

/-- What either carries, for each local. -/
def Carried.join (a b : Carried) : Carried :=
  b.foldl (fun acc (d, v) => acc.put d (union (acc.get d) v)) a

/-- Whether `b` carries, for each local, all that `a` carries. -/
def Carried.le (a b : Carried) : Bool := a.all fun (d, v) => v.all (b.get d).contains

/-- The local `d` is given a loan made at `site`, through the loan of `src`. -/
def Carried.bind (m : Carried) (d : Nat) (site : Site) (src : Option Nat) : Carried :=
  m.put d (union [site] ((src.map m.get).getD []))

/-- A statement run over what the locals carry: the sites it marks, those of every loan it
writes through, and what the locals carry afterwards. -/
def carryStmt (prog : Program) (f : Func) (m : Carried) (s : Stmt) : List Site × Carried :=
  let marks := (stmtWrites f s).foldl (fun acc d => union acc (m.get d)) []
  let m := match s.kind with
    | .«end» => s.locals.foldl (fun m x => if x < 0 then m else m.put x.toNat []) m
    | _ => match bindsOf prog f s with
      | some (d, src) => m.bind d (.stmt d s.span) src
      | none => m
  (marks, m)

/-- A terminator run over what the locals carry: the sites it marks, and the blocks it leads
to, each with what the locals carry there. -/
def carryTerm (prog : Program) (f : Func) (m : Carried) (t : Term) : List Site × List (Int × Carried) :=
  let marks := (termWrites prog f t).foldl (fun acc d => union acc (m.get d)) []
  let whole (p : Place) : Option Nat :=
    if p.global || p.root < 0 || !p.proj.isEmpty then none else some p.root.toNat
  let dependentOf (d : Nat) : Bool := ((f.locals[d]?).map fun l => l.dependent && !l.ref).getD false
  let refOf (d : Nat) : Bool := ((f.locals[d]?).map (·.ref)).getD false
  let unw : List (Int × Carried) := if t.unwind == 0 then [] else [(t.unwind, m)]
  let next : List (Int × Carried) := match t.kind with
    | .goto => [(t.next, m)]
    | .branch => [(t.next, m), (t.other, m)]
    | .call =>
      let m' := t.dests.foldl (fun m p => match whole p with
        | some d => if dependentOf d then m.bind d (.other d) none else m
        | none => m) m
      (t.next, m') :: unw
    | .assert => (t.next, m) :: unw
    | .panic => unw
    | .switch => t.targets.toList.map fun b => (b, m)
    | .find =>
      let m' := match t.dests[0]?.bind whole with
        | some d => if refOf d then m.bind d (.other d) (borrowRoot f t.a.place) else m
        | none => m
      [(t.next, m'), (t.other, m)]
    | _ => []
  (marks, next)

/-- Where the loans that are held for writing are made: those the function writes through, on
some path, while their locals hold them, and those a loan it writes through was made through
(Places and borrows, What a place yields: a borrow "is read only unless the function writes
through it while it holds that place, itself or through a borrow or a window made from it
then ... This is decided for each place the variable is given, and a write that may happen on
some path counts"; Variables that hold dependent values, the same for each window a variable
is given). Found by running the blocks over what the locals carry until nothing changes. -/
def marked (prog : Program) (f : Func) : List Site :=
  let n := f.blocks.size
  if n == 0 then [] else
  let entry : Carried := (List.range f.locals.size).filterMap fun i =>
    match f.locals[i]? with
    | some l => if l.kind == .param && borrows l then some (i, [Site.other i]) else none
    | none => none
  let rec loop : Nat → Array (Option Carried) → List Nat → List Site → List Site
    | 0, _, _, marks => marks
    | _, _, [], marks => marks
    | fuel + 1, ann, b :: rest, marks =>
      match f.blocks[b]?, ann[b]?.getD none with
      | some blk, some m =>
        let (marks, m) := blk.stmts.foldl (fun (acc : List Site × Carried) st =>
          let (mk, m') := carryStmt prog f acc.2 st
          (union acc.1 mk, m')) (marks, m)
        let (mk, succs) := carryTerm prog f m blk.term
        let marks := union marks mk
        let (ann, work) := succs.foldl (fun (acc : Array (Option Carried) × List Nat) (b', m') =>
          let (ann, work) := acc
          if b' < 0 || b'.toNat ≥ n then (ann, work) else
          let i := b'.toNat
          match ann[i]?.getD none with
          | some old =>
            if m'.le old then (ann, work)
            else (ann.set! i (some (old.join m')), if work.contains i then work else work ++ [i])
          | none => (ann.set! i (some m'), if work.contains i then work else work ++ [i])) (ann, rest)
        loop fuel ann work marks
      | _, _ => loop fuel ann rest marks
  loop (n * 64 + 256) ((Array.replicate n none).set! 0 (some entry)) [0] []

/-! ## Which locals are still used -/

/-- The locals that borrow and whose loan a statement uses, or may use, and the local whose loan
it replaces, if any. -/
def stmtUses (prog : Program) (f : Func) (s : Stmt) : List Nat × List Nat :=
  let given := ((bindsOf prog f s).map (·.1)).toList
  let dest := if given.isEmpty then [s.dest] else []
  let used := ([s.base, s.a.place, s.b.place] ++ dest ++ s.args.toList.map (·.place)).filterMap (borrowRoot f)
  (used, given ++ if s.kind == .«end» then s.locals.toList.map (·.toNat) else [])

/-- The locals that borrow and whose loan a terminator uses, or may use: at a return those of
the parameters, which `returns` asks for. -/
def termUses (f : Func) (t : Term) : List Nat :=
  if t.kind == .«return» then f.params.toList.map (·.toNat)
  else ([t.a.place, t.x.place, t.y.place] ++ t.args.toList.map (·.value.place) ++ t.dests.toList).filterMap (borrowRoot f)

/-- For each block, the locals whose loan may be used after it starts, before they are given
another one or end: found from the blocks it leads to, round by round, until nothing changes. The
search for summaries tells paths apart by them (`AState.sameShape`). Nothing rests on it: what
the search finds is checked by `closed`. -/
def liveAt (prog : Program) (f : Func) : Array (List Nat) :=
  let before (live : Array (List Nat)) (b : Block) : List Nat :=
    let after := (carryTerm prog f [] b.term).2.foldl (fun acc (b', _) => union acc (live[b'.toNat]?.getD [])) (termUses f b.term)
    b.stmts.foldr (fun s acc =>
      let (used, given) := stmtUses prog f s
      union (acc.filter fun d => !given.contains d) used) after
  let rec rounds : Nat → Array (List Nat) → Array (List Nat)
    | 0, live => live
    | n + 1, live =>
      -- From the last block to the first, since most blocks lead to later ones.
      let next := (List.range f.blocks.size).foldr (fun i live =>
        match f.blocks[i]? with
        | some b => live.set! i (union (live[i]?.getD []) (before live b))
        | none => live) live
      if (List.range f.blocks.size).all fun i => (next[i]?.getD []).length == (live[i]?.getD []).length then next
      else rounds n next
  rounds (f.blocks.size + 1) (Array.replicate f.blocks.size [])

/-- The locals the places of a list start at, with the locals that index them. -/
def placeLocals (ps : List Place) : List Nat :=
  ps.foldl (fun acc p =>
    let steps := (p.proj.toList.filter fun step => step.kind == .index && step.loc ≥ 0).map (·.loc.toNat)
    union acc (if p.global || p.root < 0 then steps else p.root.toNat :: steps)) []

/-- For each block, the locals that the block or a block it leads to names, other than to end
their scope: a place a statement or a terminator reads, writes, borrows or lends, an index,
and at a return the parameters and the results, which `returns` asks for. A local that is
named nowhere from a block on is asked for there or later only through a loan that reaches
it, so the search for summaries tells paths apart by the named locals and by what the loans
that matter reach (`AState.sameShape`). Nothing rests on it: what the search finds is checked
by `closed`. -/
def namedAt (prog : Program) (f : Func) : Array (List Nat) :=
  let inBlock (b : Block) : List Nat :=
    let stmts := b.stmts.foldl (fun acc s =>
      union acc (placeLocals ([s.dest, s.base, s.a.place, s.b.place] ++ s.args.toList.map (·.place)))) []
    let t := b.term
    let term := placeLocals ([t.a.place, t.x.place, t.y.place] ++ t.args.toList.map (·.value.place) ++ t.dests.toList)
    union (union stmts term)
      (if t.kind == .«return» then (f.params.toList ++ f.results.toList).filterMap fun d =>
        if d < 0 then none else some d.toNat else [])
  let own := f.blocks.map inBlock
  let rec rounds : Nat → Array (List Nat) → Array (List Nat)
    | 0, named => named
    | n + 1, named =>
      let next := (List.range f.blocks.size).foldr (fun i named =>
        match f.blocks[i]? with
        | some b => named.set! i ((carryTerm prog f [] b.term).2.foldl
            (fun acc (b', _) => union acc (named[b'.toNat]?.getD [])) (named[i]?.getD []))
        | none => named) named
      if (List.range f.blocks.size).all fun i => (next[i]?.getD []).length == (named[i]?.getD []).length then next
      else rounds n next
  rounds (f.blocks.size + 1) own

/-! ## What part 1 leaves out -/

/-- What a place uses that part 1 leaves out. -/
def placeOutside (p : Place) : Option String :=
  if p.global then some "a package variable"
  else if p.proj.any (·.kind == .concrete) then some "what an interface value holds"
  else if p.proj.any (·.kind == .lent) then some "a place that a call lends"
  else if p.proj.any (·.kind == .shared) then some "what a shared value leads to"
  else none

/-- What a statement uses that part 1 leaves out. -/
def stmtOutside (s : Stmt) : Option String :=
  if s.kind == .drop then some "a drop, which only drop elaboration writes" else
  if s.kind == .held then some "a place that a call lends" else
  let byKind : Option String := if s.kind != .assign then none else
    match s.rv with
    | .interface | .as => some "an interface value"
    | .share => some "what a shared value leads to"
    | .makeChan | .send | .receive | .close | .select | .sent | .received => some "a channel"
    | .closure => some "a function literal"
    | .defer | .runDefers => some "a deferred call"
    | .addr | .data | .offset | .pointee | .read | .rawSlice | .atomic | .extern | .errno =>
      some "unsafe code"
    | _ => none
  byKind <|> ([s.dest, s.base, s.a.place, s.b.place] ++ s.args.toList.map (·.place)).findSome? placeOutside

/-- What a terminator uses that part 1 leaves out. -/
def termOutside (t : Term) : Option String :=
  let byKind : Option String := match t.kind with
    | .callMethod | .is | .compare => some "an interface value"
    | .callValue => some "a function value"
    | _ => if t.args.any (·.pass == .ref) then some "a capture" else none
  byKind <|> ([t.a.place, t.x.place, t.y.place] ++ t.args.toList.map (·.value.place) ++ t.dests.toList).findSome? placeOutside

/-- Whether a place starts at a local in which a loop owns what it goes through, which MIR
marks with `drain`. -/
def drained (f : Func) (p : Place) : Bool :=
  !p.global && 0 ≤ p.root && (f.locals[p.root.toNat]?).any (·.drain)

/-- The places that operands read or move out of. -/
def operandPlaces (os : List Operand) : List Place :=
  (os.filter fun o => o.kind == .copy || o.kind == .move).map (·.place)

/-- The places that a statement names. Every statement has every field, and a place that its
kind has no use for starts at the local `0` and names nothing, so it is left out. -/
def stmtPlaces (s : Stmt) : List Place :=
  let dest := match s.kind with
    | .print | .delete | .clear | .«end» | .drop => []
    | _ => [s.dest]
  let base := match s.kind, s.rv with
    | .print, _ | .«end», _ => []
    | .assign, .window | .assign, .mapEntry | .assign, .mapEnd | .assign, .mapNext
    | .assign, .mapKey | .assign, .mapValue | .assign, .mapLookup | .assign, .mapTake
    | .assign, .pop | .assign, .tag | .assign, .replace | .assign, .addr => [s.base]
    | .assign, _ => []
    | _, _ => [s.base]
  dest ++ base ++ operandPlaces (s.a :: s.b :: s.args.toList)

/-- The places that a terminator names. -/
def termPlaces (t : Term) : List Place :=
  t.dests.toList ++ operandPlaces (t.a :: t.x :: t.y :: t.args.toList.map (·.value))

/-- Whether a function uses what a loop has taken over in a way that the model has no words
for. How many elements the loop has given away is not known to the model. To it the local
with the mark `drain` holds one value, what is left there, which is right for the loop: it takes
the first element that is left, and frees the rest where the local ends (see `rvalue`, at
`pop`). It is not right for anything else that names the local, since the elements that are
gone would be found there still. So the local is an owner that the compiler made, is given its
value by a move, and is named by nothing else than the `pop` with `flag` and the end of its
scope, which is how MIR defines the mark; and no other place is given away in that way. A
function that does not keep to it is left out. -/
def drainOutside (f : Func) : Option String :=
  let whole (p : Place) : Bool := drained f p && p.proj.isEmpty
  let fits (s : Stmt) : Bool :=
    if s.kind == .assign && s.rv == .pop && s.flag then whole s.base && !drained f s.dest
    else if s.kind == .assign && s.rv == .use && s.a.kind == .move && whole s.dest then
      !drained f s.a.place
    else !(stmtPlaces s).any (drained f)
  if (f.locals.all fun l => !l.drain || (l.kind == .temp && !borrows l)) &&
      f.blocks.all fun b => b.stmts.all fits && !(termPlaces b.term).any (drained f)
  then none
  else some "what a loop has taken over, used by something else than the loop"

/-- What a function uses that part 1 leaves out, anywhere in it (decision 3). -/
def outsideOf (prog : Program) (f : Func) : Option String :=
  outsideFunc prog f <|>
    (f.blocks.toList.findSome? fun b =>
      b.stmts.toList.findSome? stmtOutside <|> termOutside b.term) <|>
    drainOutside f

/-! ## The two parts -/

/-- The summary of the state a run starts in, which is exactly that state (`initial`). -/
def start (f : Func) : AState :=
  let ids := List.range f.locals.size
  let param (i : Nat) := ((f.locals[i]?).map (·.kind == .param)).getD false
  let borrowing (i : Nat) := ((f.locals[i]?).map borrows).getD false
  { empty := (ids.filter fun i => !param i && !borrowing i).map fun i => { root := i, steps := [] }
    loans := (ids.filter fun i => param i && borrowing i).map fun i =>
      { key := .holder i,
        ways := [{ path := { path := { root := i, steps := [] }, exact := true }, through := [], sites := [.other i] }],
        hold := false, stale := false, absent := false } }

/-- What the checker knows of a function before it checks it. -/
def context (prog : Program) (f : Func) : Ctx :=
  let longest := f.blocks.foldl (fun n b => b.stmts.foldl (fun n s =>
    max n (max s.dest.proj.size (max s.base.proj.size (max s.a.place.proj.size s.b.place.proj.size)))) n) 0
  { prog := prog, f := f, marked := marked prog f, limit := longest + 16 }

/-- The first part: summaries for the entry of every block that a run may reach, found by
running each summary of a block and adding where it leads to the summaries there
(`addSummary`) until nothing changes, or until `fuel` runs out. A block that no run reaches
has none. -/
def analyze (c : Ctx) (fuel : Nat) : Array (List AState) :=
  let n := c.f.blocks.size
  if n == 0 then #[] else
  loop (liveAt c.prog c.f) (namedAt c.prog c.f) fuel ((Array.replicate n []).set! 0 [start c.f]) [0]
where
  loop (live named : Array (List Nat)) : Nat → Array (List AState) → List Nat → Array (List AState)
    | 0, ann, _ => ann
    | _, ann, [] => ann
    | fuel + 1, ann, b :: rest =>
      match c.f.blocks[b]? with
      | none => loop live named fuel ann rest
      | some blk =>
        let succs := (ann[b]?.getD []).foldl (fun acc s =>
          match runBlock c blk s with
          | .error _ => acc
          | .ok succs => acc ++ succs) []
        let (ann, work) := succs.foldl (fun (acc : Array (List AState) × List Nat) (b', s') =>
          let (ann, work) := acc
          match ann[b']? with
          | some as =>
            let (as', changed) := addSummary (live[b']?.getD []) (named[b']?.getD []) as s'
            if changed then (ann.set! b' as', if work.contains b' then work else work ++ [b'])
            else (ann, work)
          | none => (ann, work)) (ann, rest)
        loop live named fuel ann work

/-- Whether every block a summary leads to exists and has a summary that stands for it. -/
def within (c : Ctx) (ann : Array (List AState)) (succs : Succs) : Bool :=
  succs.all fun (b, a) => b < c.f.blocks.size && ((ann[b]?.getD []).any fun a' => a.le a')

/-- Whether a block passes from each of its summaries: every statement and the terminator
pass their rules, and where the block leads lies within the summaries. -/
def blockClosed (c : Ctx) (ann : Array (List AState)) (i : Nat) : Bool :=
  match c.f.blocks[i]? with
  | some blk => (ann[i]?.getD []).all fun a =>
    match runList c blk.term blk.stmts.toList a with
    | .ok succs => within c ann succs
    | .error _ => false
  | none => true

/-- The second part: a summary of the entry stands for the state a run starts in, and
every block passes from its summaries. -/
def closed (c : Ctx) (ann : Array (List AState)) : Bool :=
  0 < c.f.blocks.size &&
    ((ann[0]?.getD []).any fun a => (start c.f).le a) &&
    (List.range c.f.blocks.size).all (blockClosed c ann)

/-- Where the second part fails: the block, the statement and the rule, for the message. -/
def check (c : Ctx) (ann : Array (List AState)) : Except (Nat × Nat × Rule) Unit := do
  if c.f.blocks.size == 0 then throw (0, 0, .malformed "a function with no blocks")
  if !((ann[0]?.getD []).any fun a => (start c.f).le a) then throw (0, 0, .unsettled)
  for i in [0:c.f.blocks.size] do
    match c.f.blocks[i]? with
    | some blk =>
      for s in ann[i]?.getD [] do
        match runBlock c blk s with
        | .error (j, r) => throw (i, j, r)
        | .ok succs =>
          for (b', s') in succs do
            if !((ann[b']?.getD []).any fun s'' => s'.le s'') then throw (i, blk.stmts.size, .unsettled)
    | none => pure ()

/-- The checker's verdict on a function. -/
inductive Verdict
  | accept
  | reject (rule : Rule) (block index : Nat)
  | outside (what : String)
  deriving Repr, Inhabited

/-- How many blocks the first part may take from its list of work. -/
def fuel (c : Ctx) : Nat := c.f.blocks.size * 64 * maxSummaries + 256

/-- The verdict on one function of a program. It accepts exactly where the second part
passes on what the first found; otherwise `check` says where it does not. -/
def verdict (prog : Program) (f : Func) : Verdict :=
  match outsideOf prog f with
  | some what => .outside what
  | none =>
    let c := context prog f
    let ann := analyze c (fuel c)
    if closed c ann then .accept
    else match check c ann with
      | .error (_, _, .outside what) => .outside what
      | .error (b, i, r) => .reject r b i
      | .ok () => .reject .unsettled 0 0

/-- Whether the checker accepts a function. The theorem of part 1 is `Sound accepts`. -/
def accepts (prog : Program) (f : Func) : Bool :=
  match verdict prog f with
  | .accept => true
  | _ => false

/-- The name of a rule, as the oracle prints it. -/
def Rule.name : Rule → String
  | .noValue => "no value"
  | .staleLoan => "stale loan"
  | .copiedMove => "copied move"
  | .leftEmpty => "left empty"
  | .writesLent => "writes lent"
  | .emptyAtReturn => "empty at return"
  | .overlap => "overlap"
  | .onePlace => "one place"
  | .unsettled => "unsettled"
  | .outside what => s!"outside: {what}"
  | .malformed what => s!"malformed: {what}"

end CbModel.Checker
