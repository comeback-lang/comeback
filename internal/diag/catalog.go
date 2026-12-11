package diag

// The codes of every diagnostic the compiler can produce. A code is never reused for a
// different problem. E00xx are lexical, E01xx syntactic, E02xx about names and types, and
// E03xx about files and the external toolchain.
const (
	UnexpectedCharacter   = "E0001"
	UnterminatedString    = "E0002"
	UnterminatedRawString = "E0003"
	InvalidRune           = "E0004"
	UnterminatedComment   = "E0005"
	InvalidEscape         = "E0006"
	InvalidNumber         = "E0007"
	UnexpectedToken       = "E0101"
	MissingPackage        = "E0102"
	NotImplemented        = "E0199"
	Undefined             = "E0201"
	NotMainPackage        = "E0202"
	MissingMain           = "E0203"
	Redeclared            = "E0204"
	UnusedValue           = "E0205"
	WrongArgumentCount    = "E0206"
	NotCallable           = "E0207"
	NoValue               = "E0208"
	ClangNotFound         = "E0301"
	ClangUnsupported      = "E0302"
	ClangFailed           = "E0303"
	FileError             = "E0304"
)

// Entry is the long explanation of one code, as `cb explain` prints it.
type Entry struct {
	Code  string
	Title string
	Text  string
}

var catalog = []Entry{
	{UnexpectedCharacter, "a character that cannot appear in a program", `
The source contains a character that is not part of any comeback token, or bytes that are
not valid UTF-8. Source files are UTF-8 text.

Example of the mistake:

    func main() {
        println("hi") #
    }

Remove the character. If it was meant to be text, put it inside a string literal:

    println("hi #")
`},
	{UnterminatedString, "a string literal with no closing quote", `
A string literal between double quotes must end on the line where it starts.

Example of the mistake:

    println("Hello, World!)

Add the closing quote:

    println("Hello, World!")

For text that spans several lines, use a raw string between backquotes, which may contain
line breaks.
`},
	{UnterminatedRawString, "a raw string literal with no closing backquote", `
A raw string literal starts and ends with a backquote. It may span several lines, so a
missing backquote makes it run to the end of the file.

Example of the mistake:

    println(` + "`" + `Hello)

Add the closing backquote after the last character of the text:

    println(` + "`" + `Hello` + "`" + `)
`},
	{InvalidRune, "a character literal that does not hold exactly one character", `
A character literal is one character, or one escape sequence, between single quotes.

Examples of the mistake:

    ''        holds nothing
    'ab'      holds two characters
    'a        is never closed

A single character is written 'a'. Text of any other length is a string and uses double
quotes: "ab".
`},
	{UnterminatedComment, "a block comment with no end", `
A comment that starts with /* runs until the next */. Without one, the rest of the file is
a comment.

Example of the mistake:

    /* explain main
    func main() { }

Close the comment, or use line comments, which end by themselves:

    // explain main
    func main() { }
`},
	{InvalidEscape, "an escape sequence that does not exist or is incomplete", `
Inside string and character literals a backslash starts an escape sequence. These exist:

    \n \t \r \a \b \f \v      control characters
    \\                        a backslash
    \"  (in strings)          a double quote
    \'  (in characters)       a single quote
    \123                      a byte, as three octal digits up to 377
    \x41                      a byte, as two hexadecimal digits
    \u00e9  \U0001F600        a Unicode code point, as four or eight hexadecimal digits

Example of the mistake:

    println("C:\dir")

To write a backslash itself, double it:

    println("C:\\dir")

A raw string between backquotes has no escape sequences at all, which suits text that
contains many backslashes.
`},
	{InvalidNumber, "a number literal that is not well formed", `
Number literals follow these forms:

    42  1_000_000             decimal
    0x2A  0o52  0b101010      hexadecimal, octal, binary
    3.14  1e9  0x1p-2         floating point
    2i                        imaginary

A prefix must be followed by at least one digit, every digit must belong to the base, an
underscore may appear only between two digits or right after a prefix, and an exponent
must have digits.

Example of the mistake:

    0b102

2 is not a binary digit. Either correct the digits or change the base: 0b101, or 102.
`},
	{UnexpectedToken, "the program does not follow the grammar here", `
The compiler found something other than what the grammar allows at this point. The message
names what was expected and what was found.

Example of the mistake:

    func main()
    {
        println("hi")
    }

As in Go, a line break ends a statement, so the { of a function body must be on the same
line as the function's signature:

    func main() {
        println("hi")
    }
`},
	{MissingPackage, "the file does not start with a package clause", `
Every source file begins by naming the package it belongs to. Only comments may come
before that.

Example of the mistake:

    func main() { }

Start the file with a package clause. The package of a program is main:

    package main

    func main() { }
`},
	{NotImplemented, "a part of comeback that this version of cb cannot compile yet", `
The program uses a part of the language that this version of the compiler does not
implement. cb is at an early 0.x version and compiles only a small part of comeback;
each release implements more.

This message is about the compiler, not about the program. cb stops at the first token
of a construct it cannot compile and does not look further into it, so the message says
nothing about whether the rest of the construct is written correctly.

Until the feature arrives, the construct has to be avoided.
`},
	{Undefined, "a name that is not declared", `
The program uses a name that nothing declares. Usually the name is misspelled, or the
function it refers to has not been written yet.

Example of the mistake:

    func main() {
        prinln("hi")
    }

Correct the spelling, or declare the function:

    func main() {
        println("hi")
    }
`},
	{NotMainPackage, "a program whose package is not main", `
cb build and cb run compile a program. A program is a package named main that contains a
function named main, where execution starts.

Example of the mistake:

    package hello

    func main() { }

Name the package main:

    package main

    func main() { }
`},
	{MissingMain, "a program with no main function", `
Execution of a program starts in the function main of package main. This program does not
declare it.

Example of the mistake:

    package main

    func start() { }

Declare main, with no parameters and no results:

    package main

    func main() { }
`},
	{Redeclared, "a name declared twice in the same package", `
Each name may be declared once in a package. The message shows both declarations.

Example of the mistake:

    func greet() { }
    func greet() { }

Remove one of the two, or give it a different name.
`},
	{UnusedValue, "a value that is computed and then thrown away", `
A statement that is only an expression must do something. A literal or a name by itself
computes a value and discards it, which is almost always a mistake.

Example of the mistake:

    func main() {
        "Hello"
    }

Use the value, for example by printing it:

    func main() {
        println("Hello")
    }

A name of a function by itself does not call the function. Add parentheses to call it.
`},
	{WrongArgumentCount, "a call with the wrong number of arguments", `
A call must pass exactly as many arguments as the function declares parameters.

Example of the mistake:

    func greet() { }

    func main() {
        greet("hi")
    }

greet declares no parameters, so it is called without arguments:

    greet()
`},
	{NotCallable, "a call of something that is not a function", `
Only functions can be called. Parentheses after any other value are an error.

Example of the mistake:

    func main() {
        "hello"()
    }

Remove the parentheses, or call a function with the value as its argument:

    println("hello")
`},
	{NoValue, "a call used as a value when the function returns none", `
A function that declares no result produces no value. A call of such a function is a
complete statement, and it cannot stand where a value is needed, such as among the
arguments of another call.

Example of the mistake:

    func greet() { }

    func main() {
        println(greet())
    }

Call the function in a statement of its own:

    func main() {
        greet()
    }
`},
	{ClangNotFound, "the clang compiler was not found", `
cb turns a program into LLVM IR and uses clang to produce the executable. No clang was
found on this machine.

Install LLVM (the package is usually named clang or llvm). cb looks for a program named
clang on the path. To use a clang with another name or location, set the environment
variable CB_CLANG to it:

    CB_CLANG=/usr/lib/llvm22/bin/clang cb build hello.cb
`},
	{ClangUnsupported, "a clang that cb does not support", `
The clang that cb found is not one it can use. cb writes LLVM IR in text form, and that
format changes between LLVM releases, so cb supports a fixed range of LLVM versions. The
message says which.

Apple's clang, the one that comes with Xcode, numbers its versions differently from LLVM
and is not supported. On macOS, install LLVM with a package manager.

Then point cb at the right compiler with the environment variable CB_CLANG.
`},
	{ClangFailed, "clang rejected the code that cb generated", `
cb generated LLVM IR and clang failed to turn it into an executable. A program that passes
cb's checks should never cause this, so it is a defect in cb, or a problem with the clang
installation or the system linker.

The message includes what clang reported. If the cause is not in the installation, please
report it, with the program that triggered it.
`},
	{FileError, "a file could not be read or written", `
cb could not read a source file or write its output. The message includes the reason the
operating system gave, such as a file that does not exist or a directory without write
permission.
`},
}

// Catalog returns the explanation of every code, in order.
func Catalog() []Entry {
	entries := []Entry{}
	entries = append(entries, catalog...)
	return entries
}

// Explain returns the explanation of one code.
func Explain(code string) (Entry, bool) {
	for _, entry := range catalog {
		if entry.Code == code {
			return entry, true
		}
	}
	return Entry{}, false
}
