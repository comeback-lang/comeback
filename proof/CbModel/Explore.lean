import CbModel.Statement

/-!
# Exploring the runs of the machine

A tool for whoever works on the model, not part of what it proves: it runs the machine of
`Statement.lean` on one function along its paths, depth first, and stops at the first error
it meets. The runs of a function with a loop have no end, so each path enters a block at
most a few times, and the search takes at most a number of steps in all. An error found
is an error of a real run of the machine; no error found means none within those bounds.
-/

namespace CbModel.Explore

open CbModel CbModel.Mir

/-- An error, and where the run met it. -/
structure Found where
  error : Error
  block : Nat
  index : Nat
  depth : Nat
  deriving Repr

/-- What the search found. -/
inductive Outcome
  /-- No error. `bounded` says whether a bound cut the search short. -/
  | clean (bounded : Bool) (steps : Nat)
  | failed (found : Found)
  deriving Repr

/-- One path being explored: its state, the blocks it entered, and its length. -/
structure Path where
  state : State
  entered : List Nat
  depth : Nat

def firstError : List Next → Option Error
  | [] => none
  | .fail e :: _ => some e
  | _ :: rest => firstError rest

/-- Runs the machine on `f` along its paths, each entering a block at most `visits` times,
for at most `budget` steps. -/
def explore (prog : Program) (f : Func) (budget visits : Nat) : Outcome :=
  go budget [{ state := initial f, entered := [0], depth := 0 }] 0 false
where
  go : Nat → List Path → Nat → Bool → Outcome
    | _, [], steps, bounded => .clean bounded steps
    | 0, _, steps, _ => .clean true steps
    | fuel + 1, p :: rest, steps, bounded =>
      let nexts := step prog f p.state
      match firstError nexts with
      | some e => .failed { error := e, block := p.state.block, index := p.state.index, depth := p.depth }
      | none =>
        let succ := nexts.filterMap fun | .go s => some s | _ => none
        let fresh := succ.filter fun s => s.index != 0 || p.entered.count s.block < visits
        let paths := fresh.map fun s =>
          { state := s, depth := p.depth + 1,
            entered := if s.index == 0 then s.block :: p.entered else p.entered : Path }
        go fuel (paths ++ rest) (steps + 1) (bounded || fresh.length < succ.length)

/-- The name of an error, as the report prints it. -/
def Error.name : Error → String
  | .noValue => "no value"
  | .staleLoan => "stale loan"
  | .copiedMove => "copied move"
  | .leftEmpty => "left empty"
  | .writesLent => "writes lent"
  | .emptyAtReturn => "empty at return"
  | .overlap => "overlap"
  | .outside what => s!"outside: {what}"
  | .malformed what => s!"malformed: {what}"

end CbModel.Explore
