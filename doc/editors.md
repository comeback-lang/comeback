# Editors

The editor support lives in `editors/`, and a change of syntax changes it too: its tests
fail until the grammars read the new syntax.

* `editors/vscode`: the extension for Visual Studio Code. It highlights comeback, checks
  the package of a file with `cb check` when the file is opened and saved, and shows every
  diagnostic with its related places, its notes and its help, the compiler's fixes as
  Quick Fixes, and the explanation of a code. It runs the `cb` on the `PATH`, or the one
  the user setting `comeback.cbPath` names. `just vsix` packages it as
  `_OUT/comeback-0.1.0.vsix`, which `code --install-extension` installs.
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

`just editors` runs these tests and the extension's. It needs a C compiler, Node,
the development packages of the extension, installed with `npm ci --ignore-scripts` in
`editors/vscode`, and a display for VS Code (`xvfb-run -a just editors` where there is
none); it downloads the pinned tree-sitter tool and a VS Code for the test, each checked
against its hash.

The grammars and the extension were built as [step 5c](milestones/05-ownership.md#step-5c-editor-basics).
