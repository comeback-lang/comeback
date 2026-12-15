import CbModel
import CbModel.Explore

/-!
# cbmodel

The model of comeback's ownership rules as a command.

    cbmodel roundtrip PATH...
    cbmodel check PATH...
    cbmodel explore PATH...

`roundtrip` reads each program, a JSON file of MIR as `cb` writes it, into the model's MIR, writes that
back as JSON, and checks that the two are the same JSON value. A directory stands for the
`.json` files in it. The exit status is 0 when every program comes back unchanged, and 1
otherwise, with a line for each program that did not and what was wrong there.

`check` gives the verdict of the model's checker (`CbModel.Checker`) on each function of
each program, one line a function with its fields separated by tabs: the file, the index of
the function in the program, its name, and `accept`, `reject` with the rule, the block and
the statement, or `outside` with what part 1 leaves out.

`explore` runs the machine of the statement on each function of each program, along its
paths within bounds (`CbModel.Explore`), and prints one line a function, its fields
separated by tabs: the file, the function, and `clean`, `bounded`, `outside` with what is
left out, or `fails` with the block, the statement and the error.
-/

open Lean (Json)
open CbModel

/-- The files a path stands for: the path itself, or the `.json` files of a directory in
the order of their names. -/
def programFiles (path : System.FilePath) : IO (Array System.FilePath) := do
  if ← path.isDir then
    let entries ← path.readDir
    let files := entries.filter (·.fileName.endsWith ".json") |>.map (·.path)
    return files.qsort (·.toString < ·.toString)
  return #[path]

/-- Where two JSON values first differ, as a path, with what each holds there. -/
partial def difference (path : String) (a b : Json) : String :=
  let here := if path.isEmpty then "the top" else path
  match a, b with
  | .obj x, .obj y =>
    let xs := x.toList
    let ys := y.toList
    match xs.find? (fun (k, _) => !(ys.any (·.1 == k))) with
    | some (k, _) => s!"{here}: the field \"{k}\" is not written back"
    | none =>
      match ys.find? (fun (k, _) => !(xs.any (·.1 == k))) with
      | some (k, _) => s!"{here}: the field \"{k}\" is written back but was not read"
      | none =>
        match xs.find? (fun (k, v) => ys.any (fun (k', v') => k == k' && v.compress != v'.compress)) with
        | some (k, v) =>
          match ys.find? (·.1 == k) with
          | some (_, v') => difference (if path.isEmpty then k else s!"{path}.{k}") v v'
          | none => s!"{here}: no difference found"
        | none => s!"{here}: no difference found"
  | .arr x, .arr y =>
    if x.size != y.size then
      s!"{here}: {x.size} items are read and {y.size} written back"
    else
      match (List.range x.size).find? (fun i => x[i]!.compress != y[i]!.compress) with
      | some i => difference s!"{path}[{i}]" x[i]! y[i]!
      | none => s!"{here}: no difference found"
  | _, _ => s!"{here}: {a.compress} is read and {b.compress} written back"

/-- What one program held, counted. -/
structure Counts where
  programs : Nat := 0
  funcs : Nat := 0
  blocks : Nat := 0
  stmts : Nat := 0

/-- Reads one program and writes it back. The result is what was wrong, or the program's
counts when it came back unchanged. -/
def roundTrip (path : System.FilePath) : IO (Except String Counts) := do
  let text ← IO.FS.readFile path
  match Json.parse text with
  | .error e => return .error s!"not JSON: {e}"
  | .ok j =>
    match Codec.readProgram j with
    | .error p => return .error p.render
    | .ok prog =>
      let back := Codec.writeProgram prog
      if back.compress != j.compress then
        return .error (difference "" j back)
      let blocks := prog.funcs.foldl (· + ·.blocks.size) 0
      let stmts := prog.funcs.foldl (fun n f => f.blocks.foldl (· + ·.stmts.size) n) 0
      return .ok { programs := 1, funcs := prog.funcs.size, blocks, stmts }

def roundTripAll (paths : List String) : IO UInt32 := do
  if paths.isEmpty then
    IO.eprintln "cbmodel roundtrip: name the JSON files of MIR, or directories of them"
    return 2
  let mut total : Counts := {}
  let mut failed := 0
  for p in paths do
    for file in ← programFiles p do
      match ← roundTrip file with
      | .ok c =>
        total := { programs := total.programs + c.programs, funcs := total.funcs + c.funcs,
                   blocks := total.blocks + c.blocks, stmts := total.stmts + c.stmts }
      | .error e =>
        failed := failed + 1
        IO.eprintln s!"{file}: {e}"
  if failed > 0 then
    IO.eprintln s!"cbmodel roundtrip: {failed} programs did not come back unchanged; {total.programs} did"
    return 1
  IO.println s!"cbmodel roundtrip: {total.programs} programs came back unchanged: {total.funcs} functions, {total.blocks} blocks, {total.stmts} statements"
  return 0

/-- Reads a program from a JSON file of MIR. -/
def readFile (file : System.FilePath) : IO Mir.Program := do
  let text ← IO.FS.readFile file
  match Json.parse text with
  | .error e => throw (IO.userError s!"{file}: not JSON: {e}")
  | .ok j => match Codec.readProgram j with
    | .error e => throw (IO.userError s!"{file}: {e.render}")
    | .ok prog => pure prog

def checkAll (paths : List String) : IO UInt32 := do
  if paths.isEmpty then
    IO.eprintln "cbmodel check: name the JSON files of MIR, or directories of them"
    return 2
  for p in paths do
    for file in ← programFiles p do
      let prog ← readFile file
      let mut i := 0
      for f in prog.funcs do
        let line := match Checker.verdict prog f with
          | .accept => "accept"
          | .reject r b j => s!"reject\t{Checker.Rule.name r}\tb{b}.{j}"
          | .outside what => s!"outside\t{what}"
        IO.println s!"{file.fileName.getD ""}\t{i}\t{f.name}\t{line}"
        i := i + 1
  return 0

def exploreAll (paths : List String) : IO UInt32 := do
  for p in paths do
    for file in ← programFiles p do
      let prog ← readFile file
      for f in prog.funcs do
        let line := match Explore.explore prog f 20000 2 with
          | .clean bounded _ => if bounded then "bounded" else "clean"
          | .failed found => match found.error with
            | .outside what => s!"outside\t{what}"
            | e => s!"fails\tb{found.block}.{found.index}\t{Explore.Error.name e}"
        IO.println s!"{file.fileName.getD ""}\t{f.name}\t{line}"
  return 0

def usage : String :=
  "usage: cbmodel roundtrip PATH...\n       cbmodel check PATH...\n       cbmodel explore PATH...\n\n" ++
  "Reads each JSON file of MIR, or the .json files of each directory. roundtrip writes each\n" ++
  "program back and checks that the JSON comes back unchanged; check prints the verdict of\n" ++
  "the model's checker on each function; explore runs the machine on each function."

def main (args : List String) : IO UInt32 := do
  match args with
  | "roundtrip" :: paths => roundTripAll paths
  | "check" :: paths => checkAll paths
  | "explore" :: paths => exploreAll paths
  | _ =>
    IO.eprintln usage
    return 2
