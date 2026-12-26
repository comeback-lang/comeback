# comeback for Visual Studio Code

Support for the [comeback](https://cblang.dev) programming language: a memory safe
language with Go's syntax, whose compiler explains every mistake it finds.

## What it does

* Highlights `.cb` files, with the ownership words (`inout`, `sink`, `mutating`, `once`,
  `shared`, `view`, `from`, the borrow `&`, `clone`) and the words of absence (`or`, the `?` of an
  optional type, the `!` of a result type) in classes of their own, so that a theme can show
  them apart.
* Comments, brackets, closing pairs and indentation as in Go.
* Checks the package of a `.cb` file when you open it and when you save it, with
  `cb check`, the compiler's own checks: every diagnostic of `cb build`, the ownership
  checks included, without building.
* Shows each diagnostic with everything the compiler says: the place, the other places
  it names (as related information), its notes and its help.
* Offers the compiler's fixes as Quick Fixes. The compiler checks every fix it offers by
  compiling the result, and the extension offers a fix only while the file still holds
  the text it was made for.
* Checks again when files change outside the editor, as after a `git checkout`, and
  checks every package again when `cb.mod` changes.
* Explains a diagnostic code: choose "Explain E0401" among the Quick Fixes, click the
  code in the message, or run the command "comeback: Explain a compiler message".

## How diagnostics follow your edits

`cb check` reads the files as they are saved, so the diagnostics are those of the saved
files. While a file has changes that are not saved, it keeps the diagnostics it had,
which move with your edits; saving it checks it again.

`cb check` gives, for each file it names, the size and the SHA-256 of the bytes it read,
and the extension compares them with the file it reads. When a file changed in between,
as when a tool writes it during a check, the check runs again; if the file keeps
changing, a diagnostic is not shown at a place in it but names the place in its text, and
no fix is offered there.

A package's check also reports on the files of the packages it imports. Once the
package of a file has been checked itself, the diagnostics of that file are those of its
own check.

A fix is not offered in a file whose lines end in more than one way, or in a carriage
return alone: VS Code makes every line end the same way when it opens such a file, so
the text in the editor is never the text the fix was made for.

## Requirements

The compiler, `cb`. The extension runs `cb` from your `PATH`, or the program the setting
`comeback.cbPath` names. To build `cb`, clone
[comeback](https://github.com/comeback-lang/comeback), run `just build`, and put its
directory `_OUT` on your `PATH`.

## Settings

* `comeback.cbPath`: the path of `cb`. The default, `cb`, finds it on the `PATH`. Only
  your user settings can set it, never the settings of a folder, so that a folder you
  open cannot choose the program the extension runs. A relative path is refused for the
  same reason.

## Commands

* "comeback: Explain a compiler message" shows the long explanation of a code.
* "comeback: Check the package of this file" checks it now.

## Trust

The extension works in folders VS Code does not trust: checking a program runs none of
its code, and the only program the extension runs is the `cb` your user settings name.
Neither `cb` nor the extension reads anything but regular files of at most 64 MiB, so a
folder cannot make them wait on a named pipe or read a device without end. The
extension sends nothing anywhere.

## License

BSD 3-clause, as comeback itself.
