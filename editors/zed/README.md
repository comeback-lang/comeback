# comeback for Zed

Support for the [comeback](https://cblang.dev) programming language in
[Zed](https://zed.dev): a memory safe language with Go's syntax, whose compiler explains
every mistake it finds.

* Highlights `.cb` files, and shows their outline, by the
  [tree-sitter grammar](https://github.com/comeback-lang/tree-sitter-comeback) of comeback.
* Starts `cb lsp`, the language server of the compiler: every message of the compiler while
  you write, with its fixes; what a name stands for, and who owns its value; definitions,
  references and renames; and between the words where a value is given away (`moved`) and
  where one is freed (`frees pages`), when inlay hints are on in Zed.
* Debugs a program with `cb debug`: breakpoints in `.cb` files and in the C files of a
  package, each value as comeback writes it, and each goroutine with its calls.

## Requirements

The compiler, `cb`, on the `PATH`. To build it, clone
[comeback](https://github.com/comeback-lang/comeback), run `just build`, and put its
directory `_OUT` on your `PATH`; or name it in the settings of Zed.

## Settings

```json
{
  "lsp": {
    "comeback": {
      "binary": { "path": "/path/to/cb" },
      "settings": {
        "hints": "own",
        "inlayHints": { "moved": true, "freed": true }
      }
    }
  }
}
```

`cb lsp -h` names what `settings` may hold.

The name of an owner, of a borrow, and of a variable where its value is given away have
the semantic token modifiers `owner`, `borrow` and `moved`. Zed asks for them, and strikes
out what is given away, with these settings:

```json
{
  "languages": { "comeback": { "semantic_tokens": "combined" } },
  "global_lsp_settings": {
    "semantic_token_rules": [
      { "token_modifiers": ["moved"], "strikethrough": true }
    ]
  }
}
```

## Debugging

`cb debug` needs the debugger LLDB, of LLVM 20 or a later one. A session is described in
`.zed/debug.json`:

```json
[
  {
    "label": "Debug the open program",
    "adapter": "comeback",
    "request": "launch",
    "program": "$ZED_FILE",
    "cwd": "$ZED_WORKTREE_ROOT"
  }
]
```

`program` is the folder of a `package main`, or a file, which stands for the program that it
belongs to. What else may stand there is offered while you write: `args`, `env`,
`stopOnEntry`, `console`, and `buildFlags` for the build. The program stops where a panic is
raised, unless that is switched off among the breakpoints.

## Where changes go

The extension is developed in the comeback repository, in
[`editors/zed`](https://github.com/comeback-lang/comeback/tree/main/editors/zed), and
tested there. The repository
[comeback-lang/zed-comeback](https://github.com/comeback-lang/zed-comeback) holds a copy,
which `just zed-export` makes, for the registry of Zed. The highlights are made from those
of the grammar, with the names that the themes of Zed know.

## License

BSD 3-clause, as comeback itself.
