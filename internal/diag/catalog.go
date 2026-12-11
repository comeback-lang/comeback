package diag

// The codes of every diagnostic the compiler can produce. A code is never reused for a
// different problem. E00xx are lexical, E01xx syntactic, E02xx about names and types,
// E03xx about files and the external toolchain, E04xx about expressions and statements,
// E05xx about absence and errors, and E06xx about interfaces and unions.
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
	PointerReceiver       = "E0103"
	NotImplemented        = "E0199"
	Undefined             = "E0201"
	NotMainPackage        = "E0202"
	MissingMain           = "E0203"
	Redeclared            = "E0204"
	UnusedValue           = "E0205"
	WrongArgumentCount    = "E0206"
	NotCallable           = "E0207"
	NoValue               = "E0208"
	UnusedVariable        = "E0209"
	UndefinedLabel        = "E0210"
	UnusedLabel           = "E0211"
	NotAType              = "E0213"
	TypeNotValue          = "E0214"
	RecursiveType         = "E0215"
	InitCycle             = "E0216"
	BadEntrySignature     = "E0217"
	NoNewVariables        = "E0218"
	NoFieldOrMethod       = "E0219"
	AmbiguousSelector     = "E0220"
	SinkNotPromoted       = "E0221"
	BadReceiver           = "E0222"
	ClangNotFound         = "E0301"
	ClangUnsupported      = "E0302"
	ClangFailed           = "E0303"
	FileError             = "E0304"
	InternalError         = "E0305"
	MismatchedTypes       = "E0401"
	WrongType             = "E0402"
	InvalidOperation      = "E0403"
	ConstantOverflow      = "E0404"
	DivisionByZero        = "E0405"
	NotConstant           = "E0406"
	ConstantTruncated     = "E0407"
	InvalidConversion     = "E0408"
	NotAssignable         = "E0409"
	ReadOnly              = "E0410"
	AssignmentCount       = "E0411"
	MissingReturn         = "E0412"
	WrongResultCount      = "E0413"
	NotBoolean            = "E0414"
	MisplacedBranch       = "E0415"
	DuplicateCase         = "E0416"
	InvalidIndex          = "E0418"
	InvalidSlice          = "E0419"
	InvalidLiteral        = "E0420"
	InvalidRange          = "E0421"
	InvalidArgument       = "E0422"
	AppendNotAssigned     = "E0423"
	InvalidShift          = "E0424"
	NotComparable         = "E0425"
	InvalidArrayLength    = "E0426"
	MultipleValues        = "E0428"
	OwnerResliced         = "E0430"
	RangeCopiesMove       = "E0431"
	InvalidVariadic       = "E0433"
	BlankValue            = "E0436"
	NoneWithoutType       = "E0501"
	MayBeAbsent           = "E0502"
	NeverAbsent           = "E0503"
	IgnoredError          = "E0504"
	ErrorDiscarded        = "E0505"
	ErrorTypeMismatch     = "E0506"
	AbsenceNotReturned    = "E0507"
	OrBlockEnd            = "E0508"
	IndistinctResult      = "E0509"
	AmbiguousWrap         = "E0510"
	NoZeroValue           = "E0511"
	NothingToBind         = "E0512"
	NotAMember            = "E0601"
	NotExhaustive         = "E0602"
	BadUnionMember        = "E0603"
	MisplacedTypeGuard    = "E0604"
	NotAUnion             = "E0605"
	DoesNotImplement      = "E0606"
	BadInterface          = "E0607"
	ImpossibleAssertion   = "E0608"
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
	{PointerReceiver, "a method declared with a pointer receiver", `
In Go, a method that changes its receiver takes a pointer to it: (c *Counter). comeback
has no pointer receivers. A receiver follows the parameter modes instead:

    (c Counter)          the method reads the receiver
    (c inout Counter)    the method changes the caller's value
    (c sink Counter)     the method takes the value over, and the caller gives it up

Example of the mistake:

    func (c *Counter) Add(n int) {
        c.total += n
    }

Declare the receiver inout. Nothing else changes, in the method or where it is called:

    func (c inout Counter) Add(n int) {
        c.total += n
    }
`},
	{NotImplemented, "a part of comeback that this version of cb cannot compile yet", `
The program uses a part of the language that this version of the compiler does not
implement. cb is at an early 0.x version and compiles only a small part of comeback;
each release implements more.

This message is about the compiler, not about the program. cb stops at the first token
of a construct it cannot compile and does not look further into it, so the message says
nothing about whether the rest of the construct is written correctly.

Until the feature arrives, the construct has to be avoided.

The same code reports the limits of this version: a union with more than 256 members,
a type whose values would take more than 1 TiB, and package variables that take more
than 1 GiB together. The second keeps every size a program works with far from the 64
bits in which sizes are counted, so that none can wrap around to a small number. The
third is how far the code of a program reaches for its variables. What is that large
belongs in a slice, which gets its room when the program runs:

    type Grid [1 << 30][1 << 30]int     // 8 EiB: reported

    grid := make([]int, width*height)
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
	{UnusedVariable, "a variable that is declared and never used", `
A variable that a function declares must be read somewhere. A variable that is only
assigned is most often a leftover or a misspelled name. Storing into a variable is not a
use of it.

Example of the mistake:

    func main() {
        total := 0
        count := 0
        total = 10
        println(count)
    }

Remove the variable, or use it. To call a function for its effect and drop what it
returns, assign the result to the blank name:

    _ = compute()
`},
	{UndefinedLabel, "a break or continue that names a label no statement has", `
A label is declared by writing its name and a colon before a statement. break and
continue can name only a label of the function they are in.

Example of the mistake:

    func main() {
    outer:
        for i := range 3 {
            for j := range 3 {
                if i*j == 2 {
                    break outr
                }
            }
        }
    }

Use the name the label was declared with: break outer.
`},
	{UnusedLabel, "a label that no break or continue names", `
A label that nothing refers to has no purpose, and usually means the break or continue
that was meant to use it is missing its name.

Example of the mistake:

    func main() {
    outer:
        for i := range 3 {
            println(i)
        }
    }

Remove the label, or name it in the break or continue that should leave the labelled
statement.
`},
	{NotAType, "a name used as a type that is something else", `
Where the grammar expects a type, the name must be a type: a predeclared one such as
int, or one declared with the keyword type.

Example of the mistake:

    var limit = 10

    func main() {
        var x limit
        println(x)
    }

Name a type instead:

    var x int
`},
	{TypeNotValue, "a type used where a value is needed", `
A type is not a value. It cannot be assigned, passed or printed.

Example of the mistake:

    func main() {
        x := int
        println(x)
    }

To make a value of a type, convert one or write a literal:

    x := int(3.0)
    p := Point{1, 2}
`},
	{RecursiveType, "a type that contains itself", `
A struct holds its fields in place, and an array holds its elements in place. A type
that had itself as a field or element would have no finite size.

Example of the mistake:

    type Node struct {
        value int
        next  Node
    }

A slice refers to its elements instead of holding them, so a type may contain a slice of
itself:

    type Node struct {
        value    int
        children []Node
    }
`},
	{InitCycle, "a declaration that depends on itself", `
Package variables are initialized in dependency order: each after the variables that
its value uses, directly or through the functions it calls. When a variable needs its
own value, that order has no start. The same holds for a constant defined by itself.

Example of the mistake:

    var a = b + 1
    var b = next()

    func next() int { return a }

Break the circle: give one of the variables a value that does not depend on the others,
and compute the rest in an init function.
`},
	{BadEntrySignature, "a main or init function with parameters or results", `
The functions main and init are called by the start of the program, which passes
nothing and expects nothing back. Both are declared without parameters and results.

Example of the mistake:

    func main() int {
        return 0
    }

Declare it plainly:

    func main() {
    }

One thing main may declare: that it can fail, with the type error and no other.

    func main() ! error {
        config := load("app.conf") or return
        run(config)
    }

An error that reaches the end of main is written to standard error as "error: " followed
by the text of its method Error, and the program exits with status 1. A function init
cannot fail: it has no caller to pass an error on to.
`},
	{NoNewVariables, "a := that declares nothing", `
The short declaration := declares at least one new variable in the current block. When
every name on its left exists already, it would only assign, and = is the operator for
that. Only names can stand on the left of :=.

Example of the mistake:

    func main() {
        x := 1
        x := 2
        println(x)
    }

Assign instead:

    x = 2
`},
	{NoFieldOrMethod, "a name that a type does not have", `
The name after the period must be a field or a method of the type of the value before
it, or one promoted from an embedded field. In a struct literal, the name before a colon
must be a field of the struct.

Example of the mistake:

    type Point struct{ X, Y int }

    func main() {
        p := Point{1, 2}
        println(p.Z)
    }

Use a name the type has: p.X or p.Y.
`},
	{AmbiguousSelector, "a name that two embedded fields both have", `
A field or method of an embedded field can be used as if it belonged to the outer
struct. When two embedded fields at the same depth have the name, the compiler cannot
choose between them.

Example of the mistake:

    type A struct{ Name string }
    type B struct{ Name string }
    type Both struct {
        A
        B
    }

    func main() {
        var x Both
        println(x.Name)
    }

Say which one is meant: x.A.Name or x.B.Name.
`},
	{SinkNotPromoted, "a consuming method called through the struct that embeds its type", `
A method with a sink receiver takes ownership of the value it is called on. Such a
method is not promoted from an embedded field: called through the outer struct it would
take one field out of it, with nothing at the call to show that.

Example of the mistake:

    type Conn struct{ fd int }

    func (c sink Conn) Close() { }

    type Client struct {
        Conn
        name string
    }

    func main() {
        var c Client
        c.Close()
    }

Name the field that is consumed:

    c.Conn.Close()
`},
	{BadReceiver, "a method declared on a type that cannot have methods", `
A method belongs to a type that the same package declares with the keyword type. The
predeclared types, and types written out such as []int, cannot have methods, and neither
can an alias, which is only another name for a type.

Example of the mistake:

    func (n int) Double() int {
        return n * 2
    }

Declare a type of your own and put the method on it:

    type Count int

    func (n Count) Double() Count {
        return n * 2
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
	{InternalError, "cb made a mistake of its own", `
The program passed every check, and cb then found that what it had produced from it was
wrong. This is always a defect in cb, never in the program.

cb checks its own work between its passes so that such a defect stops the build with a
message, where it could otherwise give a program that runs and does the wrong thing.

Please report it, with the program that triggered it. Changing the statement the message
points near often gets a build through in the meantime.
`},
	{MismatchedTypes, "an operation on values of two different types", `
Both sides of an operator must be of one type. comeback, like Go, never converts a value
from one type to another by itself, not even between sizes of integer.

Example of the mistake:

    func main() {
        var n int = 3
        var f float64 = 1.5
        println(n * f)
    }

Convert one side, and say so in the program:

    println(float64(n) * f)
`},
	{WrongType, "a value of the wrong type for the place it goes", `
A value can be stored in a variable, passed as an argument or returned only when its
type is the type declared there. The message names both types and shows the
declaration.

Example of the mistake:

    func main() {
        var count int = "three"
        println(count)
    }

Use a value of the declared type, or change the declaration:

    var count int = 3
`},
	{InvalidOperation, "an operator used on a type it is not defined for", `
Each operator works on some types only: the arithmetic operators on numbers, + also on
strings, % and the bit operators on integers, && and || and ! on booleans, and the
ordering operators on numbers and strings.

Example of the mistake:

    func main() {
        ready := true
        println(ready + 1)
    }

Use an operator the type has, or convert the value to a type that has the operator.
`},
	{ConstantOverflow, "a constant that does not fit in its type", `
The value of a constant expression is computed exactly when the program is compiled. It
is an error for it not to fit in the type it gets. Arithmetic on variables is different:
there an integer wraps around.

Example of the mistake:

    func main() {
        var b uint8 = 300
        println(b)
    }

Use a value the type holds, or a wider type:

    var b uint16 = 300
`},
	{DivisionByZero, "a division by a constant zero", `
Dividing an integer by zero stops the program with a panic. When the divisor is a
constant that is zero, the mistake is certain, and it is reported when the program is
compiled.

Example of the mistake:

    func main() {
        n := 10
        println(n / 0)
    }

Divide by a value that is not zero.
`},
	{NotConstant, "a constant whose value is not constant", `
The value of a constant must be known when the program is compiled: it is built from
literals, other constants and operators. A call of a function, or a variable, has a
value only when the program runs. Constants are numbers, strings and booleans.

Example of the mistake:

    func limit() int { return 10 }

    const max = limit()

Declare it as a variable:

    var max = limit()
`},
	{ConstantTruncated, "a constant with a fraction used as an integer", `
A constant is never rounded silently. A constant that is not a whole number cannot
become an integer.

Example of the mistake:

    func main() {
        var n int = 2.5
        println(n)
    }

Write the whole number that is meant. A value computed when the program runs can be
converted, and then the fraction is cut off:

    f := 2.5
    n := int(f)
`},
	{InvalidConversion, "a conversion between types that have none", `
A conversion T(x) exists between the numeric types, between a string and a slice of
bytes or of runes, from an integer to the string that holds that character, and between
types that are built the same way.

Example of the mistake:

    func main() {
        n := int("42")
        println(n)
    }

Turning text into a number is the work of a library function, not of a conversion.
`},
	{NotAssignable, "an assignment to something that is not a place", `
The left side of an assignment must be a place that holds a value: a variable, a field
of a variable, an element of an array or slice, or a map entry. Constants, the bytes of
a string and the results of calls are not places.

Example of the mistake:

    const limit = 10

    func main() {
        limit = 20
    }

Declare a variable when the value has to change:

    var limit = 10
`},
	{ReadOnly, "a parameter or receiver that is read only is changed, kept or given away", `
A parameter or receiver in the default mode is borrowed from the caller for reading,
when its type holds a slice or a map. The function cannot change it. The mode inout
borrows it for writing. A parameter of a type that is copied, such as an int or a struct
of numbers, is the function's own copy and may be assigned.

Example of the mistake:

    type Stack struct{ items []int }

    func (s Stack) Push(v int) {
        s.items = append(s.items, v)
    }

Declare the receiver inout:

    func (s inout Stack) Push(v int) {
        s.items = append(s.items, v)
    }

What is borrowed still belongs to the caller when the function returns. So the function
cannot keep it either, or give it away: a slice parameter cannot be returned, stored in a
variable, a field, a literal or another slice, or copied to a second variable. The caller
may have lent a window of one of its own arrays, which is gone when the caller returns.

Example of the mistake:

    func longest(a []int, b []int) []int {
        if len(a) >= len(b) {
            return a
        }
        return b
    }

Return a slice that owns its elements:

    func longest(a []int, b []int) []int {
        if len(a) >= len(b) {
            return append([]int{}, a...)
        }
        return append([]int{}, b...)
    }

A function that takes over what it is given will declare the parameter sink. That mode
arrives with a later version of cb.
`},
	{AssignmentCount, "an assignment with a different number of places and values", `
Each place on the left of an assignment or declaration takes one value from the right.
The two sides have the same length, except when the right side is one call that returns
as many values as there are places.

comeback has no two value form of a map index: m[k] yields one value, an optional.

Example of the mistake:

    func main() {
        a, b := 1
        println(a, b)
    }

Give every name a value:

    a, b := 1, 2
`},
	{MissingReturn, "a function with a result that can end without returning one", `
A function that declares a result must end every path through its body with a return
statement, a call of panic, or a loop that never ends.

Example of the mistake:

    func sign(n int) int {
        if n < 0 {
            return -1
        }
    }

Return a value on the path that was left out:

    func sign(n int) int {
        if n < 0 {
            return -1
        }
        return 1
    }
`},
	{WrongResultCount, "a return with the wrong number of values", `
A return statement gives one value for each result the function declares. A function
without results returns nothing. A function whose results have names may return with a
bare return, which returns the values those names hold.

Example of the mistake:

    func divide(a, b int) (int, int) {
        return a / b
    }

Return every result:

    return a / b, a % b

A function that returns an optional says "no value" in words, with return none. A function
that can fail, declared with ! E, returns its values or an error, never both, so there is
no nil to put beside a value and no value to put beside an error:

    func age(name string) int ! error {
        if name == "" {
            return 0, Missing{name}     // wrong: the error alone is returned
        }
        return len(name), nil           // wrong: the value alone is success
    }

    func age(name string) int ! error {
        if name == "" {
            return Missing{name}
        }
        return len(name)
    }

In a function declared with ! E and no results, a return without a value is success.
`},
	{NotBoolean, "a condition that is not a boolean", `
The condition of an if, of a for, and of a case in a switch without a value must be a
boolean. comeback, like Go, does not read a number or a string as true or false.

Example of the mistake:

    func main() {
        n := 3
        if n {
            println("not zero")
        }
    }

Compare explicitly:

    if n != 0 {
`},
	{MisplacedBranch, "a break, continue or fallthrough that stands where it cannot be used", `
break leaves a loop or a switch, and continue goes on with the next round of a loop;
both must be inside one. With a label they must be inside the statement the label names.
fallthrough must be the last statement of a case that has another case after it.

Example of the mistake:

    func main() {
        println("done")
        break
    }

Remove the statement. To leave a function, write return.
`},
	{DuplicateCase, "a switch with the same case twice", `
The cases of a switch are tried in order and the first that matches is taken, so a
second case with the same constant can never be chosen. A switch has at most one
default clause.

Example of the mistake:

    func name(n int) string {
        switch n {
        case 1:
            return "one"
        case 1:
            return "uno"
        }
        return "many"
    }

Remove one of the two cases, or correct its value.
`},
	{InvalidIndex, "an index that cannot be used", `
Strings, arrays, slices and maps have elements. The index of a string, array or slice
is an integer that is not negative. A constant index must also be inside an array or a
constant string, whose lengths are known when the program is compiled.

Example of the mistake:

    func main() {
        var days [7]int
        println(days[7])
    }

The elements of an array of 7 are numbered 0 to 6:

    println(days[6])
`},
	{InvalidSlice, "a slice expression that cannot be used", `
x[low:high] takes part of a string, an array or a slice. The bounds are integers that
are not negative, low is at most high, and constant bounds must be inside an array or a
constant string. An array must be held by a variable to take a window of it.

Example of the mistake:

    func main() {
        s := []int{1, 2, 3}
        println(len(s[2:1]))
    }

Write the bounds in order:

    println(len(s[1:2]))
`},
	{InvalidLiteral, "a composite literal that is not well formed", `
A composite literal builds a struct, an array, a slice or a map. A struct literal names
every field it sets, or names none and gives all of them in order. An array literal has
no more elements than the array. A map literal gives each key once. No field or index is
set twice.

Example of the mistake:

    type Point struct{ X, Y int }

    func main() {
        p := Point{1}
        println(p.X)
    }

Name the field, and the others start at their zero value:

    p := Point{X: 1}
`},
	{InvalidRange, "a range loop that cannot be written that way", `
A loop can range over a number, a string, an array, a slice or a map. It has at most
two variables: the index or key, and the element. A loop over a number has one.

Example of the mistake:

    func main() {
        for i, v := range 10 {
            println(i, v)
        }
    }

A loop over a number counts from 0:

    for i := range 10 {
        println(i)
    }
`},
	{InvalidArgument, "an argument that a builtin function cannot take", `
Each builtin function accepts certain types: len takes a string, array, slice or map;
cap an array or slice; append and copy slices; delete a map and a key; make a slice or
map type and sizes; min and max numbers or strings; print and println numbers, strings
and booleans.

Example of the mistake:

    func main() {
        n := 5
        println(len(n))
    }

Pass a value of a type the builtin accepts.
`},
	{AppendNotAssigned, "a call of append whose result does not go back to the slice", `
append may move the elements to a larger buffer, and then the slice it was given is no
longer valid. In comeback a slice has one owner, so the result of append must be
assigned back to the very place the first argument came from.

Example of the mistake:

    func main() {
        s := []int{1, 2}
        t := append(s, 3)
        println(len(t))
    }

Assign the result back:

    s = append(s, 3)
    println(len(s))

A first argument that is not a place, such as a literal or the result of a call, has no
owner to go back to, and its result may go anywhere.
`},
	{InvalidShift, "a shift that cannot be computed", `
The operators << and >> move the bits of an integer. The value shifted must be an
integer, and the count an integer that is not negative.

Example of the mistake:

    func main() {
        f := 1.5
        println(f << 2)
    }

Shift an integer:

    println(int(f) << 2)
`},
	{NotComparable, "a comparison of values that cannot be compared", `
The operators == and != are defined on numbers, strings, booleans, and on structs and
arrays made of those. Slices and maps have no ==, and neither has a struct or array that
holds one. The key type of a map, and the value of a switch, must be comparable.

Example of the mistake:

    func main() {
        a := []int{1, 2}
        b := []int{1, 2}
        println(a == b)
    }

Compare the lengths and then the elements, one by one.

A value compared with an interface value, or with an optional of one, is stored in an
interface first. When its own type has no ==, the comparison could only stop the program
with a panic, so it is reported here. A switch compares its value with each case using
==, and the same holds for each case. A result is never compared: it is handled first.
`},
	{InvalidArrayLength, "an array length that is not a constant count", `
The length of an array is part of its type, so it must be known when the program is
compiled: a constant integer that is not negative. The form [...]T takes its length
from the elements of a literal, and can be written only there.

Example of the mistake:

    func main() {
        n := 4
        var a [n]int
        println(len(a))
    }

Use a constant, or a slice when the length is known only when the program runs:

    a := make([]int, n)
`},
	{MultipleValues, "a call that returns several values used where one is needed", `
A call of a function with several results yields all of them together. It can stand on
the right of an assignment to as many places, be returned from a function with the same
results, or be the only argument of a call that takes them all. Anywhere else, one value
is needed.

Example of the mistake:

    func pair() (int, int) { return 1, 2 }

    func main() {
        println(pair() + 1)
    }

Take the values apart first:

    a, b := pair()
    println(a + b + 1)
`},
	{OwnerResliced, "a slice that owns its buffer resliced from the front", `
A slice variable owns its buffer and always starts at the buffer's first element. It can
be shortened at the end, as in s = s[:n]. Moving its start, as in s = s[1:], is an error.

Example of the mistake:

    func main() {
        s := []int{1, 2, 3}
        s = s[1:]
        println(len(s))
    }

Look at the rest through a new variable, which is a window into the slice:

    rest := s[1:]
    println(len(rest))

Or keep an index that says where the part still needed starts.
`},
	{RangeCopiesMove, "a range loop that would copy values of a move type", `
The second variable of a range loop is a copy of each element. A type that holds a
slice or a map is a move type: each value has one owner, and comeback never copies one
silently.

Example of the mistake:

    func main() {
        rows := [][]int{{1, 2}, {3}}
        for _, row := range rows {
            println(len(row))
        }
    }

Loop over the indices and use each element in place:

    for i := range rows {
        println(len(rows[i]))
    }
`},
	{InvalidVariadic, "a misuse of the three dots", `
In a declaration, the last parameter of a function may be written name ...T, and then
takes any number of arguments. In a call, a slice followed by ... passes its elements as
those arguments. The dots cannot be used on another parameter, on a result, in a call of
a function that has no such parameter, or together with separate values.

Example of the mistake:

    func sum(nums ...int, scale int) int {
        return scale
    }

Put the variadic parameter last:

    func sum(scale int, nums ...int) int {
        return scale
    }
`},
	{BlankValue, "the blank name used as a value", `
The blank name _ takes a value and drops it. It can stand on the left of an assignment
or declaration, and nothing can be read from it.

Example of the mistake:

    func main() {
        _ = 3
        println(_)
    }

Give the value a name if it is needed later:

    x := 3
    println(x)
`},
	{NoneWithoutType, "none where no optional type is expected", `
none stands for the absent value of an optional type, written T?. It has no type of its
own: it takes the type of the place it is written to. Where nothing names an optional
type, as in x := none, the compiler cannot tell what is absent.

Example of the mistake:

    func main() {
        x := none
        println(x == none)
    }

Say which optional type is meant, in the declaration or with a conversion:

    var x int? = none

    x := int?(none)
`},
	{MayBeAbsent, "an optional or a result used as the value it may hold", `
A value of type T? is a T or nothing, and a value of type T ! E is a T or an error. Neither
can be used as a T until the program has said what happens in the other case. This is
what replaces nil: the compiler checks every use.

Example of the mistake:

    func find(id int) string? {
        if id == 1 {
            return "ada"
        }
        return none
    }

    func main() {
        name := find(2)
        println(len(name))
    }

Give a value to use in its place, leave the function, or test for presence:

    name := find(2) or { "nobody" }

    name := find(2) or return

    if name := find(2) {
        println(len(name))
    }

or binds tighter than a prefix operator. In -count(k) or { 0 }, where count returns an
int?, the or supplies the fallback first and the minus is applied to what it yields.
Parentheses around the operator turn that around, and then the minus meets a value that
may not be there:

    n := (-count(k)) or { 0 }    // rejected
    n := -count(k) or { 0 }      // the fallback first, then the minus
`},
	{NeverAbsent, "a test for absence on a value that is always there", `
or, a test for presence written if v := x, and a comparison with none all ask whether a
value is there. They apply to an optional (T?) and, the first two, to a result (T ! E). A
value of any other type is always there, so the test could never choose the other way.

Example of the mistake:

    func main() {
        n := 3
        m := n or { 0 }
        println(m)
    }

Remove the test:

    m := n

Go's form of if with a declaration takes a condition after a semicolon:

    if v := compute(); v > 0 {
        println(v)
    }
`},
	{IgnoredError, "a result whose error is ignored", `
A function declared with ! E can fail, and a call of it yields a value or an error. Calling
it as a statement would drop the error without a trace, so it is not allowed. Every error
is handled, passed on, or discarded in writing.

Example of the mistake:

    type DiskFull struct{}

    func save(text string) ! DiskFull {
        return DiskFull{}
    }

    func main() {
        save("notes")
    }

Handle the error, pass it on to the caller, or discard it where a reader can see it:

    save("notes") or {
        println("not saved")
    }

    save("notes") or return

    _ = save("notes")

A test for presence on a result, if v := f(), needs its else block for the same reason:
without it the error would be dropped without a word. The else block sees the error as
err, and it may be empty, which is the written discard:

    if n := parse(text) {
        println(n)
    } else {
    }
`},
	{ErrorDiscarded, "or return in a function that cannot return the error", `
or return passes an error on to the caller of the enclosing function. That works only when
the enclosing function is itself declared with an error type. In a function that returns
nothing, a plain value or an optional, the error would have nowhere to go.

Example of the mistake:

    type BadNumber struct{}

    func parse(s string) int ! BadNumber {
        return BadNumber{}
    }

    func show(s string) {
        n := parse(s) or return
        println(n)
    }

Declare that the function can fail, or handle the error in a block:

    func show(s string) ! BadNumber {
        n := parse(s) or return
        println(n)
    }

    func show(s string) {
        n := parse(s) or {
            println("not a number")
            return
        }
        println(n)
    }
`},
	{ErrorTypeMismatch, "or return with an error of another type", `
or return passes the error on as it is, so its type must be assignable to the error type
of the enclosing function: the same type, an interface it implements, or a union it is a
member of.

Example of the mistake:

    type BadNumber struct{}
    type BadFile struct{}

    func parse(s string) int ! BadNumber {
        return BadNumber{}
    }

    func load(path string) int ! BadFile {
        n := parse(path) or return
        return n
    }

Say which error the caller gets, in a block:

    func load(path string) int ! BadFile {
        n := parse(path) or {
            return BadFile{}
        }
        return n
    }
`},
	{AbsenceNotReturned, "or return on an optional in a function that cannot return absence", `
On an optional, or return passes the absence on: the enclosing function returns none, or
simply returns when it has no result. A function that returns an error, or a value that is
not optional, has no way to say "nothing here", so the program has to say what is returned.

Example of the mistake:

    type NotFound struct{}

    func find(id int) string? {
        return none
    }

    func greet(id int) ! NotFound {
        name := find(id) or return
        println("hello", name)
    }

Name the error, or the value, in a block:

    func greet(id int) ! NotFound {
        name := find(id) or {
            return NotFound{}
        }
        println("hello", name)
    }
`},
	{OrBlockEnd, "an or block that neither leaves nor gives a value", `
Where the value of x or { ... } is used, the block has to supply what is missing. It either
leaves, by ending in return, break, continue or a call of panic, or it ends in an
expression of the type that is wanted, which becomes the value.

A block may simply end only where no value is wanted: after a function declared ! E with
no value, or when the whole expression is a statement.

Example of the mistake:

    func find(id int) string? {
        return none
    }

    func main() {
        name := find(2) or {
            println("nobody with that number")
        }
        println(name)
    }

End the block with a value, or leave:

    name := find(2) or {
        println("nobody with that number")
        "nobody"
    }

    name := find(2) or {
        println("nobody with that number")
        return
    }
`},
	{IndistinctResult, "a result type whose value and error cannot be told apart", `
Wherever a T ! E is expected, a value of type T means success and a value of type E means
failure: return n succeeds and return err fails, with no keyword to say which. That only
works when no expression can be both, so a result type in which either type is assignable
to the other is rejected where it is written.

Example of the mistake:

    func parse(s string) int ! int {
        return 0
    }

Give the error a type of its own:

    type BadNumber struct {
        code int
    }

    func parse(s string) int ! BadNumber {
        return 0
    }
`},
	{AmbiguousWrap, "a value that fits more than one alternative", `
A value is wrapped by itself when it is stored where a result (T ! E) or a union is
expected: it becomes the value, the error, or the one member it is assignable to. When it
is assignable to more than one of them, as a constant without a type is to two numeric
types, the compiler does not guess.

Example of the mistake:

    type Number interface {
        int | float64
    }

    func main() {
        var n Number = 1
        _ = n
    }

Say which one is meant with a conversion:

    var n Number = int(1)

    var n Number = float64(1)

An optional stored in an optional interface is the same kind of question. In

    var count int? = none
    var o any? = count

the any could hold the optional itself, and o would then be there although count is
absent; or count could be unwrapped, and o be absent with it. Say which is meant: any(count)
stores the optional itself, and a test for presence stores what it holds:

    var o any? = none
    if v := count {
        o = v
    }
`},
	{NoZeroValue, "a variable of a type without a zero value, declared without a value", `
A variable declared without a value starts at the zero value of its type: 0, the empty
string, none for an optional. A result (T ! E), a union and an interface have no zero
value, because there is no value, member or implementation that the compiler could pick
on the programmer's behalf. The same holds for a struct or an array that holds one.

Until a later version of cb follows a variable from its declaration to its first
assignment, such a variable takes its value where it is declared. This also applies to a
named result, to the elements that make creates, and to a field or an element that a
literal leaves out.

Example of the mistake:

    type Shape interface {
        Circle | Square
    }

    type Circle struct{ r int }
    type Square struct{ side int }

    func main() {
        var s Shape
        s = Circle{1}
        _ = s
    }

Give the value in the declaration:

    var s Shape = Circle{1}
`},
	{NothingToBind, "a name for something that is not there", `
An or block may name the error it handles, as in or e { ... }, and a test for presence
names the value, as in if v := x { ... }. An optional carries no error, and a function
declared ! E yields no value on success, so in those places there is nothing to name.

Example of the mistake:

    func find(id int) string? {
        return none
    }

    func main() {
        name := find(2) or e {
            return
        }
        println(name)
    }

Leave the name out:

    name := find(2) or {
        return
    }
`},
	{NotAMember, "a type that is not a member of the union", `
A closed union holds exactly one of the types it lists. A type assertion x.(T) and the
cases of a type switch can only ask for one of those members: the value can never be of
any other type.

Example of the mistake:

    type Shape interface {
        Circle | Square
    }

    type Circle struct{ r int }
    type Square struct{ side int }
    type Triangle struct{ a, b, c int }

    func main() {
        var s Shape = Circle{1}
        t := s.(Triangle) or return
        println(t.a)
    }

Ask for a member, or add the type to the union:

    c := s.(Circle) or return

    type Shape interface {
        Circle | Square | Triangle
    }
`},
	{NotExhaustive, "a type switch that does not cover every member of a union", `
A type switch over a closed union must have a case for every member, or a default. When a
member is added to the union, every switch without a default stops compiling, which is how
the compiler shows each place that has to deal with the new member.

Example of the mistake:

    type Shape interface {
        Circle | Square
    }

    type Circle struct{ r int }
    type Square struct{ side int }

    func area(s Shape) int {
        switch v := s.(type) {
        case Circle:
            return 3 * v.r * v.r
        }
        return 0
    }

Add the missing case, or a default:

    switch v := s.(type) {
    case Circle:
        return 3 * v.r * v.r
    case Square:
        return v.side * v.side
    }
`},
	{BadUnionMember, "a union with a member it cannot have", `
The members of a closed union are types that are not interfaces, each listed once. The
value of a union is stored as a tag that says which member it holds, and the member
itself, so every member has to be a type whose values can be stored directly.

Example of the mistake:

    type Shape interface {
        Circle | Square | Circle
    }

    type Circle struct{ r int }
    type Square struct{ side int }

List each member once:

    type Shape interface {
        Circle | Square
    }

A result, T ! E, cannot be a member either, nor can an optional of one. A result is
handled where it is made. Inside a union it would travel on as one more member, and a
union is stored in an interface value as the member it holds, where the error would be
forgotten without a word. List the value and the error as two members:

    type Parsed interface {
        int | ParseError
    }
`},
	{MisplacedTypeGuard, "x.(type) outside the header of a type switch", `
x.(type) is not an expression with a value. It is the header of a type switch, which runs
the case that names the type the value holds.

Example of the mistake:

    func describe(s Shape) {
        t := s.(type)
        println(t)
    }

Write a type switch, or ask for one type with a type assertion:

    switch v := s.(type) {
    case Circle:
        println("circle", v.r)
    case Square:
        println("square", v.side)
    }

    c := s.(Circle) or return
`},
	{NotAUnion, "a question about the type of a value whose type is known", `
A type assertion x.(T) and a type switch ask which type a value holds when the program
runs. That is a question only for a union or an interface value. The type of any other
value is known when the program is compiled, so there is nothing to ask.

Example of the mistake:

    func main() {
        n := 3
        m := n.(int) or return
        println(m)
    }

Use the value as it is:

    m := n
`},
	{DoesNotImplement, "a type that does not implement an interface", `
An interface lists methods. A type implements it when it has every one of them, under the
same name and with the same parameters and results; nothing has to be declared for that.
A value can be stored where the interface is expected only when its type implements it.

The message names the first method that stands in the way: one the type does not have,
one it has with another signature, or a name that is a field of the type and not a method.

Example of the mistake:

    type Shape interface {
        Area() float64
    }

    type Square struct{ side float64 }

    func (s Square) area() float64 {
        return s.side * s.side
    }

    func main() {
        var s Shape = Square{2}
        println(s.Area())
    }

Give the type the method the interface asks for:

    func (s Square) Area() float64 {
        return s.side * s.side
    }

The same holds for a union that lists methods: every member has to implement them, since
a method of the union can be called whichever member the value holds.

A union that lists no methods can still be stored in an interface when every one of its
members has the methods the interface asks for: it is stored as the member it holds. The
message then names the member that does not have one.
`},
	{BadInterface, "a mistake in the declaration of an interface", `
An interface asks for each method once. Its methods are those it lists and those of the
interfaces it embeds. Two of them may have the same name only when they come from embedded
interfaces and have the same signature; with two signatures no type could have both. Every
method has a name, and an interface cannot embed itself.

Example of the mistake:

    type Reader interface {
        Read() string
    }

    type Source interface {
        Reader
        Read() int
    }

Give one of the two methods another name, or the same signature:

    type Source interface {
        Reader
        ReadNumber() int
    }
`},
	{ImpossibleAssertion, "a question about a type that the value can never hold", `
A type assertion x.(T) and the cases of a type switch ask which type an interface value
holds. An interface value holds a value of a type that implements the interface. Asking
for a type that does not implement it has only one answer, so the question is a mistake.
The same goes for asking a union for an interface that none of its members implements.

Example of the mistake:

    type Shape interface {
        Area() float64
    }

    type Label struct{ text string }

    func describe(s Shape) {
        l := s.(Label) or return
        println(l.text)
    }

Label has no method Area, so no Shape is ever a Label. Ask for a type that implements the
interface, or give Label the method:

    func (l Label) Area() float64 {
        return 0
    }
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
