import Lean
import CbModel

/-!
# The axioms the model rests on

`just proof` runs this file once the library is built. It takes every declaration of the
library `CbModel`, finds every axiom the declaration depends on, and fails on any but Lean's
own three. A `sorry` is the axiom `sorryAx`, a proof by `native_decide` rests on
`Lean.ofReduceBool`, and an axiom that the library declares depends on itself, so each of
them fails the check.
-/

open Lean Elab Command

/-- The axioms that a declaration of the model may depend on: Lean's own three. -/
def allowedAxioms : List Name := [``propext, ``Classical.choice, ``Quot.sound]

run_cmd do
  let env ← getEnv
  let mut checked : Nat := 0
  let mut used : Array Name := #[]
  let mut refused : Array String := #[]
  for i in [0:env.header.moduleNames.size] do
    let module := env.header.moduleNames[i]!
    unless (`CbModel).isPrefixOf module do continue
    for decl in env.header.moduleData[i]!.constNames do
      checked := checked + 1
      for ax in ← collectAxioms decl do
        unless used.contains ax do used := used.push ax
        unless allowedAxioms.contains ax do
          refused := refused.push s!"{decl} depends on {ax}"
  unless refused.isEmpty do
    throwError m!"the model rests on axioms beyond Lean's three:\n{String.intercalate "\n" refused.toList}"
  let names := used.toList.map toString
  let shown := if names.isEmpty then "none" else String.intercalate ", " names
  logInfo m!"{checked} declarations of CbModel checked; the axioms they rest on: {shown}"

/-- The theorem of part 1, as `Statement.lean` states it: this fails where the proof is
missing or proves something else. -/
example : CbModel.Sound CbModel.Checker.accepts := CbModel.Proof.sound
