import CbModel.Format
import CbModel.Mir
import CbModel.Codec
import CbModel.Statement
import CbModel.Checker
import CbModel.Proof.Monad
import CbModel.Proof.Paths
import CbModel.Proof.Relation
import CbModel.Proof.Places
import CbModel.Proof.Statements
import CbModel.Proof.Calls
import CbModel.Proof.Terminators
import CbModel.Proof.Sound

/-!
# The model of comeback's ownership rules

A model of the ownership rules of the specification (sections Memory model and Places and
borrows), with a theorem: no function its checker accepts ever reads or moves a place that
holds no value, uses a loan that has gone stale, copies a value of a move type, or returns
without a value in an `inout` parameter or a result. The model reads the MIR that `cb`
lowers a program to, before drop elaboration, and gives a verdict for each function; a test
of the compiler compares those verdicts with the ones of `cb`'s own ownership checker.

The model is written from the specification and the definition of MIR, never from the
checker it is compared with: two nets are independent only where they share no assumption.
-/
