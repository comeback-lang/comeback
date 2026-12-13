# Security policy

comeback promises memory safety: a program that compiles without `unsafe` cannot corrupt
memory. Anything that breaks that promise is a security bug. It is reported privately, so
that it can be fixed before it is made public.

## What to report privately

* A soundness hole: a program without `unsafe` that `cb` accepts and that, when it runs,
  reads or writes memory it should not reach, uses memory after it was freed, frees memory
  twice, or lets two goroutines race on the same memory.
* A memory error in the code that `cb` generates, or in the runtime and the support routines
  that every compiled program runs with, even when the program itself is correct.

If you are not sure whether a bug is a security bug, report it privately. Nothing is lost
if it turns out to be an ordinary one.

## What belongs in a public issue

* A crash of the compiler, a message that is wrong or unclear, or a correct program that
  the compiler rejects.
* A memory error caused by code inside an `unsafe` block that you wrote. The correctness of
  `unsafe` code is the responsibility of its author; that is what the keyword marks.

## How to report

Use GitHub's private vulnerability reporting: open the Security tab of the repository and
choose Report a vulnerability, or go straight to
<https://github.com/comeback-lang/comeback/security/advisories/new>. Please do not open a
public issue or pull request for a security bug.

A good report includes:

* the smallest program that shows the problem;
* the output of `cb version` and the commit of comeback you built;
* your operating system, processor architecture and the output of `clang --version`;
* what happens, and what you expected to happen instead.

## What happens next

* Your report is acknowledged within 7 days.
* There is no fixed deadline for the fix, but you are kept informed as it progresses, and
  the date of public disclosure is agreed with you.
* The fix lands with a test that would have caught the bug: for a soundness hole, a program
  the compiler must now reject.
* Once the fix is on main, a GitHub security advisory describes the bug, and credits you
  unless you prefer otherwise.

## Supported versions

comeback is at version 0.x. Until 1.0, only the latest commit on main is supported, and
fixes land only there.
