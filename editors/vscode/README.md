# comeback for Visual Studio Code

Support for the [comeback](https://cblang.dev) programming language: a memory safe
language with Go's syntax, whose compiler explains every mistake it finds.

## What it does

* Highlights `.cb` files, with the ownership words (`inout`, `sink`, `mutating`, `once`,
  `shared`, `view`, `from`, the borrow `&`, `clone`) and the words of absence (`or`, the `?` of an
  optional type, the `!` of a result type) in classes of their own, so that a theme can show
  them apart.
* Comments, brackets, closing pairs and indentation as in Go.
* Checks a program while you write it, with all that `cb build` finds, the ownership checks
  included: what counts is the text in the editor, saved or not. The programs that import
  the package are checked with it, when one of their files is open.
* Shows each message with everything the compiler says: the place, the other places it
  names (as related information), its notes and its help.
* Offers the compiler's fixes as Quick Fixes, each of which the compiler has tried. "Fix
  All" makes every change that `cb fix` makes.
* Says what a name stands for when you hover over it: its declaration, and who owns its
  value.
* Shows where a value is given away (`moved`) and where one is freed (`frees pages`).
* Goes to the definition of a name or of its type, finds its references, and renames it in
  every file. A new name that would change what the program means is refused, with the
  reason.
* Lists the declarations of a file, for the outline and the breadcrumbs.
* Debugs a program: F5 in an open file, or the button above it, builds the program that the
  file belongs to and starts it. The variables show their values as comeback writes them, each
  goroutine is a thread in the list of calls, and the program stops where a panic is raised.
* Explains a diagnostic code: choose "Explain E0401" among the Quick Fixes, click the
  code in the message, or run the command "comeback: Explain a compiler message".

All of it comes from the compiler: the extension runs `cb lsp`, its language server, and
`cb debug --dap`, which has the debugger LLDB run a program.

## Requirements

The compiler, `cb`, in a version that has the command `lsp`. The extension runs `cb` from
your `PATH`, or the program the setting `comeback.cbPath` names. To build `cb`, clone
[comeback](https://github.com/comeback-lang/comeback), run `just build`, and put its
directory `_OUT` on your `PATH`.

Debugging needs a `cb` that has the command `debug`, and LLDB, of LLVM 20 or a later one: the
one beside clang, or a program named `lldb` on the `PATH`, or what the environment variable
`CB_LLDB` names.

## Debugging

A program needs no `launch.json`. With one, a session can have arguments, an environment and
flags for the build:

```json
{
  "type": "comeback",
  "request": "launch",
  "name": "Debug the server",
  "program": "${workspaceFolder}/server",
  "args": ["--port", "8080"],
  "console": "integratedTerminal"
}
```

`program` is the folder of a `package main`, or a file, which stands for the program that it
belongs to. A program that reads its input needs `"console": "integratedTerminal"`. The editor
offers the other settings while you write, and
[Debugging](https://github.com/comeback-lang/comeback/blob/main/doc/debugging.md) explains them all.
The switch "Panics" among the breakpoints says whether the program stops where a panic is raised.

## Settings

* `comeback.cbPath`: the path of `cb`. The default, `cb`, finds it on the `PATH`. Only
  your user settings can set it, never the settings of a folder, so that a folder you
  open cannot choose the program the extension runs. A relative path is refused for the
  same reason.
* `comeback.inlayHints.moved` and `comeback.inlayHints.freed`: whether `moved` and `frees`
  are shown between the words of a program. Both are on.
* `comeback.hints`: whether a hint is shown where a signature asks for more than its
  function needs, as `inout` where nothing is written: `own` for what no other package can
  call, which is the default, `all` for exported functions too, or `off`.

A variable that owns something, a borrow, and a variable whose value is given away at a
place carry the semantic token modifiers `owner`, `borrow` and `moved`, so that your
settings can show them apart:

```json
"editor.semanticTokenColorCustomizations": {
  "rules": {
    "*.borrow:comeback": { "italic": true },
    "*.moved:comeback": { "strikethrough": true }
  }
}
```

## Commands

* "comeback: Explain a compiler message" shows the long explanation of a code.
* "comeback: Debug the open program" builds the program that the open file belongs to, and starts it
  under the debugger.
* "comeback: Start the language server again" ends `cb lsp` and starts it anew, as after
  you have built a newer `cb`.

## Trust

The extension works in folders VS Code does not trust: checking a program runs none of
its code, and the only program the extension runs is the `cb` your user settings name.
Debugging does run the code of the folder, so VS Code asks you to trust the folder first.
Neither `cb` nor the extension reads anything but regular files of at most 64 MiB, so a
folder cannot make them wait on a named pipe or read a device without end. The
extension sends nothing anywhere.

## License

BSD 3-clause, as comeback itself.
