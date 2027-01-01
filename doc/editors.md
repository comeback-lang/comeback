# Editors

What a session of the debugger shows is written in [Debugging](debugging.md).

The editor support lives in `editors/`, and a change of syntax changes it too: its tests
fail until the grammars read the new syntax.

* `editors/vscode`: the extension for Visual Studio Code. It highlights comeback, starts
  the language server, `cb lsp`, and the debugger, `cb debug --dap`, and shows the
  explanation of a code. It runs the `cb` on the `PATH`, or the one the user setting
  `comeback.cbPath` names. `just vsix` packages it as `_OUT/comeback-0.3.0.vsix`, which
  `code --install-extension` installs.
* `editors/zed`: the extension for Zed. It starts `cb lsp` and `cb debug --dap` too, and takes
  its highlights from the tree-sitter grammar. `just zed-export` lays it out as it is published in
  [comeback-lang/zed-comeback](https://github.com/comeback-lang/zed-comeback); Zed
  installs that folder with the command `zed: install dev extension`.
* `editors/README.md`: how Neovim, Vim and Helix are set up to start `cb lsp`, to debug a
  program and to color comeback. The setup of Neovim is tested as it stands there.
* `editors/textmate`: the TextMate grammar, which VS Code uses and other editors read.
* `editors/tree-sitter`: the tree-sitter grammar with its queries, for Neovim, Helix,
  Zed and other editors built on tree-sitter. The parser generated from it is published
  in [comeback-lang/tree-sitter-comeback](https://github.com/comeback-lang/tree-sitter-comeback).

Both grammars are held to the compiler. On every program of the tests that is valid
comeback, each gives every token the class that comeback's own lexer and parser give it
(`tools/cbtokens` prints them), every keyword and operator of the language among them,
and the tree-sitter parser reads the program without an error. A program counts as valid
when its only mistakes are forms the compiler does not compile yet (E0199): the grammars
read those too. The builtin `clone` is held apart: every call the checker resolves to it,
and no other name, gets its own color.

TextMate reads a line by patterns, not by a parse, so a few spellings that the formatter
never writes are colored by a guess: a general comment between an operand and the `&`
after it, or between a name and its mode (`a /* m */ & b`, `b /* c */ inout Buf`), and a
logical not followed by a space (`f(! ok)`), which is colored as the `!` of a result.

`just editors` runs these tests and the extension's. It needs a C compiler, Node
and the packages of the extension, installed with `npm ci --ignore-scripts` in
`editors/vscode`; it downloads the pinned tree-sitter tool, a Neovim and a VS Code for the
tests, each checked against its hash, and the debugger plugin of Neovim by its commit. The tests that debug a
program need LLDB, and are skipped without it. On Linux that VS Code opens no window and needs no display,
unless `CB_E2E_WINDOW` is set.

The grammars and the extension were built as [step 5c](milestones/05-ownership.md#step-5c-editor-basics).
