# tree-sitter-comeback

The [tree-sitter](https://tree-sitter.github.io) grammar of
[comeback](https://cblang.dev), a memory safe language with Go's syntax, with the
queries that editors use to highlight, fold and indent it.

The grammar is written from `doc/spec/grammar.ebnf` of comeback, one rule for each
production, and reads what comeback's own parser reads. That includes the forms for code
the compiler cannot check: `extern` declarations of the functions of C, `unsafe` blocks,
functions and methods declared `unsafe func`, and type arguments, as in
`unsafe.Ptr[int]`. `unsafe` is a keyword only before the `{` of a block, where a
statement starts, and before `func`; everywhere else it stays a name, as in
`unsafe.Pointer` or `unsafe := 3`. The grammar also reads the forms of the language that
the grammar file does not list yet, which this version of the compiler reports as not
compiled yet (E0199): Go's goroutines, channels, `select`, `goto`, type parameters and
struct tags, which comeback keeps as Go has them, and comeback's own `shared T`,
`view struct`, the `from` clause and `extern blocking`. A closed enum,
`type State enum { Idle; Running }`, is read with a node for each member; `enum` is a
keyword only there, and everywhere else it stays a name, as in `type T enum`. It lives
in the comeback repository, in `editors/tree-sitter`, and is tested there: every program of the
compiler's tests that is valid comeback parses without an error, the highlights give
every token the class the compiler gives it, and every keyword and operator of the
language is among them. The repository
[comeback-lang/tree-sitter-comeback](https://github.com/comeback-lang/tree-sitter-comeback)
holds a copy with the parser that tree-sitter generates from it, in `src/`; that copy is
made by `just tree-sitter-export` in comeback, so changes go to comeback.

## Queries

* `queries/highlights.scm`: the standard capture names of tree-sitter and Neovim. Where
  patterns overlap, the last one wins, as in tree-sitter 0.27 and in Neovim. Helix lets
  the first one win instead, so a copy for Helix puts the patterns in the reverse order:
  the ones that say more, such as the borrow `&` or the `!` of a result, before the ones
  that say less.
* `queries/locals.scm`: scopes, definitions and references.
* `queries/folds.scm` and `queries/indents.scm`: folds, and indentation in the style of
  `cb fmt`, where a `case` stands at the level of its `switch`.

comeback's ownership and its handling of absence have capture names of their own, each a
standard name with a suffix, so that a theme can show them apart and one that does not
know them falls back to the standard name:

| Capture | What |
|---|---|
| `@keyword.modifier.ownership` | the modes `inout` and `sink`, `mutating` and `once` before the `func` of a function type, and `shared`, `view` and `from` |
| `@operator.borrow` | the borrow `&`, before an operand or in a type switch |
| `@function.builtin.ownership` | the builtin `clone` |
| `@keyword.exception.absence` | `or` |
| `@operator.optional` | the `?` of an optional type |
| `@operator.result` | the `!` of a result type |

The words comeback has for C, `extern` and `blocking`, are captured as
`@keyword.modifier`, and so is `unsafe` where it is a keyword; where it is a name it is
captured as the name it is, the package in `unsafe.Pointer`. The `enum` of a closed enum
is captured as `@keyword.type`, with `struct`. A directive, a line comment that starts
with `//cb:` such as `//cb:nopreempt` or `//cb:build linux && amd64`, is captured as
`@comment.directive`, which falls back to `@comment`.

## Tests

`test/corpus` has one file for each production of the grammar file, where the forms
beyond the grammar file stand with the production nearest to them, and
`test/highlight` checks the captures of the words that are keywords only in some places.
In comeback, `just editors` runs them with the pinned tree-sitter, along with the
gates over the compiler's tests.

## License

BSD 3-clause, as comeback itself.
