# The model of comeback's ownership rules

This directory holds a model of comeback's ownership rules in Lean 4, a proof that the
model's checker is sound, and the command `cbmodel`, which runs the model over the MIR that
`cb` writes so that CI can compare the two checkers on every change. It uses Lean and Lean's
own library and nothing else.

Nothing else in the repository needs it. Building `cb` needs Go and clang, and `just check`,
`just sanitize` and `just wasi` never touch Lean.

## What is proven

The model covers comeback's sequential safe code, at the level the ownership checker
judges: MIR before drop elaboration. It has three parts.

* **The statement**, `CbModel/Statement.lean`: which types are copy types and which are
  move types, a machine that runs the MIR of one function, what counts as an error of that
  machine, and the theorem `Sound`. It is written from the specification, and it is the
  only file that has to be read and trusted.
* **The checker**, `CbModel/Checker.lean`: the model's own ownership checker, written rule
  by rule from the specification, each rule citing the paragraph it follows.
* **The proof**, `CbModel/Proof/`, of `Sound Checker.accepts`: for every program, no run of
  the machine on a function the checker accepts meets an error.

The machine does not compute values: a branch goes either way and a call returns or
unwinds, so its runs cover every path of the function. Its errors are a place without a
value that is read, moved, borrowed or changed; a loan used after a write, a move or the end
of what it borrows made it stale; a value of a move type copied to a second owner; a value
moved out of a place that must keep one; a write to what the caller lent for reading; a
result or an `inout` parameter without a value at a return; and `swap` of a place with a
part of it. A function that uses what the model leaves out is an error too, so the checker
must refuse it and the theorem cannot hold by leaving it out.

What is not proven:

* Three rules of `cb` are stricter than memory safety: nothing reads a place while a borrow
  that is written through holds it (E0812); a borrow made from another keeps that one in
  use, with all it reaches, while the borrow lives (Chaining: E0810, E0812); and `swap` is
  not given one place twice (E0814). The checker keeps them, since `cb` does, and the
  comparison with `cb` checks them; the proof does not need them.
* The first part of the checker, which finds a summary for each block, needs no proof: the
  checker accepts only summaries that its second part shows to be closed, and only that
  part is proven.
* Function values and closures, deferred calls, interface values, package variables,
  `unsafe`, and what panics and `recover` add to MIR are out of scope for now: the model
  calls a function that uses them out of scope, and says why. Drop elaboration, the frees
  and drop flags it writes, is a later part.
* What a function literal does to what it captured. A function that calls a literal where it is
  written is in scope, and the literal itself is not. The model goes by the marks of MIR: which
  of the captured places the call is lent for writing, and which slice, map or function value
  among them the literal gives another value. That the literal does no more than its marks say
  is taken as given. MIR has no such mark for an optional of a function, so a function that was
  lent one to call, and hands it on to such a literal, is out of scope.
* A place that a call lends is out of scope too: a function with a `from` clause that returns
  a borrow of a place of its parameter, and every function that calls one. The other
  functions of such a program are judged as those of any program are.
* What a shared value leads to is out of scope: a function that makes one, or that reads the
  value behind one. A function that only copies and passes on shared values is in scope.
* What is done with a channel is out of scope: a function that makes or closes one, sends on
  one, receives from one or selects among several. A function that only copies and passes on
  channels is in scope.
* Two parts of one slice or array count as the same memory for the model, which computes no
  index. A function that `cb` accepts because the brackets show that two parts share nothing,
  as `xs[:i]` and `xs[i:]` do, is refused by the model's checker, and the comparison counts it
  as out of scope.
* What a loop takes over, the `s` of `range s` where the elements are of a move type, is in
  scope as long as only the loop uses it. How many elements the loop has given away is not known
  to the model, so a function that uses what is left there in any other way is out of scope. The
  definition of MIR rules such a function out.
* `cb`'s own code. The model is proven, and the compiler is tested against it.

`Axioms.lean` checks that every declaration of the library rests on Lean's own three
axioms and nothing else: a `sorry`, an axiom of our own or a proof by `native_decide` fails
it. It also fails unless the theorem is proven exactly as `Statement.lean` states it.

## How `cb` is tested against it

`tests/proof_test.go` lowers every program of the test corpus, the programs that must run,
the programs of `tests/mir` and the cases the ownership checker must reject, and writes
the MIR each function gives the ownership checker in the JSON form of `mir.JSON`.

* **The round trip.** `cbmodel roundtrip` reads each program into the model's own MIR and
  writes it back; the JSON must come back unchanged. The reader refuses a missing field or a
  name it does not know, so a change to MIR that the model does not follow fails here.
* **The oracle.** `cbmodel check` gives the model's verdict on each function, and the test
  compares it with `cb`'s. Every function on which they disagree fails the test, with both
  reasons. A disagreement is closed as a fault of `cb`, a fault of the model, or a question
  the specification does not answer, which goes to the language designer.
* **The mutants.** `tests/proof_mutants_test.go` changes the programs of the corpus one
  thing at a time (it leaves a statement out, swaps two, repeats one, turns a borrow into a
  move, and so on) and gives every mutant that lowers to both checkers. CI judges 2000
  mutants with a fixed seed.

## Running it

Install [elan](https://github.com/leanprover/elan); it reads the version of Lean from
`lean-toolchain`. Then, from the root of the repository:

```
just proof                              # builds the model, which checks every proof, then the axioms
just proof-oracle                       # the round trip, the oracle and 2000 mutants
just proof-oracle n=20000 seed=7        # more mutants, or others
```

Without `lake` on the path both recipes skip with a message; `CB_PROOF=required` makes them
fail instead, as CI does. In this directory, `lake build` builds the library and
`lake build cbmodel` the command; the second is not part of the first.

`cbmodel` also runs on its own, on JSON files of MIR or directories of them:

```
cbmodel roundtrip PATH...   # read and write back, and compare
cbmodel check PATH...       # the checker's verdict on each function
cbmodel explore PATH...     # run the machine down the paths of each function, within bounds
```

## Changing it

* A change to `Statement.lean` changes what is promised, and needs the language designer's
  approval before it is merged.
* A change to MIR or to its JSON form changes `mir.JSONVersion` and the reader in
  `CbModel/Codec.lean` together; the round trip shows what is missing.
* A change to the ownership checker of `cb` shows in the oracle. Where the model's checker
  changes with it, the proof must still go through.
* The checker is written from the specification, never from `internal/own`, so that the two
  checkers stay independent: a mistake they shared would pass both.
