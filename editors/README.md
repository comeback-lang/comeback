# Editors for comeback

`cb lsp` is the language server of the compiler. An editor that speaks the Language
Server Protocol starts it by itself, and shows what it says: every message of the
compiler while you write, with its fixes; what a name stands for, and who owns its value;
definitions, references, renames and the outline of a file; and between the words where a
value is given away (`moved`) and where one is freed (`frees pages`).

Each setup below needs `cb` on the `PATH`. Visual Studio Code has an extension, in
[`vscode`](vscode/README.md), and Zed has one too, in [`zed`](zed/README.md): they need
none of them.

## Neovim

Neovim 0.11 or later. In `init.lua`:

```lua
vim.filetype.add({ extension = { cb = 'comeback' } })
vim.lsp.config('comeback', {
  cmd = { 'cb', 'lsp' },
  filetypes = { 'comeback' },
  root_markers = { 'cb.mod', '.git' },
})
vim.lsp.enable('comeback')
vim.lsp.inlay_hint.enable(true)
```

For highlighting, build the [tree-sitter grammar](https://github.com/comeback-lang/tree-sitter-comeback)
and put it with its queries where Neovim looks for them, in a shell:

```sh
git clone https://github.com/comeback-lang/tree-sitter-comeback
cd tree-sitter-comeback
site="${XDG_DATA_HOME:-$HOME/.local/share}/nvim/site"
mkdir -p "$site/parser" "$site/queries"
tree-sitter build -o "$site/parser/comeback.so"
cp -R queries "$site/queries/comeback"
```

and have it started, in `init.lua`:

```lua
vim.api.nvim_create_autocmd('FileType', {
  pattern = 'comeback',
  callback = function()
    vim.treesitter.start()
  end,
})
```

The name of an owner, of a borrow, and of a variable where its value is given away have
highlight groups of their own, `@lsp.mod.owner.comeback`, `@lsp.mod.borrow.comeback` and
`@lsp.mod.moved.comeback`. This strikes out what is given away:

```lua
vim.api.nvim_set_hl(0, '@lsp.mod.moved.comeback', { strikethrough = true })
```

## Vim

Vim 9 with the plugin [lsp](https://github.com/yegappan/lsp). In `vimrc`:

```vim
autocmd BufNewFile,BufRead *.cb setfiletype comeback
autocmd FileType comeback setlocal syntax=go commentstring=//\ %s
autocmd User LspSetup call LspOptionsSet(#{showInlayHints: v:true})
autocmd User LspSetup call LspAddServer([#{
      \ name: 'comeback',
      \ filetype: ['comeback'],
      \ path: 'cb',
      \ args: ['lsp'],
      \ rootSearch: ['cb.mod', '.git'],
      \ }])
```

comeback has no syntax file for Vim. Most of the language is colored by the one of Go,
which the second line asks for; the words that only comeback has stay plain.

## Helix

Helix 25.07 or later. In `languages.toml`, in Helix's folder of settings:

```toml
[language-server.comeback]
command = "cb"
args = ["lsp"]

[[language]]
name = "comeback"
scope = "source.comeback"
file-types = ["cb"]
roots = ["cb.mod"]
comment-token = "//"
block-comment-tokens = { start = "/*", end = "*/" }
indent = { tab-width = 4, unit = "\t" }
language-servers = ["comeback"]
```

For highlighting, build the [tree-sitter grammar](https://github.com/comeback-lang/tree-sitter-comeback)
and put it with its queries beside the settings, in a shell:

```sh
git clone https://github.com/comeback-lang/tree-sitter-comeback
cd tree-sitter-comeback
runtime="${XDG_CONFIG_HOME:-$HOME/.config}/helix/runtime"
mkdir -p "$runtime/grammars" "$runtime/queries"
tree-sitter build -o "$runtime/grammars/comeback.so"
cp -R queries "$runtime/queries/comeback"
```

`hx --health comeback` says whether all of it is found. The hints between the words are
shown with this in `config.toml`:

```toml
[editor.lsp]
display-inlay-hints = true
```

## Other editors

Any client of the protocol can start `cb lsp`, which reads and writes the standard
streams. It wants to hear of `.cb` files, and of `cb.mod`, where it may offer fixes too.
What a client may set, as `initializationOptions` or in the section `comeback` of its
settings, is named by `cb lsp -h`.
