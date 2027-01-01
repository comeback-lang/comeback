package diag

// The codes of every diagnostic the compiler can produce. A code is never reused for a
// different problem. E00xx are lexical, E01xx syntactic, E02xx about names and types,
// E03xx about files and the external toolchain, E04xx about expressions and statements,
// E05xx about absence and errors, E06xx about interfaces and unions, E07xx about
// ownership and moves, E08xx about borrows and the aliasing rule, E09xx about
// packages, imports and `cb.mod`, E10xx about `unsafe`, raw pointers, cells and atomic
// operations, E11xx about `extern`, the package `c` and directives, E12xx about enums, E13xx
// about panics and `recover`, E14xx about type parameters, E15xx about views and shared
// values, and E16xx about goroutines, channels and `select`.
const (
	UnexpectedCharacter   = "E0001"
	UnterminatedString    = "E0002"
	UnterminatedRawString = "E0003"
	InvalidRune           = "E0004"
	UnterminatedComment   = "E0005"
	InvalidEscape         = "E0006"
	InvalidNumber         = "E0007"
	MarkInName            = "E0008"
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
	BadCleanup            = "E0223"
	BadNoCopy             = "E0224"
	ConstantWithCleanup   = "E0225"
	OverCleanupType       = "E0226"
	ClangNotFound         = "E0301"
	ClangUnsupported      = "E0302"
	ClangFailed           = "E0303"
	FileError             = "E0304"
	InternalError         = "E0305"
	WASISysrootNotFound   = "E0306"
	WASIToolMissing       = "E0307"
	ExternNotFound        = "E0308"
	ExternMismatch        = "E0309"
	LibraryNotFound       = "E0310"
	StaticPartMissing     = "E0311"
	CallNotFound          = "E0312"
	DebuggerNotFound      = "E0313"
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
	CopyChanged           = "E0437"
	TooLargeForTarget     = "E0438"
	NeverCleanedUp        = "E0439"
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
	MovedOutOfPlace       = "E0701"
	CannotClone           = "E0702"
	UsedAfterMove         = "E0703"
	UsedBeforeValue       = "E0704"
	BorrowMisplaced       = "E0801"
	MissingBorrow         = "E0802"
	NotBorrowable         = "E0803"
	DependentEscapes      = "E0804"
	OwnerOrWindow         = "E0805"
	WindowLength          = "E0806"
	CaptureEscapes        = "E0807"
	CallNeedsExclusive    = "E0808"
	HeldByLoop            = "E0809"
	ChangedWhileBorrowed  = "E0810"
	MovedWhileBorrowed    = "E0811"
	UsedWhileLent         = "E0812"
	BorrowOutlives        = "E0813"
	OperandsOverlap       = "E0814"
	LentAndNamed          = "E0815"
	CaptureRebound        = "E0816"
	ModeAsName            = "E0817"
	CopyHeldApart         = "E0818"
	WindowLentWhole       = "E0819"
	VarNotSlice           = "E0820"
	ReachedThroughTarget  = "E0821"
	FromNamesNothing      = "E0822"
	FromSeveral           = "E0823"
	FromNothingToBorrow   = "E0824"
	FromGiven             = "E0825"
	FromCopied            = "E0826"
	FromLentFunction      = "E0827"
	FromNotAValue         = "E0828"
	NoModule              = "E0901"
	BadModFile            = "E0902"
	PackageNotFound       = "E0903"
	PackageClauseDiffers  = "E0904"
	ImportCycle           = "E0905"
	InternalPackage       = "E0906"
	DotImport             = "E0907"
	UnusedImport          = "E0908"
	ImportOfProgram       = "E0909"
	NotExported           = "E0910"
	NotInPackage          = "E0911"
	PackageNotAValue      = "E0912"
	ImportCaseDiffers     = "E0913"
	MethodOnOtherPackage  = "E0914"
	BadImportPath         = "E0915"
	NoSourceFiles         = "E0916"
	SeveralDirectories    = "E0917"
	ConversionElsewhere   = "E0918"
	NoFileForTarget       = "E0919"
	TypeArgumentCount     = "E1001"
	NullWithoutType       = "E1002"
	OutsideUnsafe         = "E1003"
	UnsafeUnused          = "E1004"
	UnsafeNested          = "E1005"
	UntypedDeref          = "E1006"
	UnsafeFuncValue       = "E1007"
	UnsafeFuncNoCaller    = "E1008"
	CellUse               = "E1009"
	AtomicType            = "E1010"
	BadExtern             = "E1101"
	ExternType            = "E1102"
	ExternMode            = "E1103"
	ExternResult          = "E1104"
	ExternDiffers         = "E1105"
	ExternReserved        = "E1106"
	UnknownDirective      = "E1110"
	MisplacedDirective    = "E1111"
	DirectiveMisused      = "E1112"
	BuildLineUnreadable   = "E1113"
	BuildLineName         = "E1114"
	CFileRefused          = "E1115"
	CFileReads            = "E1116"
	CFileOptions          = "E1117"
	CSymbolTwice          = "E1118"
	CFileNotTaken         = "E1119"
	HeaderImport          = "E1120"
	HeaderNotFound        = "E1121"
	HeaderRefused         = "E1122"
	HeaderName            = "E1123"
	HeaderOpaque          = "E1124"
	EnumSameValue         = "E1201"
	NoSuchMember          = "E1202"
	EnumOperator          = "E1203"
	EnumSwitch            = "E1204"
	EnumConversion        = "E1205"
	BadEnum               = "E1206"
	RecoverDeferred       = "E1301"
	RecoverUnnamed        = "E1302"
	ResultAcrossPanic     = "E1303"
	ResultNotGiven        = "E1304"
	ResultUnsure          = "E1305"
	ResultLentBeside      = "E1306"
	RecoverInLoop         = "E1307"
	ConstraintAsType      = "E1401"
	BadConstraint         = "E1402"
	UnsatisfiedConstraint = "E1403"
	TypeArgCount          = "E1404"
	EmbeddedParam         = "E1405"
	GenericNotValue       = "E1406"
	TypeTooDeep           = "E1407"
	TypeNotFormed         = "E1408"
	NotInferred           = "E1409"
	ReceiverTypeParams    = "E1410"
	DeclaredAsParam       = "E1411"
	ReturnNotLent         = "E1501"
	LentNotOpened         = "E1502"
	ViewKept              = "E1503"
	ViewDeclared          = "E1504"
	FieldBorrows          = "E1505"
	ViewSource            = "E1506"
	ViewGiven             = "E1507"
	ViewOfItself          = "E1508"
	SharedWritten         = "E1509"
	NoLogInGraph          = "E1510"
	GoLends               = "E1601"
	ChannelDirection      = "E1602"
	SelectLoses           = "E1603"
	SelectBreak           = "E1604"
	SelectCase            = "E1605"
	OfOneGoroutine        = "E1606"

	// What does not stop a build.
	LinkerWarns      = "W0301"
	StrayAddress     = "W0302"
	EndlessRecursion = "W0303"
	CountsKept       = "W0304"

	// A signature that asks for more than the function needs.
	NeverWritten  = "W0310"
	NeverReplaced = "W0311"
	NeverMutates  = "W0312"
)

// Entry is the long explanation of one code, as `cb explain` prints it.
type Entry struct {
	Code  string
	Title string
	Text  string
}

var catalog = []Entry{
	{UnexpectedCharacter, "a character that cannot appear in a program", `
The source contains a character that is not part of any comeback token, or something that
is not text.

Example of the mistake:

    func main() {
        println("hi") #
    }

Remove the character. If it was meant to be text, put it inside a string literal:

    println("hi #")

A source file is UTF-8 text. Four things are refused everywhere in it, also in strings and
in comments, because editors do not show them or show something else: bytes that are not
valid UTF-8, a zero byte, a byte order mark that is not at the start of the file, and the
characters that control the direction of text, U+202A to U+202E and U+2066 to U+2069. With
one of these a line can be shown in another order than the one that is compiled. A string
that needs one of the four holds it as an escape sequence:

    println(len("a\x00b"), len("\uFEFF"), len("\xff"), len("\u202E"))

If all accented letters of a file are reported, or if the file is said to be in UTF-16, it
was saved in another encoding: open it in an editor and save it as UTF-8.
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
	{MarkInName, "a name written with a combining mark", `
A name holds letters and digits, as in Go. Unicode lets a text write some letters in
two forms that look the same: with one code point, as U+00FC for ü, or with a letter
followed by a combining mark, as u and U+0308. Some editors and systems save text in
the second form, the decomposed one, and a name written so holds a mark, which is
neither a letter nor a digit.

Example of the mistake, with ü saved as u and U+0308:

    über := 3

The message names the letter and its code points. Where each letter of the name has a
code point of its own, the fix writes the name in normalization form C, with one code
point for each letter; most editors can also be told to save files in that form. A
letter that Unicode writes only with a mark cannot stand in a name.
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

A package is every file of its directory, and a name that one file declares is known in
all of them. When the command names only some of the files, the rest are no part of the
build:

    cb build main.cb         and store.cb, beside it, declares what main.cb uses

The message then says which file declares the name. Name the directory in place of the
files: cb build . builds them all. A file that ends in _test.cb is a test of the package,
and a file whose name starts with _ or . is no part of it: what those declare cannot be
used by the program.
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

A cursor has the fields and the methods of the value that it is at, and so has a type that
is declared over one. A method of such a type needs a name that the value does not use:

    type At arena.Cursor[File, Node]

    func (a At) kind() int { return 1 }

Where Node has a field kind, a.kind would mean two things, so the method is given another
name.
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

The same holds for go greet() where a value is needed. It would be a channel on which the
result comes, and here none does. As a statement, go greet() starts the goroutine, and a
sync.WaitGroup tells when it has ended:

    var wg sync.WaitGroup
    wg.Go(func() { greet() })
    wg.Wait()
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

A variable that is given a value of a copied type is a copy. What is written to it changes
nothing else, so where nothing reads it the write is lost:

    for _, p := range points {
        p.x = 0
    }

Borrow the place with & to change it: for _, p := range &points, or p := &points[0].

One kind of variable needs no use: a variable that owns a value of a type with a cleanup
method, by itself or in a field, an element of an array or an optional. The end of its
scope runs the cleanup, which is what it was declared for:

    func update() {
        lock := mu.Hold()
        counter++
    }

A slice, a map or a pointer to such values, and a borrow of one, are reported like any
other variable.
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

An instance of a type with type parameters holds what its declaration says, with the
type arguments in place. A Box[T] that is declared as struct { v T } holds a T, so a
type cannot hold a Box of itself either:

    type Box[T any] struct {
        v T
    }

    type Rec struct {
        b Box[Rec]
    }

The message shows the chain from the type back to itself. Behind a pointer or in a
slice the same instance is fine: *Box[Rec]? and []Box[Rec] hold no Rec in place.

An alias, declared with =, is replaced by the type it stands for wherever it is written.
So it cannot be made of itself, not even behind a pointer or in a slice:

    type Rows = []Rows

Declare a type of its own, which has a name that its parts can refer to:

    type Rows []Rows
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

A cleanup method counts as called wherever a value of its type may die, though no
program names it: in a function that makes or receives such a value. So a variable also
depends on what the cleanup methods of those types read.

    type Res struct{ id int }

    func (r inout Res) cleanup() {
        println(label)
    }

    func pick() string {
        x := Res{id: 1}
        return "res " + string(rune(48+x.id))
    }

    var label = pick()

Here x dies at the end of pick, its cleanup method reads label, and label is still being
computed. Let the cleanup method read nothing that is computed with the help of its type.

A member of a closed enum that is given no value has the value of the member above it
plus one, so it depends on that member though it does not name it:

    type Order enum {
        First = Second + 1    // Second counts on from First
        Second
    }

Give one of the two a value that does not need the other. An enum is also not complete
before the value of every member is known, so the value of a member cannot need a value
of the enum's own type, as len([2]Order{}) would, or a type that holds one. A constant
with no type that stands beside a member would have to be a member too, and which values
the enum has is not known yet:

    type Level enum {
        Low
        High = Low == 0    // is 0 a member of Level? not known here
    }

Inside the declaration, compute with the number of a member: int(Low) is an integer
constant, and the value of a member is one.
`},
	{BadEntrySignature, "a main or init function with parameters or results", `
The functions main and init are called by the start of the program, which passes
nothing and expects nothing back. Both are declared without parameters and results.

The name init belongs to these functions. A package declares nothing else with it:
not a variable, a constant or a type, and an import is not known by it either.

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

A member of a closed enum is no name of its type. The members are constants of the
package that declares the enum, as the constants of a const block are, so a member is
written by its name alone, and with the package from outside it:

    type State enum {
        Idle
        Running
    }

    s := State.Idle        // write: s := Idle

From another package the member of wire.Opcode is wire.Query, not wire.Opcode.Query.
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

The same holds for a method that an interface lists as sink, where a struct embeds the
interface. To implement the interface, the struct declares the method itself and gives
the field away by name.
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

A method of a type with type parameters is declared once, for every instance of the
type. So no method is declared on another name for one instance:

    type Pair[A, B any] struct {
        a A
        b B
    }

    type IntPair = Pair[int, int]

    func (p IntPair) Sum() int {
        return p.a + p.b
    }

Declare it on the type, func (p Pair[A, B]) ..., where every instance can have it, or
write a function that takes an IntPair. The same holds for an alias with type parameters,
as type Same[T any] = Pair[T, T].

A cursor is the one instance that has methods of its own. The package that declares the
graph declares them, on another name for the cursor or on the cursor as it is written out:

    type NodeAt = arena.Cursor[File, Node]

    func (n NodeAt) Text() string { ... }

The receiver is taken in the default mode, since a cursor only reads its graph.
`},
	{BadCleanup, "a cleanup method that is declared or used the wrong way", `
A type may declare a cleanup method. The compiler calls it when the owner of a value of
that type dies: at the end of the block of a local variable, when a value is assigned
over, when the slice or the struct that holds it is freed. It is how a file is closed
and a lock released without a line of code at every exit.

    type File struct{ fd int }

    func (f inout File) cleanup() {
        if f.fd >= 0 {
            println("closing", f.fd)
            f.fd = -1
        }
    }

The method has one shape. Its receiver is inout: it is called on the value itself and
leaves it in place, and the fields are freed after it returns. It has no parameters,
since the compiler has nothing to pass, and no results, since an error would have
nowhere to go. For the same reason it has no type parameters of its own; a type with
type parameters may declare one, func (g inout Guard[T]) cleanup(), and every instance
then has it.

Example of the mistake:

    func (f File) cleanup() ! error {
        return
    }

The name is reserved for this one use. A program cannot call the method, name it as a
value, or list it in an interface, so nothing is cleaned up twice:

    f := File{fd: 3}
    f.cleanup()

Nor can the method give its receiver a new value as a whole, with an assignment, ++,
--, a compound assignment, swap, replace or take. The value the receiver held would be
cleaned up again where it is replaced, which calls the method again with no end, and the
new value would never be cleaned up. The fields may be changed one by one:

    func (f inout File) cleanup() {
        f = File{fd: -1}
    }

For the same reason the method does not lend its receiver whole for writing, as in
reset(&f) with a parameter declared inout: the function could assign it. Nor does it
lend it to a parameter of an interface type declared inout, whose inout methods are lent
the value whole, nor to a local variable, as in b := &f, which an assignment or a call
could give a new value. It may lend a field, as in flush(&f.buf), and give the receiver
without & to a parameter that only reads. A receiver of a slice type may be lent to a
parameter declared inout without var, which takes a window and writes the elements only;
a parameter declared inout var could grow the slice, and is refused.

A receiver of a slice type keeps its length: the elements are cleaned up when the method
returns, so it takes none of them out with pop, and does not grow the slice with append.

Nor does the method call on its receiver a method that may give the receiver a new
value: one that assigns it, gives it to swap, replace, take or pop, lends it whole for
writing, lets a variable borrow it whole, or calls such a method on it in turn. Reset
assigns its receiver here:

    func (f inout File) Reset() { f = File{fd: -1} }

    func (f inout File) cleanup() {
        f.Reset()
    }

The message follows the calls to the statement that gives the new value. A method that
changes fields one by one may be called, and so may one that only reads, and a method
of a slice type whose receiver is declared inout without var, which takes a window.

To release a value before its block ends, let its owner end: give the value to a
function that takes it as a sink parameter. For something a program does on purpose and
that can fail, declare a method under another name:

    func (f sink File) Close() ! error {
        return
    }

A type with a cleanup method is a move type, whatever its fields are: a copy would be
released twice. For the same reason clone does not accept it, and a field cannot be
moved out of its values.
`},
	{BadNoCopy, "nocopy used as something else than the type of a field", `
nocopy is a predeclared type that holds nothing and takes no space. It has one use: a
struct with a field of this type is a move type. That is how a type says that a copy of
its values would be a bug, as for a token that must be handed in once.

    type Token struct {
        id int
        _  nocopy
    }

    func main() {
        t := Token{id: 1}
        u := t
        println(u.id)
    }

Here u := t moves the token: t cannot be used afterwards. Without the marker a Token
would be a copy type, since an int is one.

nocopy is not the type of a variable, a parameter, an element or a result: there is no
value of it to hold.

Example of the mistake:

    var mark nocopy

Declare a struct with the marker and use that type. The marker unsafe.NoShare, which says
that one goroutine at a time may reach a value, stands in the same place and in no other.
`},
	{ConstantWithCleanup, "a constant of a type with a cleanup method", `
A constant cannot have a type with a cleanup method. A constant is not a value that
lives somewhere: every use of it makes a new value of its type, and the cleanup method
of each of those values runs where it dies. A constant that stands for a resource would
release the resource once for every place that names it.

Example of the mistake:

    type Fd int

    func (f inout Fd) cleanup() { println("closing", int(f)) }

    const Std Fd = 1

A program that writes Std twice would close descriptor 1 twice, and a package that
exports Std would let every other package do the same.

To name a value that the package makes, declare a function that makes it, so that each
call is a value with one owner:

    func Std() Fd { return 1 }

To name only the number, leave the type out. The constant is then untyped, and a value
of Fd is made where the constant is given that type, which only the package that
declares Fd may do:

    const std = 1
`},
	{OverCleanupType, "a type declared over a type with a cleanup method", `
A type that is declared over another type has what that type is declared as, and none
of its methods. The cleanup method is one of them. So a type declared over a type with
a cleanup method would hold what the other holds, a file that is open or memory that
some other code handed out, and nothing would release it when the value dies.

Example of the mistake:

    type File struct {
        name string
    }

    func (f inout File) cleanup() { println("closing", f.name) }

    type Log File

A Log made from a File would carry the name of a file that nobody closes for it.

To make a type of your own that still closes the file, embed the type. The new type
holds a File, the cleanup method of the File runs when a value of the new type dies,
and the methods of File are reached through it:

    type Log struct {
        File
    }

To give the type a second name and nothing else, declare an alias. Both names are then
one type:

    type Log = File

The same holds for a type with type parameters and for an instance of one: declare
type Shelf[T any] struct { Box[T] } where Box has a cleanup method, not
type Shelf[T any] Box[T].

A type declared over a type that only holds such a value, as a field or as an element,
is fine: the value it holds keeps its cleanup method.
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

cb also refuses two kinds of files itself. It reads as a source file, or as cb.mod, only
a regular file or a link to one: a device, a named pipe or a socket under such a name
could make it read without end or wait without end, and a folder from anyone may hold
one, while cb check runs on every folder an editor opens. And it reads no such file
larger than 64 MiB, so that no folder can make it run out of memory. Remove the file, or
give it a name that does not end in .cb; a source that large is most likely made by a
program, and can be split over several files of its package.

The code is also given when the environment variable CB_CACHE does not say where to keep
the object files that clang makes. It takes the full path of a directory, or off:

    CB_CACHE=/var/tmp/my-cache cb build hello.cb
    CB_CACHE=off cb build hello.cb
`},
	{InternalError, "cb made a mistake of its own", `
The program passed every check, and cb then found that what it had produced from it was
wrong. This is always a defect in cb, never in the program.

cb checks its own work between its passes so that such a defect stops the build with a
message, where it could otherwise give a program that runs and does the wrong thing.

Please report it, with the program that triggered it. Changing the statement the message
points near often gets a build through in the meantime.

One form of the message is about a function with type parameters. Its body is checked
once, for every type that its type parameters admit, and each function that is made of
it for a list of type arguments is checked again. When the second check finds what the
first did not, the first one missed a rule. The message names the function with its type
arguments and shows what was found; the program is refused, since cb cannot tell which
of the two checks is right.
`},
	{WASISysrootNotFound, "the WASI sysroot was not found", `
A program built with --target=wasm32-wasip1 is a WebAssembly module for WASI, and clang
links it with wasi-libc, the C library of WASI. wasi-libc lives in a directory of its
own, the sysroot, and none was found.

cb looks in the directory that the environment variable CB_WASI_SYSROOT names, and
otherwise where packages install it: /usr/share/wasi-sysroot (Arch Linux, Debian and
Ubuntu), /opt/wasi-sdk/share/wasi-sysroot (wasi-sdk), and share/wasi-sysroot under
/opt/homebrew or /usr/local (Homebrew). Install the package wasi-libc, or unpack the
sysroot of a release of wasi-sdk and name it:

    CB_WASI_SYSROOT=$HOME/wasi-sysroot cb build --target=wasm32-wasip1 hello.cb
`},
	{WASIToolMissing, "clang lacks a part it needs to link for WebAssembly", `
Besides the sysroot, clang needs two parts of LLVM to link a WebAssembly module: the
linker wasm-ld, which comes with lld, and its compiler runtime for wasm32, a small
library of routines the generated code calls. Both must belong to the same LLVM as
clang. The message says which one is missing and names its package.
`},
	{ExternNotFound, "the linker found no function for an extern declaration", `
An extern declaration promises that C has a function of that name, in the C library or in
a library that the program names. The compiler cannot look: the promise is checked last,
by the linker, when it puts the program together. This message is the linker saying that
it found no such function, shown at the declaration that named it.

Example of the mistake:

    extern func get_pid() c.int

    func main() {
        unsafe {
            println(int(get_pid()))
        }
    }

The name of an extern function is the name the function has in C, letter for letter:

    extern func getpid() c.int

A directive says which function of C is meant where the name in comeback is another one:

    //cb:symbol getpid
    extern func processID() c.int

Things to check:

  * the spelling, against the C header that declares the function;
  * that the name is a function. Much of a C header is macros, which exist only for the
    C compiler: errno is one, and c.Errno() is how comeback reads it;
  * that the function is in the C library. The program names every other library that it
    needs, above the import of what the library holds, as with //cb:link sqlite3,
    also one that another library brings along, as libpng does with zlib;
  * the target. wasi-libc leaves out what WebAssembly cannot do, such as processes and
    signals;
  * a header that holds the function itself, with its body, as a library that is all in one
    header does. A program gets the functions of a header that are static or inline. One
    that is neither belongs into one C file of the program: write a file in the folder of
    the package that includes the header, in the way that the header describes.

A function that is declared and never called is not looked for, so a declaration that
no call uses causes no such message.
`},
	{ExternMismatch, "an extern declaration that differs from the function of C", `
An extern declaration says what a function of C takes and returns, and the compiler
cannot look at the function to check it. For WebAssembly the linker can: there a
function carries the values it takes and returns, and a call with other values cannot
work. The linker puts a trap in the place of such a call, so the program would stop at
its first call of the function. cb reports it at the declaration and builds nothing.

Example of the mistake, built with --target=wasm32-wasip1:

    extern func labs(n int64) int64

In C the function is long labs(long), and a long has 32 bits in WebAssembly. The type
of package c has the width the target gives it:

    extern func labs(n c.long) c.long

Things to check, against the C header that declares the function:

  * a type whose width follows the target: long, size_t, ssize_t and every pointer
    have 32 bits in WebAssembly. Write c.long, c.size_t, c.ssize_t and a raw pointer,
    never int64, uint64 or uintptr, which have 64 bits everywhere;
  * the number of parameters;
  * the result: a function that returns nothing is declared with no result.

A function that a C file of the package defines is compared with its declaration on every
target, since cb compiles the file and knows what the function takes. It is compared too in
the way it is called: an attribute such as ms_abi, vectorcall or preserve_most has a
function look for its values in other registers than C, and an extern function cannot be
called so. The other way round, a C file that calls a function of the program by its name in
C passes what the program takes.

Of a struct that crosses by value, the declaration has the fields that C has, in the same
order, and C has it at the same place in memory: a struct with _Alignas(16) in C has no twin
in comeback. What is compared is the way in which the struct crosses, and that does not show
everything. Two small fields that share a register cannot be told apart, so a struct of an
int and a float, declared as one of a float and an int, is not found. Neither is a large
struct with other fields of the same kind and size as a whole, nor a small field, such as a
char, that the declaration leaves out where there is room between two others. Where the
header of the library declares the struct, the import of that header leaves nothing to
compare.

For a function of a library the same declaration links without a word on the other systems
cb builds for, where a symbol is a name and nothing more, and the call is then wrong in ways
the compiler cannot see. The types of package c are what keeps one declaration right on
every target.
`},
	{LibraryNotFound, "a library of C that the linker does not find", `
A directive above an import names the libraries of C that a package needs, and the linker
looks for each in the folders of the system. This message is the linker saying that none
of them holds the library.

Example of the mistake, on a machine that has no SQLite for building programs:

    //cb:link sqlite3
    import "c"

The name is right when the file is called libsqlite3.so, libsqlite3.a, libsqlite3.dylib or
libsqlite3.tbd: the directive has it without lib in front and without the ending.

Many systems pack a library in two parts: the file that programs load when they run, and
what is needed to build one. A machine on which programs with SQLite run may lack the
second part, which Debian and Ubuntu call libsqlite3-dev and Fedora calls sqlite-devel.

A library that lies in a folder of its own is found when the folder is named:

    cb build --c-lib=/opt/sqlite/lib

The folder is given by whoever builds, and never by the source: a package that is taken
from elsewhere cannot say from where the machine takes its libraries.

A program that is built with --link=static holds its libraries as a part of itself, so only
libsqlite3.a will do. On Linux it has to be one that was built for musl, which systems do
not install. The simplest way is to put the source of the library into the folder of a
package, where cb compiles it with the program.
`},
	{StaticPartMissing, "a part that a static program needs was not found", `
A program that is built with --link=static is one file, which runs on any Linux of the same
processor. Its C library is musl, which is made for that: glibc still loads files of the
machine when a program that it is linked into runs, and they have to be those of the same
glibc.

cb looks for musl in the folder that the environment variable CB_MUSL_SYSROOT names, and
otherwise where packages install it. Install the package, which is called

    musl-dev                      on Debian and Ubuntu
    musl-devel, musl-libc-static  on Fedora
    musl                          on Arch Linux

or install musl from its source, and name the folder:

    CB_MUSL_SYSROOT=/usr/local/musl cb build --link=static hello.cb

Another part comes with gcc: libgcc_eh.a, which brings a panic out of the functions that it
leaves. The message says which part is missing.
`},
	{CallNotFound, "C code calls a function that the linker does not find", `
A C file of the program, or a library that the program names, calls a function that nothing
in the program has. A header says that the function exists, and only the linker finds out
whether something brings it.

Example of the mistake, in a C file of a package:

    #include <zlib.h>

    long packed(const unsigned char *data, long size) {
        return compressBound(size);
    }

The function belongs to zlib, and no file of the package names that library:

    //cb:link z
    import "c"

A library that was put into an archive, such as libssl.a, does not say which others it
needs. They are named behind it: //cb:link ssl crypto.

In a program that is built with --link=static the function may be one that only glibc has.
Names such as fcntl64 or __memcpy_chk in the message mean that the library was built for
glibc: build it for musl, or put its source into the folder of a package.
`},
	{DebuggerNotFound, "the debugger LLDB was not found", `
cb debug builds a program and starts LLDB, the debugger of LLVM, with what it needs to show
the values and the goroutines of comeback. No LLDB was found on this machine, or the part
of it that the message names is missing.

Install the package that is usually named lldb, of LLVM 20 or a later one. On macOS it
comes with the command line tools of Xcode:

    xcode-select --install

cb takes the LLDB that lies beside clang, and where there is none a program named lldb on
the path. To use another one, set the environment variable CB_LLDB to it:

    CB_LLDB=/usr/lib/llvm-22/bin/lldb cb debug hello.cb

An editor speaks with a second program of LLDB, which is called lldb-dap and lies beside
the first one.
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

The type of a function says how each parameter is passed: in the default mode, by inout,
by inout var or by sink. That is what a call does with its arguments, so two function
types that pass a parameter differently are two types. One of them can stand for the
other in a single case: a function that takes a slice by inout where one that takes it
by inout var is asked for. Whoever calls it through the second type lends the variable
that owns the slice, and a function that only writes elements is content with that.

    type Editor func(s inout var []int)

    func zero(s inout []int) {
        for i := range s {
            s[i] = 0
        }
    }

    func push(s inout var []int) {
        s = append(s, 9)
    }

    func main() {
        xs := []int{1, 2, 3}
        var e Editor = zero
        e(&xs)
        var w func(s inout []int) = push
        w(&xs[1:])
    }

The first declaration is right. The second is the mistake: push may grow its parameter,
and through w it is called with a window, which cannot grow. Nothing mends that but a
type for w that says inout var.

The rule is for one function at a time, as a value. A []func(s inout []int) is not a
[]Editor, and a variable that holds a function that takes inout is not lent with & where
a variable of type Editor is asked for, by a parameter that is declared inout var: in
both cases a function that grows its parameter could be stored where the other type lets
a window be lent. A parameter e inout Editor, without var, only calls what it is lent
and stores nothing there, so &w is lent to it. Between two function types that both have
a name, the conversion is written out: Editor(w).

The type of a function says what its result borrows from, too. A function with a from
clause lends its caller a place of what it was passed, or a value that refers to it,
and one without the clause gives a value that the caller owns:

    func first(es []Entry) Entry from es { return es[0] }

    func use(f func(es []Entry) Entry) { ... }

    use(first)               refused: the caller in use would free what first only lends
    use(func(es []Entry) Entry { return clone(first(es)) })

So a function with the clause stands for none without it, for none that names another
parameter, and the other way round. Where each result has a clause of its own, the two
types say the same of every result.

A view refers to its data, and a struct that owns the same fields has them for itself, so
the one does not stand for the other. A view that can be kept has a method that makes the
owner, named Own by convention:

    rows = append(rows, row)            refused, where rows holds the owned form
    rows = append(rows, row.Own())

The type of a function also says whether a call may change what the function captured.
A func() int promises that it changes nothing, so it is called through any place that
can be read. A function literal that assigns a variable of the function around it,
lends one for writing or calls a mutating func it captured, and a method value of a
method with an inout receiver, have the type mutating func() int, and a call through
one is a write of the place that holds it.

    func counter() func() int {
        n := 0
        return func() int {
            n++
            return n
        }
    }

The literal changes n, so it is a mutating func() int, and the result of counter
promises that a call changes nothing. The declaration says what the function is:

    func counter() mutating func() int {

A function that promises can stand where a mutating func is asked for, never the other
way round. A variable that holds the one is lent with & as the other to a parameter that
only calls it, one that is declared inout without var, and is not lent to a parameter
that is declared inout var, which may store in the variable a function that changes
what it captured. A function parameter in the default mode takes both, with the word in
its type or without it: func each(xs []int, visit func(int)) is given any literal, as in
Go.

A type with a name and the type it is made of have the same form and are two types. As
in Go, a value goes from one to the other by an assignment alone when one of the two has
no name:

    type Row []int

    var r Row = []int{1, 2}

One optional deep, a declared function type and the unnamed type it is declared as meet
in the same way: a Hook? is assigned, passed and returned where a (func() int)? is asked
for, and the other way round. Two types that both have a name of their own stay apart,
also where they are built the same way, and so do optionals of them; the conversion is
written, as in Gate(h) and Gate?(h). So is it for a type parameter, which may stand for
a type other than the one it is built as: (func() int)?(h) for an h H?.

Two things are stricter. A place that is lent with & is lent as the type it has:

    func grow(dst inout var []int) { dst = append(dst, 1) }

    grow(&r)                 r is a Row, and dst asks for a []int

Whatever is done through the borrow is done to the place, so the two types are the
same type, as Go asks of two pointers. Declare the parameter as Row, or lend a []int.

A conversion written under the & lends that same place, seen as the other type, where
the value is of a move type and neither type has a cleanup method. Between two types
with names of their own, and optionals of them, it is what the message offers:

    type Ints []int
    type Nums []int

    func fill(n inout Nums) { n[0] = 7 }

    var a Ints = Ints([]int{1})
    fill(&a)                 a is an Ints, and n asks for a Nums
    fill(&Nums(a))           a itself is lent, and a[0] is 7 afterwards

A value of a copy type is copied by a conversion, so there a variable of the other type
is given the value and lent. Of a window, the slice that it is taken of is converted,
and the window of that is lent: fill(&Nums(a)[0:1]). Where an or block unwraps an
optional that stands in a place, the conversion is written around the optional, under
the or block, as in fill(&Nums?(o) or { return }): written around the or block, it
would unwrap the value and move it out of its place. An entry of a map, what an
assertion finds and what a result holds are no such optional: there the borrow is bound
to a variable first, lent := &m["a"] or { return }, and that variable is lent under the
conversion, fill(&Nums(lent)).

A parameter that is inout var and takes a slice is lent the variable that owns the
slice, or a variable that stands for the slice it borrows. The conversion is written
around either:

    lent := &m["a"] or { return }
    grow(&Nums(lent))        grow is lent the slice that the map holds

A variable that borrows what an assertion finds is a window, since an interface value
may have been lent a part of a slice. What an assertion finds is lent as the type it has
to a function of its own, which takes it as n inout var Ints and calls grow(&Nums(n)).

In a function with type parameters, a value h of a type parameter whose types are
structs gives a field only through a conversion to one of them, as in Holder(h).xs.
What is reached so is lent under the other name by a second conversion around the
first, fill(&Nums(Holder(h).xs)).

A parameter of a function type that is declared inout without var only calls what it is
lent, and stores nothing in the place. There the place of a function is lent under the
other name of its form as well, where neither type has a cleanup method:

    type Gen mutating func() int

    func skip(g inout Gen) { g() }

    var next mutating func() int = counter()
    skip(&next)

And a type with a cleanup method goes to or from the type it is made of only where a
conversion is written:

    type Guard []int

    func (g inout Guard) cleanup() { println("released") }

    plain := [][]int{[]int{1}}
    g := Guard{1, 2}
    plain[0] = g             the cleanup of g would never run
    plain[0] = []int(g)      says so

The cleanup method runs once for every value of its type. A value that changed type by
an assignment, an argument or a result alone would lose its cleanup, or be handed to a
cleanup that nothing of the type prepared it for, and no line of the program would
show it. As an argument that is only read, []int(g) lends the value as it is.

The same holds where a function of the one type could otherwise stand for one of the
other: a func() int where a mutating func() int is asked for, or a function that takes
inout where one that takes inout var is. With a cleanup method on either side, the
conversion is written, one optional deep as well:

    type Gen mutating func() int

    func (g inout Gen) cleanup() { println("released") }

    var f func() int = one
    var g Gen = f            a Gen would be made, and no line says so
    var g Gen = Gen(f)       says so

and the place of the one is not lent as the other, also to a parameter that only calls
what it is lent.

A conversion does not make a place of the one type lendable as the other. A value of a
move type has one owner, so []int(g) is no copy: it is g itself under another type, and

    grow(&[]int(g))          would put a []int where a Guard lives

is refused like grow(&g): the value that grow puts there would be cleaned up as a Guard
that nothing made one, and the Guard it replaces would die as a []int. A place that can
give its value away, as a local variable can, has another way: move the value into a
variable of the other type with the conversion, and lend that variable.

A value that an expression made is no different where it is converted out of such a type:
grow(&[]int(mk())), for a mk that returns a Guard, would lend a value that still dies as a
Guard, whatever grow put in its place. Converted into such a type, the value is held as
that type from the conversion on, and is lent.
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

Of the types of package c, the three character types, c.char, c.schar and c.uchar,
convert to and from a string as its bytes, on every target and whatever sign the target
gives a char. A slice of another type of package c does not convert, on any target: the
number under c.long is the target's to choose, and a conversion that looked at it would
accept a program for one target and refuse it for the next. Convert the elements.

A c.Func, the address of a function of C, converts to one with another signature and to an
unsafe.Pointer, and from both, in an unsafe block: what is said of the address is for the
program to get right. It converts to no other pointer, to no number and to no function value
of comeback.

Two instances of one type do not convert where a type argument alone tells them apart. No
field of type ID[T any] struct { n int } is made of T, so an ID[Node] and an ID[Symbol] are
built alike, and which of the two a value is stands in its type. A conversion would change
nothing in the value and have it name a Symbol that has nothing to do with the Node. Where
that is what is meant, make the other value: ID[Symbol]{n: id.n}.

Two optionals convert where what they hold is only seen under another type, at any depth,
and none is given for none: Nums?(a) for an a Ints?, Gate??(h) for an h Hook??. Where the
conversion of the value makes a new one, as float64(v) does of an int, the optional does
not convert. Convert the value where there is one:

    var f float64?
    if v := n {
        f = float64(v)
    }

Where the optional holds a value of a move type, as a []byte? does, look at the value in
its place with if v := &bs: taking it would move it out, and a conversion leaves its
operand where it is.

A type parameter takes no step to another function type, at the top or in an optional:
for H ~func() int, (mutating func() int)(g) is refused for a g H. The value is shown as
the form that every type of H is built as, and that form takes the step:

    m := (mutating func() int)((func() int)(g))

A type parameter whose set lists several types, as F Hook? | Gate?, has no form of its
own, and none of its types takes the step. The value is shown first as the type that each
of them is under another name, here (func() int)?:

    m := (mutating func() int)?((func() int)?(x))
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

A part of a map entry is not a place either, as in Go: in points["a"].x = 1 the key may
be missing, and then there is no entry to write into. Borrow the entry, which says what
happens when the key is not there, and write through the borrow:

    if p := &points["a"] {
        p.x = 1
    }

or build the new value and store it whole with points["a"] = v.

An or takes the value out of its variable where its block gives a value to use instead,
and where the error of the result is moved. The value is then gone when the statement ends,
and with it what is written into it:

    var o ([]int)? = []int{1, 2}
    (o or { []int{0} })[0] = 7

Borrow the value where it is, with a block that leaves, or give it a name first:

    v := &o or { return }        v := o or { []int{0} }
    v[0] = 7                     v[0] = 7

The same holds for a place that a call lends out of such a value. A method that changes its
receiver is called on a value of its own there, whatever the block of the or does, so what
it lends of that is gone as well:

    (page or { return }).row(0)[1] = 7

    p := &page or { return }
    p.row(0)[1] = 7
`},
	{ReadOnly, "something that is read only is changed, kept or given away", `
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

A function that takes over what it is given declares the parameter sink: the caller then
gives the value away, and the function owns it.

One assignment to a slice parameter in the default mode is allowed: a window of a slice
that the caller lent for reading. The parameter is the function's own view of the slice
the caller lent, and moving its ends changes nothing that the caller sees:

    func sum(p []int) int {
        total := 0
        for len(p) > 0 {
            total += p[0]
            p = p[1:]
        }
        return total
    }

A window of itself is p[a:], p[:b], p[a:b], or a variable that only ever holds such
windows. The parameter may also stand for another slice parameter in the default mode,
or a window of one, since the caller keeps everything it lent that way unchanged until
the function returns. Go code does this to make the first of two slices the shorter:

    func common(a []int, b []int) int {
        if len(a) > len(b) {
            a, b = b, a
        }
        return count(a, b)
    }

The same holds for a window of any slice that is reached through a parameter in the
default mode, however deep: an element of a slice of slices, a field of a struct, what a
pointer owns.

    func longest(best []int, rows [][]int) int {
        for i := 0; i < len(rows); i++ {
            if len(rows[i]) > len(best) {
                best = rows[i][:]
            }
        }
        return len(best)
    }

A parameter of a copy type is not such a parameter: the function has a copy of its own,
which it may change. And in a function that is declared with from, the parameter that the
clause names stands for windows of itself and of nothing else (E0804): the callers keep
that argument lent while they use the result, and the others for the call alone.

The parameter cannot be made to stand for anything else: a slice of the function's own,
which is freed while the parameter could still be used, or a slice that was lent for
writing, which the function may change:

    func pick(p []int, out inout []int) int {
        if len(out) > len(p) {
            p = out[1:]
        }
        return len(p)
    }

Declare a variable for the other window, and leave the parameter as it is:

    func pick(p []int, out inout []int) int {
        best := p[0:]
        if len(out) > len(p) {
            best = out[1:]
        }
        return len(best)
    }

A package variable is read only as well, once the program is initialized. It is written
by its own value and in the body of an init function, of its own package or of one that
imports it, and nowhere else: when main starts, every part of the program can read it
without asking who else does.

Example of the mistake:

    var hits int

    func record() {
        hits++
    }

State that changes while the program runs is a local variable, lent with & to the
functions that change it:

    func record(hits inout int) {
        hits++
    }

    func main() {
        hits := 0
        record(&hits)
    }

A helper that fills a package variable for init takes it as an inout parameter too.

A function literal that is stored, returned or given away may be called at any time, so
it never writes a package variable, not even when it is written inside init: package
variables are written only while the program is initialized. Every way of writing
counts: an assignment, a method that changes its receiver, a call that is given the
variable with &, and a write through a borrow of it.

A window is read only when it is made without &, as s[a:b], and is one to write through
when it is made with &, as &s[a:b]. A variable that holds a window to write through is
not given a read only window. A variable that is given a slice which can be written,
without &, is decided by what the function does with it: where the function writes
through it anywhere, it holds a window to write through, and otherwise a read only one.

Example of the mistake:

    func fill(w inout []int) {
        rest := w
        for len(rest) > 0 {
            rest[0] = 1
            rest = rest[1:]
        }
    }

rest is written through, so the window it is given is made with &:

    func fill(w inout []int) {
        rest := w
        for len(rest) > 0 {
            rest[0] = 1
            rest = &rest[1:]
        }
    }

A variable that only reads walks the slice as in Go:

    func sum(w inout []int) int {
        n := 0
        for rest := w; len(rest) > 0; rest = rest[1:] {
            n += rest[0]
        }
        return n
    }

A borrow of one place is decided in the same way. A variable that the function writes
through, by its own name or by way of another borrow that is made from it, is given only
places that can be written.

Example of the mistake:

    func show(tree inout Node, shown Node) {
        cur := &tree
        first := &cur.kids[0]
        first.v = 1
        cur = &shown
        println(cur.v)
    }

first is made from cur and is written through, so cur is not given shown, which is lent
for reading. Declare another variable for it:

    func show(tree inout Node, shown Node) {
        cur := &tree
        first := &cur.kids[0]
        first.v = 1
        other := &shown
        println(other.v)
    }

An index on a string reads a byte: it is no place in the string, and nothing is written
through it. A string is never changed, since every value made from it shares it.

Example of the mistake:

    func upper(x inout byte) { x -= 32 }

    func main() {
        s := "abc"
        upper(&s[0])
    }

Work on the bytes, and make a string of them again:

    b := []byte(s)
    upper(&b[0])
    s = string(b)

The same holds for an index on a value of a type parameter whose types are built in more
than one way, as with the constraint ~[]byte | ~string: the index reads the element.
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
both must be inside one. With a label they must be inside the statement the label names,
and the label stands on the line above that loop or switch.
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

An index is one value. A list in brackets, as in Pair[string, int], gives type
arguments to a function or a type that has type parameters, and a value has none: the
element of an element is reached with two indexes, grid[i][j], and not with grid[i, j].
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

Two keys of a map literal are one key when they are equal as the map compares them.
Where the keys are of a union or of an interface, that asks for one type too: with
members Running and Sync of two closed enums that are both stored as 1, a literal of
map[Event]int may give each a value, and an int(1) beside a uint8(1) are two keys of a
map[any]bool. The message names the key that is given twice.
`},
	{InvalidRange, "a range loop that cannot be written that way", `
A loop can range over a number, a string, an array, a slice, a map or a function. It
has at most two variables: the index or key, and the element. A loop over a number has
one, and a loop over a function has as many as the function yields.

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

A loop does not count over a number whose type has a cleanup method: its variable would
be a value of that type for every turn, which nothing made and which the method would
clean up. Count over the number that the value holds:

    for i := range int(n) {
        println(i)
    }

A loop ranges over a function that takes one parameter, the function yield, and returns
nothing. The function is called once. It calls yield with the values of each turn, and
the body of the loop is what yield runs: yield returns false when the loop has ended,
and the function then returns.

    func upTo(yield func(int) bool) {
        for i := range 3 {
            if !yield(i) {
                return
            }
        }
    }

    for v := range upTo {
        println(v)
    }

The variables of such a loop are the parameters of yield, with their modes: a value is
lent to the loop for the turn, lent with inout to be changed where it is, or given to
the loop with sink. A function of another shape is refused with this code: one with
other parameters or with a result, one whose yield does not return a bool, takes more
than two values or is itself taken with sink or inout, and one whose parameter is of a
named function type that is no mutating func, since the body of a loop changes the
function around it. A method that returns the function to range over is called first:
range s.All() and not range s.All.
`},
	{InvalidArgument, "an argument that a builtin function cannot take", `
Each builtin function accepts certain types: len takes a string, array, slice or map;
cap an array or slice; append, copy and pop slices; delete a map and a key; take an
optional; same two shared values; make a slice or map type and sizes; min and max numbers
or strings; print and println numbers, strings and booleans.

Example of the mistake:

    func main() {
        n := 5
        println(len(n))
    }

Pass a value of a type the builtin accepts.

append also refuses a slice that cannot grow: a window, and a parameter of a slice type
declared inout, which is a window of the caller's slice. To append to such a parameter,
declare it inout var; E0806 says more.

A variable that is declared with & from a place that owns its slice is no window: after
row := &grid[0], the statement row = append(row, 5) grows grid[0]. E0819 says when such
a variable is a window after all.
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
holds one. The key type of a map, and the value of a switch, must be comparable. Cursors
are compared by == and by a switch, and are no key of a map.

Example of the mistake:

    func main() {
        a := []int{1, 2}
        b := []int{1, 2}
        println(a == b)
    }

Compare the lengths and then the elements, one by one.

Two shared values have no == either, since it could ask two things. same(a, b) says whether
they lead to one value, and *a == *b whether the values that they lead to are equal.

A value compared with an interface value, or with an optional of one, is stored in an
interface first. When its own type has no ==, the comparison could only stop the program
with a panic, so it is reported here. A switch compares its value with each case using
==, and the same holds for each case. A result is never compared: it is handled first.

A union of a header of C has no ==, and neither has a struct with a field that comeback has
no type for, such as a bit field: what is not seen may differ. Compare the fields that
matter.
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

After the name of a type, a "[" starts an array type wherever what follows can be read
as an expression. So "type Ref[P *C] struct{}" declares an array of P * C structs, as
it does in Go, and not a type with the type parameter P. A list of type parameters is
told apart by a comma, "type Ref[P *C,] struct{}", or by a constraint that no
expression can be, "type Ref[P interface{ *C }] struct{}".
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
The second variable of a range loop is given each element, as y := x gives y the value
of x. A type that holds a slice or a map is a move type: each value has one owner, and
comeback never copies one silently.

Example of the mistake:

    func show(rows [][]int) {
        for _, row := range rows {
            println(len(row))
        }
    }

The caller only lent rows to show, so the loop could not move an element out of it, and
would have to copy each one.

Borrow the elements: range &rows lends each one in place, and row is then a borrow of
the element, not a copy.

    for _, row := range &rows {
        println(len(row))
    }

While such a loop runs, rows is frozen: nothing else reads or changes it. What the loop
may do through row is what it may do to rows, so the elements can be changed when rows
can be.

Or loop over the indices and use each element where it is:

    for i := range rows {
        println(len(rows[i]))
    }

Where rows could be moved, as a variable of the function or a sink parameter can, the
loop takes it over: each turn moves one element out of it into row, and what is left
when the loop ends early is cleaned up there. After the loop rows holds no value.

    func eat(rows sink [][]int) {
        for _, row := range rows {
            keep(row)
        }
    }

A type with a cleanup method of its own finds every element in place when that method
runs, so no loop takes the elements out of such a value.

For a map the same holds for the keys and the values: range &m lends each entry, the
key for reading and the value as the map allows. What a call returns is lent as well, and
the loop holds it until it is left: range &load(name), or range &(load(name) or return)
where the call can fail.

A loop over a function has its values from the function, which lends each one for the
turn. Written with = and a variable that exists, as in for last = range rows.All, the
loop would copy each value into the variable. Declare the variables of the loop with
:=, and each is the value where it is.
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

The function sees the values of such a parameter as a slice, which it only reads. They are
lent to it, as what is passed to any other parameter without a mode: after sum(1, n) or
show(page, page) the caller still has n and page. So the parameter cannot be inout, and it
cannot hold functions of a mutating func type: a call through such a function is a write
of the place that holds it, and no function in that slice could ever be called.

    func total(steps ...mutating func() int) int

Take a slice of them by inout, which the caller lends with &:

    func total(steps inout []mutating func() int) int

With sink in front of the dots the function takes the values over, and may keep them:

    func folder(files sink ...File) Folder { return Folder{files: files} }

A function of C is declared with ... alone behind its parameters, since C says nothing of
the type of these arguments. No function type of comeback ends so, only the one that a
c.Func is given, and no slice is passed there: C takes none apart.

    extern func printf(format unsafe.Ptr[c.char], ...) c.int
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
	{CopyChanged, "a method that changes its own copy of the receiver, and the change is lost", `
A method whose receiver is of a copy type, declared in the default mode, gets a copy of
the value it is called on. The copy belongs to the method: it may change it, and the
value of the caller stays as it was.

Example of the mistake:

    type Counter struct{ n int }

    func (c Counter) Add() {
        c.n++
    }

    func main() {
        c := Counter{}
        c.Add()
        println(c.n)
    }

This prints 0. Add counts in its copy, the copy is gone when the method returns, and
nothing ever reads it. Go accepts the same program without a word, and it is one of the
classic mistakes there. A method that is meant to change the value it is called on
declares its receiver inout:

    func (c inout Counter) Add() {
        c.n++
    }

The call does not change: c.Add() lends c for writing, as Go takes the address for a
pointer receiver.

The same is said of a method that lends its copy, or a part of it, to a call which may
change it and yields nothing:

    func (c Counter) Twice() {
        c.step()    // step declares its receiver inout
        c.step()
    }

A method that changes its copy and then uses it is not a mistake, and is accepted:

    func (c Counter) Next() Counter {
        c.n++
        return c
    }

So is a call that is given a way out of the method, such as a function value, a shared value
or a second variable to change, since it may be made for what it does there. Where a call is
made for something else, a variable says that only a copy is meant to change:

    func (c Counter) Try() {
        own := c
        own.step()
    }
`},
	{TooLargeForTarget, "a type too large for the target the program is built for", `
On wasm32-wasip1 an address has 32 bits, and a value of one type, like one allocation
when the program runs, takes at most 1 GiB (1073741824 bytes). Sizes and offsets there
are computed with 32 bits: a type of more than 4 GiB would have a size that wraps
around, and the program would write past the room it was given. cb keeps every size far
below that point.

Example of the mistake, built with cb build --target=wasm32-wasip1:

    type Grid [1 << 15][1 << 15]int

A Grid takes 8 GiB, which no memory of a wasm32 module can hold.

Keep the data in smaller values, as a slice of slices, each of which gets its own room
when the program runs:

    grid := make([][]int, 1 << 10)
    for i := range grid {
        grid[i] = make([]int, 1 << 10)
    }

Built for the machine cb runs on, a value may take up to 1 TiB.
`},
	{NeverCleanedUp, "a package variable that holds a value with a cleanup method", `
A package variable lives as long as the program and is never freed, so the cleanup method
of what it holds would never run: a file would not be closed, and what is still in its
buffer would be lost, without a word.

Example of the mistake:

    type Log struct{ lines []string }

    func (l inout Log) cleanup() {
        println("written:", len(l.lines))
    }

    var log = Log{}

    func main() {
        println("working")
    }

The same holds for a type that has such a value somewhere in it: a slice, a map, a pointer
or a shared value of Logs, or a struct with a field that is one. A variable of an interface
type is asked for the value it is declared with.

Some values stay allowed. What a cell holds may be taken out while the program runs, a raw
pointer owns nothing, and what is given to the blank name _ is cleaned up at once. What an
interface value got from a call, or holds in an element, is not known here, and is not
reported.

Keep the value in a variable of main, and lend it to the functions that use it. It is then
cleaned up when main returns:

    func work(log inout Log) {
        log.lines = append(log.lines, "working")
    }

    func main() {
        log := Log{}
        work(&log)
    }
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
or, a test for presence written if v := x, the loop for v := x and a comparison with
none all ask whether a value is there. They apply to an optional (T?) and, the first
two, to a result (T ! E). A value of any other type is always there, so the test could
never choose the other way.

Example of the mistake:

    func main() {
        n := 3
        m := n or { 0 }
        println(m)
    }

Remove the test:

    m := n

Where the value is a channel, what was meant is most often what comes on it, which may be
missing. Receive it, also for a channel that go gives:

    page := <-go load(url) or { return }

Go's form of if with a declaration takes a condition after a semicolon:

    if v := compute(); v > 0 {
        println(v)
    }

for v := x { ... } runs while an optional holds a value: x is computed before each
turn, and the loop ends at the first turn that finds nothing. On a slice, a map, a
string, a number or a function the word range was left out:

    for v := range items {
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

The loop for v := x runs while an optional holds a value, and has no else block. On a
result it would end at the first error and drop it, so a result is no operand of it.
Say what an error does with or: in the header when the value of the result is an
optional, and in the body of a loop without a header when it is not.

    for line := next(file) or return {
        println(line)
    }

    for {
        n := read(file) or break
        println(n)
    }

A deferred call is no exception. It runs when the function returns, where no statement
is left to handle its error, so defer log.Flush() with a Flush that can fail is the same
mistake. Defer a function literal that handles the error or discards it in writing:

    defer func() {
        log.Flush() or {
            println("not flushed")
        }
    }()

    defer func() { _ = log.Flush() }()

A type with a cleanup method releases what it holds when its owner dies, so the deferred
call that Go needs is often not needed at all: the message offers to remove the line. A
method that takes its receiver over, declared with a sink receiver, can be deferred in the
same way, or is called where the value is last used, and its error is handled there.

A function with type parameters meets the same rule for a value whose type is a type
parameter with the constraint returnable. Such a parameter may stand for a result type,
and which type it stands for is known where the function is called, not in its body. So a
call statement does not drop the value there either:

    func run[R returnable](f func() R) {
        f()                 // reported: what f gives may hold an error
    }

Return the value or store it, so that the caller handles what it holds, or discard it in
writing with _ = f().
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

Behind a call that yields several values the block ends in a list of them, or in a call that
yields as many:

    name, port := parse(text) or { "localhost", 80 }

Under an & the block ends in a place, a variable or a part of one, which is borrowed where
the first place holds nothing:

    entry := &cache[key] or { spare }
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

A result type is not the error of a result type, and neither is an optional of one. An
error is handled by or, whose block may ignore it, and the error that such an error holds
itself would be lost there without a word:

    func load(name string) ! (int ! Missing) {     // reported
        return find(name)
    }

Make the result the value, where it is handled after the error of the result that holds
it, or give the error a type of its own:

    func load(name string) (int ! Missing) ! Denied {
        return find(name)
    }

A type parameter with the constraint returnable is neither the value nor the error of a
result type. It may stand for a result type itself. As the value, the two could then not
be told apart: where R stands for int ! Bad, an expression of type Bad would be the error
of an R ! Bad, and the error of the R that is its value. As the error, as in ! R, it
would be handled by an or whose block may ignore it, and the error that the R holds
itself would be lost there without a word.

    func wrap[R returnable](f func() R) R ! Bad {      // reported
        return f()
    }

Give back the R as it is. The caller knows what it stands for, and handles the error it
may hold:

    func wrap[R returnable](f func() R) R {
        return f()
    }

A function that can fail by itself gives the R back beside another value, or inside a
value of its own such as a struct with one field of type R. Either is told apart from the
error whatever R stands for:

    func checked[R returnable](n int, f func() R) (R, int) ! Bad {
        if n < 0 {
            return Bad{}
        }
        return f(), n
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
	{NoZeroValue, "a zero value is needed for a type that has none", `
A variable declared without a value starts at the zero value of its type: 0, the empty
string, none for an optional. A result (T ! E), a union, an interface, an owning pointer
and a function have no zero value, because there is no value, member or implementation
that the compiler could pick on the programmer's behalf. An arena.Ref has none either: it
always names a value of a Log, and an arena.Ref[T]? says that there may be none. The same
holds for a struct or an array that holds one of these. A closed enum has the member with
the value 0 as its zero value, and none when no member has that value, as an enum of the
bytes 'Q' and 'P'.

A local variable or a named result of such a type may still be declared without a value:
the compiler follows it and sees to it that it is assigned before it is used (E0704).
Where nothing can be followed, the value has to be given: for a package variable, for
the elements that make creates, for what new(T) puts on the heap, and for a field or an
element that a literal leaves out.

Example of the mistake:

    type Shape interface {
        Circle | Square
    }

    type Circle struct{ r int }
    type Square struct{ side int }

    var unit Shape

    func main() {
        shapes := make([]Shape, 3)
        println(len(shapes))
    }

Give the package variable its value in the declaration, and build the slice empty, with
room for its elements:

    var unit Shape = Circle{1}

    shapes := make([]Shape, 0, 3)

A type with a cleanup method has no zero value either: the method runs once for every
value of the type, and only ever sees a value that the program made. So make([]File, 3),
clear of a slice of File, new(File), a literal that leaves a File out, and an update in
place of a map entry such as m[k]++ are this error. An optional, File?, says that there
may be none, and an entry is changed where there is one:

    if e := &m[k] {
        e++
    } else {
        m[k] = Count(1)
    }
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

To act on the error of a function declared ! E, write stop() or { ... }, and to look at
one that a variable holds and goes on holding, write &err or { ... }.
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

An interface also says what each method may do to the value it is called on. A method
that is listed without a mode only reads the value. One that is listed as inout may
change it:

    type Stepper interface {
        inout Step() int
    }

A type implements a method when its own receiver asks for no more than the interface
grants. A method declared with an inout receiver does not implement one that the
interface lists without a mode: a call through the interface would change a value that
the caller was told is only read.

    type Counter struct{ n int }

    func (c inout Counter) Step() int {
        c.n++
        return c.n
    }

    type Reader interface {
        Step() int
    }

    func main() {
        var r Reader = Counter{}
        println(r.Step())
    }

List the method as inout Step() int in the interface, or declare the receiver without
inout when the method changes nothing. A method whose receiver only reads implements both
kinds. The same rule holds between two interfaces: one that grants inout to a method does
not fit where the method is only allowed to read.

A method that is listed as sink takes the value over, and a call of it is the last use
of the interface value:

    type Closer interface {
        sink Close() ! error
    }

That grants the most, so a method with any receiver implements it: one that only reads,
one that is declared inout, and one that is declared sink. The other way round is
refused. A method with a sink receiver implements nothing but a method listed as sink,
since a call through an interface that lends the value would take it from a caller who
kept it. For the same reason an interface that lists a method as sink is not stored in
one that lists it without sink or as inout, while one that only lends is stored in one
that consumes. A method with a sink receiver that a type gets from an embedded field is
not a method of the outer type, and implements nothing for it: declare the method on
the outer type, and give the field away by name there.

The same holds for a union that lists methods: every member has to implement them, since
a method of the union can be called whichever member the value holds.

A method whose result borrows is listed with the from clause that its declaration has. A
method of an interface has no name for the value that it is called on, and the clause
calls that value receiver:

    type Source interface {
        At(i int) Item from receiver
        inout Ref(i int) Item from receiver
    }

    func (s Set) At(i int) Item from s { return s.list[i] }

    func (s inout Set) Ref(i int) Item from s { return s.list[i] }

The clause is a part of what is asked, in both directions. Without it the caller would
free a place that the value still owns, or would not know that the value stays lent. So a
method with the clause implements only one that is listed with it, for the same source,
and a method without it only one that is listed without it. What Ref lends here can be
written through, and a method that lends for reading does not implement it.

A method declared unsafe func implements no method of an interface: a call through the
interface would not stand in an unsafe block.

What a parameter asks of the caller is weighed in the same way. An interface that lists a
parameter as inout var says that whoever calls the method lends the variable itself, so a
method that takes that parameter by inout implements it: it is lent more than it needs.

    type Sink interface {
        Put(dst inout var []int, v int)
    }

    type Setter struct{}

    func (s Setter) Put(dst inout []int, v int) {
        if len(dst) > 0 {
            dst[0] = v
        }
    }

    func main() {
        var s Sink = Setter{}
        xs := []int{1, 2}
        s.Put(&xs, 7)
        println(xs[0])
    }

The other way round is refused. A method that takes the parameter by inout var may grow
the slice, or store a value of another type in a variable of an interface type, and
whoever calls it through an interface that lists inout may have lent a window, or a value
where it is. Declare the parameter inout in the method when it never gives it another
value as a whole, or list it as inout var in the interface. The same holds between two
interfaces, and for a type parameter and its constraint.

A union that lists no methods can still be stored in an interface when every one of its
members has the methods the interface asks for: it is stored as the member it holds. The
message then names the member that does not have one.
`},
	{BadInterface, "a mistake in the declaration of an interface", `
An interface asks for each method once. Its methods are those it lists and those of the
interfaces it embeds. Two of them may have the same name only when they come from embedded
interfaces and have the same signature; with two signatures a call through the interface
could not say which of the two it makes. Every method has a name, and an interface cannot
embed itself.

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

Two signatures that differ only in a parameter that one takes by inout var and the other
by inout are refused as well, though a method that takes the parameter by inout
implements both: a call through the interface has to lend either the variable itself or a
value where it is, so the interface asks for the method in one way. Embed the one that
lists inout alone. Every type that implements it implements the other too.
`},
	{ImpossibleAssertion, "a question about a type that the value can never hold", `
A type assertion x.(T) and the cases of a type switch ask which type an interface value
holds. An interface value holds a value of a type that implements the interface. Asking
for a type that does not implement it has only one answer, so the question is a mistake.
The same goes for asking a union for an interface that none of its members implements.

A function with type parameters is checked once, for all the types that they may stand for.
So it asks only what can succeed for each of them: an Adder[T] is not asked for a type whose
method returns an int, since it holds one only where T is int. Give the value to a function
with a parameter of the type any, which may hold every type, and ask there. One interface
type may be asked for another whose methods differ by a type parameter alone: what follows
that question is checked, and the answer is no where the two are not the same.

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
	{MovedOutOfPlace, "a value of a move type is taken out of a place that cannot be left empty", `
Every value has one owner, but for one that is made with shared(...), which has as many as
there are copies of its shared T. A value of a copy type, such as an int, a string, a shared
T or a struct of them, is copied wherever it is stored. A value of a move type is not: a
slice, a map, an owning pointer, a function value, an interface value, and every struct,
array, optional or result that holds one. Storing it somewhere else, returning it, or
passing it to a sink parameter moves it, and the place it came from is left without a value.

Only two kinds of place can be left without a value: a whole local variable and a sink
parameter, and a field of one of them. An element of a slice, an entry of a map, a
package variable, and anything reached through a parameter that the caller only lent
must keep their values.

Example of the mistake:

    type Box struct{ items []int }

    func main() {
        boxes := []Box{{items: []int{1}}, {items: []int{2, 3}}}
        first := boxes[0]
        println(len(first.items))
    }

The message names the ways out that apply. To look at the value where it is, borrow it:

    first := &boxes[0]

To have a second, independent value, ask for the copy:

    first := clone(boxes[0])

To take the value out, leave another one behind:

    first := replace(&boxes[0], Box{})

An assignment that exchanges two values, as a, b = b, a, takes each out of its place
before it stores the other, so where the places are elements, or are reached through
what a parameter lends, the values are exchanged where they are, by swap:

    swap(&boxes[0], &boxes[1])

For an optional, take(&place) takes the value and leaves none.

The last element of a slice is the one that can leave it with nothing put in its place:
pop(&s) moves it out and makes the slice shorter by one, so no cut follows it. The slice
may be empty, so the call yields an optional:

    last := pop(&boxes) or { return }

append with ... adds every element of a slice to another. It copies elements of a copy
type, and only reads the slice they are in. It moves elements of a move type, all of them
at once, so that slice is given away as a whole. A part of a slice, as more[1:], owns no
elements, and has none to give. To keep the slice, add copies of the elements:

    all = append(all, clone(more)...)

A function that keeps what it is given declares the parameter sink, and its caller gives
the value away:

    func keep(b sink Box) Box {
        return b
    }

A value whose type has a cleanup method keeps what it holds, whoever owns it: the method
runs when the owner of the value dies, and it must find the value whole. An optional or a
result of such a type is looked at and not unwrapped:

    type Slot Name?

    func (s inout Slot) cleanup() { println("closed") }

    name := &slot or { return }

A call of a method that an interface lists as sink moves the interface value in the same
way, so it is this error on a value that was only lent: a parameter without sink, an
element of a slice, a package variable.

    type Closer interface {
        sink Close()
    }

    func finish(c Closer) {
        c.Close()
    }

Declare the parameter as c sink Closer, so that the caller gives the value away, or
call a method that the interface lists without sink.

The same holds where a value is wrapped: a slice that is returned as a []int?, or stored
in one, moves into the new optional. A conversion that wraps, as Box?(b) or Shape(circle)
for a union Shape, moves its operand the same way. An argument for a parameter []int? in
the default mode is lent, as it is for a parameter []int: the function sees it inside an
optional that is made for the call. It is moved where the optional cannot borrow it: one
that becomes an interface value or a second optional on the way, one that holds a cell or
is a view, one that is given to a deferred call, and one that the result borrows from.

A map takes over the key of an entry it stores: m[k] = v, m[k] += v and m[k]++ move k,
wrapped or not. A lookup only compares its key with those of the map, so m[k], &m[k] and
delete(m, k) lend the key, also where it is wrapped on the way, as k of the type Shape
is for a map[Shape?]int.

A function literal that is stored, returned or given away owns what it captures, so the
values of move types that it uses are moved into it, by the same rule. Inside a function
literal, a captured variable is never moved from: the literal may be called twice, and
the second call would find nothing. There, replace and take are the way to take a value
out, and pop is the one for the last element of a slice.

A literal that is a once func is the exception. The type promises that the function is
called at most once, so the literal may give away what it captured:

    func (b inout Store) Update(f once func(pages inout map[string][]byte)) {
        f(&b.pages)
    }

    s.Update(func(pages inout map[string][]byte) { pages[name] = page })

The literal takes page over where it is written. The method value of a method with a sink
receiver is a once func as well: run(f.Close) takes f over there, and gives it to Close
when run calls it. Where a function is asked for that may be called again, it is this error.

In Update the parameter f can be called,
or given for another parameter that is declared once func, and nothing else: the caller
only lends it, so it cannot be stored, and a function literal that may run more than once
cannot call it.

A variable, a field, an element or a result of the type owns the function. A call gives the
function away, so it has to be in a place that can be left without a value: j.run() is an
error where j is lent, and so is p.jobs[0](). Take the function out first:

    run := pop(&p.jobs) or { return }
    run()

A type with a cleanup method is a move type also when it is a number or a string, and
three forms that would make a second value with the contents of the first are this error:
min and max of such values, which yield one of their arguments as it is; part of a
string of such a type, as in name[1:], which would be a second string of the type over
the same bytes; and append or copy of elements of such a type. Compare the values with
< and use the one that is wanted where it is, or work on what the values hold:

    larger := max(string(a), string(b))
    rest := string(name)[1:]
`},
	{CannotClone, "a clone of a value that cannot be copied", `
clone(x) makes a second, independent value: a deep copy of a slice, a map or an owning
pointer, and of every struct, array, optional, result or union that holds them. Five
kinds of value cannot be copied that way. A value of a type with a cleanup method
releases something when it dies, and two copies would release it twice. A struct with a
nocopy field says that it must not be copied. What a function value captured cannot be
copied. The type of what an interface value holds is not known where the clone is
written, so it may be any of the other kinds. And a move type that holds a raw pointer
would have the pointer copied as the number it is.

Example of the mistake:

    type Shape interface {
        Area() int
    }

    func twice(s Shape) int {
        t := clone(s)
        return s.Area() + t.Area()
    }

An interface whose values should be copied lists a method for it, and each type that
implements the interface says how its values are copied:

    type Shape interface {
        Area() int
        Clone() Shape
    }

For a type with a cleanup method, write a method that makes a second value with
everything of its own, as a second handle for a file that is open.

A raw pointer in a move type nearly always points into what the value owns:

    type Queue struct {
        head *Node?
        tail unsafe.Ptr[Node]    // the last node of the chain that head owns
    }

clone(q) would copy the chain and keep tail pointing into the chain of q, where safe
code would reach freed storage once q is gone. Such a type has a method that makes the
copy, by convention Clone, which copies what the value owns and points the new value's
pointer at the copy. A copy type that holds raw pointers, a struct of numbers and
pointers or the pointer itself, is still cloned, as an assignment copies it.
`},
	{UsedAfterMove, "a value is used after it was moved", `
Every value of a move type has one owner: a slice, a map, an owning pointer, a function
value, an interface value, and every struct, array, optional or result that holds one.
Storing such a value somewhere else, returning it, or passing it to a sink parameter
moves it. The variable it came from holds no value afterwards, and cannot be read, lent
or moved again until it is given a new one.

Example of the mistake:

    func archive(users sink []string) {
        println(len(users))
    }

    func main() {
        users := []string{"ada", "grace"}
        archive(users)
        println(len(users))
    }

The compiler follows every way through the function. A move on one branch of an if is
enough to refuse a use after the if, and a move inside a loop is a use after a move
when the next turn of the loop can reach it again:

    for i := 0; i < 2; i++ {
        archive(users)
    }

There are several ways out, and the message names those that apply. To keep the value,
move a copy of it:

    archive(clone(users))

A call of a method with a sink receiver moves the value it is called on, and so does a
call of a method that an interface lists as sink: after c.Close() the variable c holds
no value, whatever the type inside the interface value does with it.

A range loop that names the elements of a slice, an array or a map takes that value over
where the elements are of a move type: for _, f := range files moves files into the
loop, and each turn takes one element out. With range &files the loop borrows each
element, and files is as it was afterwards.

To let a function look at the value without taking it, declare the parameter without
sink: it then borrows the value for the call, and the caller keeps it. To use the
variable again after the move, give it a new value first:

    archive(users)
    users = []string{}

A struct can give away one field and keep the others. The fields that were not moved
can still be used by name, and the struct is whole again once the field has a new
value.

Every operand of a statement is worked out before the statement uses any of them. In
both(b, any(b)) the second argument moves b into a new value, and the first argument
would lend b to the call afterwards: the move is written later and done sooner.

A function literal that is stored, returned or given away owns what it uses, so making
it moves the values of move types that it names. Of a value whose type has a cleanup
method it takes the whole value, also when it uses only a part of it:

    func reader() func() int {
        f := open("log")
        return func() int { return f.fd }
    }

The literal names f.fd, a number, and takes f. The file is then closed when the
function value dies. Left in reader, it would be closed when reader returns, and the
literal would go on with the number of a file that is closed. So f cannot be used after
the literal is made. A literal that is only called, or deferred, borrows f and leaves
it where it is.

A literal that is a once func takes over, where it is written, what its body gives away,
whether it is called or not.

A deferred call takes a variable of the function over when the function returns, which has
the variable until then, whether the call is deferred itself or stands in a literal:

    f := open("log")
    defer f.Close()
    println(f.size)

A block inside of the function may end before that, so what the block declares goes to the
deferred call at the defer statement:

    for name := range 3 {
        f := open(name)
        defer f.Close()
        println(f.size)
    }

Close takes f over here, and f.size is read too late. Write the defer statement after the
last use of f, or put what one turn does into a function of its own: there f can be used
until that function returns.

A literal that a deferred call is given for a once func takes over at the defer statement
what its body gives away, in the outermost block of the function too:

    defer run(func() { f.Close() })    // takes f over here

A call of a once func uses it up, since the function may have given away what it captured. A
second call is this error, and so is a call in a loop:

    func run(f once func()) {
        f()
        f()
    }

Call it in one place, or declare the parameter without once: a literal that is given for
it then gives nothing away. To give the function on after a call is the same error, and so
is a call after it was given on.
`},
	{UsedBeforeValue, "a variable or a result is used before it has a value", `
Most types have a zero value, and a variable of such a type that is declared without a
value starts there, as in Go: 0, false, the empty string, an empty slice or map, none.
Some types have none: an owning pointer, a shared value, an interface value, a function
value, a result type, and every struct or array that holds one. A variable of such a type
holds nothing until it is assigned, and the compiler checks, on every way through the
function, that it is assigned before it is used.

Example of the mistake:

    type Shape interface {
        Area() int
    }

    type Square struct{ side int }

    func (s Square) Area() int { return s.side * s.side }

    func pick(big bool) int {
        var s Shape
        if big {
            s = Square{10}
        }
        return s.Area()
    }

When big is false, s was never assigned. Assign it on every way that leads to the use:

    var s Shape
    if big {
        s = Square{10}
    } else {
        s = Square{1}
    }

The same holds for a named result: it must have a value on every way to a return. One
of the type "! E", as in func stop() (err (! error)), starts as success, which is what
a function without values returns when nothing failed.

A type parameter has a zero value only when every type it may stand for has one. The
constraints any and copyable admit types that have none, so a variable of such a type
parameter holds nothing until it is assigned, whatever the function is called with:

    func Zero[T any]() T {
        var zero T
        return zero
    }

Where a value may be missing, an optional says so, and T? has the zero value none:

    func Pick[T any](x sink T, wanted bool) T? {
        if wanted {
            return x
        }
        return none
    }

A constraint that lists types which all have a zero value gives one to its type
parameter, as [T ~int | ~float64] does.
`},
	{BorrowMisplaced, "an & where no borrow can be written", `
The prefix & borrows a place: it lends the variable, field or element itself, not a copy
of its value. It is written in a few positions only: on an argument for an inout
parameter, on the right of := or = where a local borrow is made, after range, before the
operand of a form that unwraps (if v := &x, &x or ..., &x.(T)), and on the arguments of
swap, replace, take and pop.

An argument for a parameter in the default mode is lent for reading without any mark, and
an argument for a sink parameter is given away. Neither takes an &.

Example of the mistake:

    func total(xs []int) int {
        sum := 0
        for i := 0; i < len(xs); i++ {
            sum += xs[i]
        }
        return sum
    }

    func main() {
        xs := []int{1, 2, 3}
        println(total(&xs))
    }

Remove the &:

    println(total(xs))

A mode follows the name of its parameter: p inout []int. In func total(inout []int) the
word inout is the name of the parameter, as it would be in Go, and the parameter is lent
for reading. Give it a name, with the mode after it, when the function is to change what
it is given.

As a statement, &x or { ... } looks at x where it is: the block runs when x holds no
value, and sees the error of a result as err. Nothing is taken out of x, and nothing is
left to use. To use the value, give the borrow a name: v := &x or { ... }.

comeback has no pointers to variables: &x is not a value that can be stored in a struct or
kept in a slice. A value that refers to what others own is a view, and its fields are given
what they refer to without a mark:

    type Cursor view struct {
        table Table
        at    int
    }

    c := Cursor{table: t, at: 0}

A function that lends its caller a place says so in its signature, and its return takes
no &:

    func (t Table) At(i int) Row from t { return t.rows[i] }

For a value that lives on the heap, see new and the type *T.
`},
	{MissingBorrow, "an argument for an inout parameter without its &", `
A parameter declared inout borrows the caller's value for writing: what the function does
to it is seen by the caller. The argument is written with &, so that the call itself
shows which values may come back changed.

Example of the mistake:

    func bump(n inout int) {
        n++
    }

    func main() {
        count := 1
        bump(count)
        println(count)
    }

Write the & at the call:

    bump(&count)

The argument has to be something that can be written to: a variable, a field, an element
or what a pointer owns. The value of an expression such as count + 1 belongs to no
variable; store it in one first. A receiver needs no mark: buf.Write(p) lends buf for
writing when Write declares an inout receiver, as Go takes the address by itself.
`},
	{NotBorrowable, "an & on something that is not a place", `
The prefix & borrows a place, which is storage that has a name: a variable, a field, an
element of a slice or an array, or what a pointer owns. A constant is not storage, so it
cannot be borrowed.

Example of the mistake:

    const limit = 10

    func bump(n inout int) {
        n++
    }

    func main() {
        bump(&limit)
    }

Store the value in a variable, and borrow that:

    n := limit
    bump(&n)

An entry of a map is a place only when the key is there. A borrow needs a value to refer
to, so the program says what happens when the key is missing:

    hits := map[string]int{"a": 1}
    bump(&hits["a"] or { return })

or runs a block only when it is there:

    if n := &hits["a"] {
        bump(&n)
    }

A value that no variable holds, such as the value of a call, lives until the end of its
statement. A borrow of it can be passed to a call of that statement. It cannot be kept
in a variable: declare the variable without the &, and it holds the value itself. A loop
is a statement too, and holds the value until it is left:

    for _, row := range &(load(name) or return) {
        println(row.name)
    }

What an or takes out of a variable is such a value too. It is taken out where the block of
the or gives a value to use instead, where the error of the result is moved, and where a
method that changes its receiver is called on it. A function that is lent a part of it for
writing would change what nobody has afterwards:

    fill(&(page or { Page{} }).rows)

Borrow the value where it is, with a block that leaves, or give it a name first:

    p := &page or { return }     p := page or { Page{} }
    fill(&p.rows)                fill(&p.rows)

The block may also name another place, which is borrowed where the first one holds nothing.
It names a variable or a part of one, and no value, which nothing would own:

    p := &page or { spare }
    fill(&p.rows)

What an interface value holds can be borrowed where it is, under the type it was stored
with or under an interface type that is a set of methods:

    switch v := &a.(type) {
    case Circle:
        v.r++
    case Named:
        println(v.Name())
    }

It cannot be borrowed as a union that the interface value is not stored as. A union is
a value that is built around one of its members, and what is built is a value of its
own: there is nothing inside a for the borrow to refer to. Borrow what a holds as each
member of the union in turn, or leave out the & and take the value out.

A place seen through a conversion between two names for one type is still that place,
and can be borrowed. One conversion is the exception: that of a function that takes a
slice by inout to a type that takes it by inout var.

    type Editor func(s inout var []int)

    func (e inout Editor) Reset() {
        e = push
    }

    f := zero
    Editor(f).Reset()

The variable f holds a function that takes inout, so f(&xs[1:]) lends it a window. Reset
would store in f a function that grows its parameter. The conversion gives a value that
can be read, called and moved, and never a place to write: move the function into a
variable of the other type, e := Editor(f), and borrow that.

A conversion that copies is no place at all. For a copy type, and between two kinds of
types as from a string to a slice of bytes, a conversion makes a value of its own:

    type Celsius float64

    func warm(k inout float64) {
        k++
    }

    c := Celsius(20)
    warm(&float64(c))

The call would warm a copy of c that nobody can read afterwards, and leave c as it was.
To change c, lend it as what it is to a parameter of its own type. To work on a copy, say
so: store the converted value in a variable and lend that. A value that a call or a
literal makes belongs to no variable, and stays lendable for the length of its
statement.

A method that changes its receiver is lent its receiver in the same way, so the same
holds for it:

    Kelvin(c).Warm(1)

Warm would change a copy of c, and c would stay as it was. Convert, call the method and
store the result back, or keep the converted value in a variable and call the method on
that. A value that a call makes may be changed: Kelvin(read()).Warm(1).

An or without an & copies as well. For a point of a copy type and an optional o that
holds one, this would change a copy, and o would stay as it was:

    (o or { return }).Move()

To change what o holds, borrow it first; to work on a copy, leave out the &:

    p := &o or { return }
    p.Move()

On the way to a place under & an or unwraps in place, and this changes what o holds:

    inc(&(o or { return }).x)

Its block has to leave. A block that gives a value, as in or { Point{} }, has no place to
give: the or copies then, and the call would change the copy.

In a function with type parameters, what an interface value holds is not borrowed as a
type parameter that may stand for an interface type:

    func over[T any](e inout any, v sink T) {
        held := &e.(T) or {
            return
        }
        held = v
    }

A borrow of what a value holds names a type the value is stored as, and no value is
stored as an interface type. With T standing for a set of methods, held would only lend
what e holds and could not be given another value; with a closed union there would be
nothing to borrow. The body is checked once, for every type T may stand for, so the form
is refused where it is written. Take the value out, without the &: e.(T) is a T of its
own. Or list the types of T in its constraint, as in [T ~int | ~string]: none of them is
an interface type then, and the borrow is a place.
`},
	{DependentEscapes, "a window that would outlive what it borrows from", `
A slice expression, s[a:b], copies no elements: it makes a window, a value that refers
to part of a slice or an array that something else owns. A parameter of a slice type in
the default or the inout mode is a window too, of whatever the caller lent. A window can
be read, passed as an argument and held in a local variable or in a field of a view
struct, and a function that says so with from returns it. It cannot be given to a sink
parameter, stored in any other struct, a slice, a map or a package variable, or returned
without that word: there it could outlive the slice it refers to, and would then refer to
memory that has been freed.

Example of the mistake:

    func tail(values []int) []int {
        return values[1:]
    }

To lend the caller the elements where they are, name what they are a part of. The caller
then uses the window for as long as it leaves values as it is, and frees nothing:

    func tail(values []int) []int from values {
        return values[1:]
    }

To give the caller elements to keep, copy them into a slice of their own:

    func tail(values []int) []int {
        return clone(values[1:])
    }

A value that is to hold the window, such as a parser or a cursor, is declared as a view:

    type Parser view struct {
        src []byte
        pos int
    }

    func parse(text []byte) Parser {
        return Parser{src: text[1:]}
    }

The field src refers to the elements where they are, and the view is used for as long as
these stay as they are.

To avoid the copy, do the work where the slice lives: a window can be passed down to any
function that reads it or writes its elements.

    func sum(values []int) int {
        total := 0
        for i := 0; i < len(values); i++ {
            total += values[i]
        }
        return total
    }

    func main() {
        all := []int{1, 2, 3}
        println(sum(all[1:]))
    }

That holds for a parameter of an interface type too. A parameter that only reads is
lent what it is given, so a window may go there as an interface value, and nothing is
stored: describe(all[1:]) for func describe(v Sized). A window lent with & goes to an
inout parameter of an interface type the same way. What stays an error is an interface
value that owns what it holds: a variable, a field, a sink parameter. A window is no
value of a ... parameter either.

A function value that borrows is held to the same rule. A function that is declared
with from returns a function value that borrows from an argument:

    func (s Set) All() iter.Seq[int] from s { ... }

What s.All() returns refers to s for as long as it is used. It can be ranged over,
called, lent to a function, given to an adapter such as Filter(s.All(), keep), and held
in a new local variable, seq := s.All(). A method of its type is called on it where the
method takes its receiver in the default mode; one that takes it with inout or sink is
not. It cannot be stored in a struct, a slice, a map or a package variable, given to a
sink parameter, assigned to a variable that exists already, or returned by a function
that does not say from itself: there it could outlive s.

    type View struct{ items iter.Seq[int] }

    v := View{items: s.All()}       refused: the field would outlive the loan of s

Keep the set, and call All where the items are needed. A function that hands the
sequence on says what it borrows from, and may then return it:

    func (r Registry) Names() iter.Seq[string] from r {
        return r.names.All()
    }

The parameter that the clause names keeps standing for what the caller lent there. A
slice may move its ends, a = a[1:], and is given a window of nothing else:

    func either(a []string, b []string) iter.Seq[string] from a {
        if len(a) == 0 {
            a = b[:]                    refused: the caller does not keep b lent
        }
        return values(a)
    }
`},
	{OwnerOrWindow, "a variable that would be an owner at one time and a window at another", `
A local variable of a slice type is one of two things for its whole life. It owns its
elements when it is declared from a literal, a call or another owner: the elements are
freed when the variable dies. Or it holds a window, when it is declared from a slice
expression such as s[a:b]: it refers to elements that another variable owns, and frees
nothing. The declaration decides which, and an assignment cannot change it: the same
variable would have to free its elements on one path and leave them alone on another.

Example of the mistake:

    func main() {
        s := []int{1, 2, 3}
        t := []int{4}
        t = s[1:]
        println(len(t))
    }

t owns the slice it was declared with, and s[1:] is a window of s. To keep the elements,
copy them:

    t = clone(s[1:])

To look at them without a copy, use a variable that holds windows:

    w := s[1:]
    println(len(w))

The other direction is the same mistake: a variable that holds a window cannot be
assigned a slice that owns its elements, since nothing would free them. Take a window of
the owner:

    w = t[:]

A variable that is declared without a value, as in var head []int, is decided by the
first value it is assigned.
`},
	{WindowLength, "a value that is only lent in part, changed as a whole", `
Some values that a function is lent for writing are a part or a view of what the caller
has, not the caller's variable itself. Their contents can be changed, and they cannot be
given another value as a whole.

A parameter of a slice type that is declared inout is a window of the caller's slice. The
function can read its elements and write them. It cannot change how many there are: the
caller may have lent a part of a slice, as in &buf[4:], and a part of a slice cannot
grow or shrink. So the parameter is never assigned as a whole, and never appended to.

Example of the mistake:

    func reset(xs inout []int) {
        xs = []int{}
    }

A function that changes the length of a slice declares the parameter inout var. It is
then lent the variable that owns the slice, never a part of one, and may append to it,
cut it short and assign it:

    func reset(xs inout var []int) {
        xs = []int{}
    }

    func main() {
        xs := []int{1, 2, 3}
        reset(&xs)
        println(len(xs))
    }

The caller writes &xs as before; what changes is that reset(&xs[1:]) is no longer
allowed, since a part of a slice has no length of its own. The compiler offers the fix
when no call of the function lends a part. See E0819 for the other side of the rule.

The other way is the one append itself takes: the function takes the slice over and
returns the new one.

    func reset(xs sink []int) []int {
        return []int{}
    }

The caller then writes xs = reset(xs).

When the slice is a field of a struct, the struct can be lent instead: a field of an
inout parameter is a place like any other, and can be assigned and appended to.

    type Stack struct{ items []int }

    func (s inout Stack) Push(v int) {
        s.items = append(s.items, v)
    }

The same holds for a variable that holds a window: swap, replace and take change values
that their places own, and a window owns nothing. Name the elements to change, as in
swap(&w[0], &w[1]). Nor does pop take an element out of a window: it makes the slice
shorter, so it is given the place that owns the slice.

A field of a view struct that is not marked sink is a window as well: it refers to elements
that something else owns. To let the view refer to others, assign the field, as in
row.Key = other. Two such fields are exchanged with a.Key, b.Key = b.Key, a.Key.

A variable that is declared with & from a place that owns its slice is no window: it is
that place, and swap(&row, &xs) after row := &grid[0] exchanges grid[0] and xs. It
becomes a window when the function gives it one somewhere; the message then shows that
statement. See E0819.

An inout parameter of an interface type borrows the caller's value under the interface.
The caller may have lent a variable of any type that implements it, so another value of
the interface may not fit in that variable. The methods of the value can be called, also
those the interface lists as inout, which change the caller's value where it is, and it
can be passed on. To give the caller another value, return it, or declare the parameter
inout var: it is then the caller's variable, of the interface type itself, and the
caller lends a variable that is declared with the interface type.

    type Stepper interface {
        inout Step() int
    }

    func restart(s inout Stepper) {
        s = Counter{}
    }

The caller of restart may have written restart(&log) with a variable of another type
that implements Stepper, and a Counter cannot be stored in that variable. A borrow of
such a parameter, b := &s, stands for the same value and cannot be assigned as a whole
either.

A borrow that sees what a value holds as an interface type is the same kind of value:

    switch v := &shape.(type) {
    case Grower:
        v.Grow()
    }

Here v reaches what shape holds, where it is, as a Grower. Its methods can change that
value. Another Grower cannot be assigned to v: shape holds only the types it was declared
for, and the new value may be of none of them. Assign to shape itself instead.

The same holds where such a borrow is written without a variable of its own, as an
argument:

    reset(&shape.(Grower) or { return })

A parameter that is declared inout var is lent the caller's variable, and what an
assertion found as a set of methods is none. Neither is it exchanged by swap nor
replaced by replace.

A borrow may also reach what an interface value holds as the type it has:

    func viaAny(a inout any) {
        grow(&a.(Ints) or { return })
    }

An interface value that is lent holds the caller's value where it is, and the caller may
have lent a part of a slice, or a function value that is only lent to be called (below).
What is reached that way is read, written in its parts and called. It is not exchanged,
replaced or lent to a parameter that is declared inout var.

An inout parameter of a function type is lent the caller's function value to call it. A
call may change what a mutating func captured, which is why the value is lent for
writing; the function never puts another function value in its place.

    type Gen mutating func() int

    func restart(g inout Gen) {
        g = zero
    }

The caller of restart may have lent a function value that borrows, such as the result of
a function with a from clause, and such a value has to stay where its source can be
watched. To give the caller another function value, return it, or declare the parameter
inout var: it is then the caller's variable, and a value that borrows is not lent to it.

    func restart(g inout var Gen) {
        g = zero
    }

The same holds for the receiver of a method of a function type, and for swap, replace
and a call that lends the parameter on as inout var. The compiler offers the word var
when no call of the function lends a value that borrows.
`},
	{CaptureEscapes, "a function literal that escapes captures a borrow or a window", `
A function literal can use the variables of the function it is written in. How it holds
them depends on what happens to the literal.

A literal that is called where it is written, passed for a function parameter, or kept
in a local variable that is only called or passed that way, borrows what it uses: it
cannot outlive the variables, so nothing is copied or moved.

A literal that is stored in a field, an element or a package variable, returned, or
given to a sink parameter escapes: it may be called after the function that made it
has returned. Such a function value owns everything it captured. Values of copy types
are copied into it and values of move types are moved into it.

A borrow or a window cannot be owned: it refers to a value that some other place owns,
and that place may be gone when the function value is called.

Example of the mistake:

    func counter(all []int) func() int {
        w := all[1:]
        return func() int { return len(w) }
    }

Give the function value something of its own. Compute what it needs before the literal:

    func counter(all []int) func() int {
        n := len(all[1:])
        return func() int { return n }
    }

or copy the elements, so that the literal captures a slice that owns them:

    func counter(all []int) func() int {
        mine := clone(all[1:])
        return func() int { return len(mine) }
    }

A view, which is declared as a view struct, refers to values that live elsewhere, and
is held to the same rule. Read what the literal needs of it before, or make a value
that owns its data, as the method Own does by convention:

    mine := line.Own()
    return func() int { return len(mine.Text) }

A function with a from clause may return a literal that holds a view, since the caller
keeps what the view borrows in place for as long as the function value is used. The view
borrows from the parameter that the clause names:

    func (l Leaf) Rows() iter.Seq[Row] from l {
        return func(yield func(Row) bool) {
            for i := range l.count {
                if !yield(l.Row(i)) {
                    return
                }
            }
        }
    }

A method value holds its receiver as a literal holds what it captures. The method of a
view is passed to a call, or held in a variable that is only called or passed on, and
then uses the view where it is. It is not kept, and not returned either: return a
literal that calls the method. No method value is made of a method that takes the view
over, one with a sink receiver: a literal calls that as well.

    size := row.Size
    println(size(), measure(row.Size))
    sizes = append(sizes, row.Size)         refused
`},
	{CallNeedsExclusive, "a function value called through a place that can only be read", `
A function type written mutating func is the type of a function that may change what
it captured, as a counter does:

    next := func() int {
        n++
        return n
    }

Every call through a value of such a type counts as a change to the value, and needs
the same access as a write: the place that holds the function value must be one that
the caller may change. A function type without the word promises that calling the
function changes nothing the function captured, and a value of it is called wherever
it can be read.

A mutating func in a local variable or in an inout or sink parameter can be called,
and so can a parameter of a function type in the default mode, which is a mutating
func with the word or without it: the function is lent for the call, with nothing
else reaching it. A mutating func in a place that is only lent for reading cannot be
called: a field of a parameter in the default mode, a field of a view struct, which only
borrows the function, and a package variable once the program is initialized. A field of a
view that is marked sink owns the function, which is called through it.

Example of the mistake:

    type Button struct{ onClick mutating func() }

    func press(b Button) {
        b.onClick()
    }

Without the rule, the same function value could be entered twice through two read only
borrows, and the second call could free something the first still uses.

Where the functions kept in the place change nothing they captured, say so in the
type, and the call is accepted as it is written:

    type Button struct{ onClick func() }

Where they keep a state of their own, lend the struct for writing:

    func press(b inout Button) {
        b.onClick()
    }

    func main() {
        b := Button{onClick: func() { println("click") }}
        press(&b)
    }

or pass the function value itself, which a parameter of a function type lends
exclusively:

    func run(f func()) {
        f()
    }

A function that is named by its declaration is not a value in a place, and is called
from anywhere.

Passing a mutating func on for a parameter counts as calling it, since the function
that receives it may call it. So call(b.onClick) in press above is the same mistake as
b.onClick(), and has the same ways out.

A conversion between two names for one type makes no second function value. With
type Click mutating func(), the call Click(b.onClick)() calls the function where it
is, and call(Click(b.onClick)) lends it where it is: both are the same mistake again.

An optional of a function type as a parameter in the default mode follows the rule
of the function parameter: with visit (func(Node))?, the caller lends what it passes
to be called, or passes none, and the function inside is called through a borrow of
the parameter, as in if g := &visit { g(n) }.

One more place only reads a function: a parameter of a function literal that is
passed where code with type parameters asks for a function of the type parameter.
With

    func Each[A any](xs []A, visit func(A)) { ... }

    type Step mutating func() int

the call Each(steps, func(s Step) { ... }) passes a function that is given each Step
of the slice. Each was written for every type A, so it only reads the values it hands
on, and it promises its caller that nothing calls them. The function literal takes
its parameter as Each lends it: s can be read and passed on to code that only reads
it, and s() is refused. To call the steps, write the loop for the type itself:

    func runAll(steps inout []Step) {
        for i := range steps {
            steps[i]()
        }
    }

A type parameter follows the rule where every type of its set holds a mutating func of
one form, all of them at the top or all in an optional. With two types Tock and Tick,
each declared as mutating func() int, and

    func run[F Tock? | Tick?](x F) int {
        return apo((mutating func() int)?(x))
    }

the conversion shows x as the function it holds, and the caller of run lends what it
passes to be called: a variable, and no field of a value that is only read. A set that
lists functions of different forms, or a type that is no function, says of none of them
what a call would be: a value of such a type parameter is lent for reading.
`},
	{HeldByLoop, "a slice or a map assigned inside a loop that ranges over it", `
A range loop holds the slice or the map it ranges over until it ends. The body may
change what is inside: it may assign elements of the slice, and it may assign, insert
and delete entries of the map. It may not give the variable another value: for a slice
that means growing it with append, shortening it or replacing it, and for a map
replacing it. The loop would go on over storage that is gone.

Example of the mistake:

    func main() {
        xs := []int{1, 2, 3}
        for _, v := range xs {
            if v == 2 {
                xs = append(xs, v)
            }
        }
        println(len(xs))
    }

In Go this loop walks the three elements that xs had when the loop started, while xs
grows behind it. Here the slice has one owner and the old storage is freed when it
grows, so the loop is rejected.

A loop that counts holds nothing, and its body may change the slice freely:

    n := len(xs)
    for i := 0; i < n; i++ {
        if xs[i] == 2 {
            xs = append(xs, xs[i])
        }
    }

For a map, build the new one in another variable and assign it after the loop.

The same holds for something the slice or map is part of: inside a loop over
x.tables[0], x.tables cannot be assigned. x.tables[1] can, and x.tables[i] cannot, since
i may be 0.

The loop holds the variable against every way of replacing it, not only an assignment
that is written in the body. Lending it for writing to a function that could replace
it is rejected too:

    type Bag struct{ items []int }

    func (b inout Bag) Add(v int) { b.items = append(b.items, v) }

    func main() {
        b := Bag{}
        b.Add(1)
        for _, v := range b.items {
            b.Add(v)
        }
    }

Collect what to add in another slice inside the loop, and add it after the loop.
`},
	{ChangedWhileBorrowed, "a value changed while a borrow of it is still used", `
A borrow refers to a value where it is: u := &users[0] makes u another name for the
first element of users, and a window w := nums[1:3] refers to two elements of nums.
Nothing is copied.

That is safe as long as the value stays where it is and what it is. So while a borrow
is in use, the value it was made from may be read and may be borrowed again for reading,
and may not be changed: not assigned, not grown or shortened, not lent for writing.

Example of the mistake:

    func main() {
        nums := []int{1, 2, 3}
        first := &nums[0]
        nums = append(nums, 4)
        println(first)
    }

append may move the elements to larger storage and free the old. first would refer to
storage that is gone. In Go the garbage collector keeps the old storage alive and first
silently refers to a stale copy; here the program is rejected.

A borrow is in use from where it is made to where it is last used, not to the end of
its block. Everything is allowed again after the last use:

    func main() {
        nums := []int{1, 2, 3}
        first := &nums[0]
        println(first)
        nums = append(nums, 4)
    }

or borrow again after the change:

    nums = append(nums, 4)
    first := &nums[0]
    println(first)

Two fields of one struct are different places: a borrow of p.name does not stop a
change to p.age. Two parts of one slice are told apart by what stands in the brackets
alone: a borrow of xs[0] does not stop a change to xs[1], and a borrow of xs[i] stops a
change to xs[j], since i and j may be equal. cb explain E0812 says more about it.

A borrow made from a borrow keeps the first one in use: with v := &u.name, the value u
was made from stays unchanged until v is last used.

A function literal that is held in a variable, and a deferred call, reach the
variables they use where they are, and borrow what those variables hold where the
literal or the defer statement is written. A variable that holds a window or a borrow
is therefore not given another one while the function value is still used:

    func main() {
        xs := []int{1, 2, 3}
        ys := []int{4, 5, 6}
        w := xs[0:2]
        first := func() int { return w[0] }
        w = ys[0:1]
        ys = append(ys, 7)
        println(first())
    }

first would read through w, which now refers to ys, and ys was never lent to it.
Declare a second variable for the other window, or use first for the last time before
w is given another value.

A method value finds its receiver as it was where the value was made, as in Go, where
it holds a copy. A deferred call that is given one keeps the receiver from changes
until the function returns:

    type Count struct{ n int }

    func (c Count) show() { println(c.n) }

    func run(f func()) { f() }

    func main() {
        c := Count{n: 1}
        show := c.show
        defer run(show)
        c.n = 2
    }

Defer a function literal that calls the method, func() { c.show() }, to see what c is
when the function returns.

The arguments of one call follow the same rule. What an argument lends stays lent
while the arguments after it are computed, so a later argument may read it and may not
change it:

    func push(st inout var []int) int {
        st = append(st, 9)
        return len(st)
    }

    func main() {
        st := []int{1, 2, 3}
        two(st[1:], push(&st))
    }

The call is to see st[1:] as it is where the argument is written. Go compiles the call
and does not say whether two sees the slice from before or after push; here the program
is rejected, and says which it means:

    n := push(&st)
    two(st[1:], n)

What is held is the part that is lent, so a later argument may change another part:
two(t.head, push(&t.rows)) is accepted, also where the fields are reached through a
pointer.

A variable that is lent whole for writing, as in grow(&st, push(&st)) with a parameter
declared inout var, is the variable itself, so the call sees what the later argument
did to it, as it does in Go. Where cur is a borrow, cur in an argument, or in front of
the dot, is the place that cur leads to there, and a later argument may change what is in
that place and may not have cur lead to another one:

    cur := &rows[0]
    cur.Add(next() or {
        cur = &rows[1]
        0
    })

Compute the later argument before the call. Such a block may do it where it leaves the
call behind, with return, break or continue.

A part that is lent for writing is found through the slice
or the pointer it lives in, and that one stays as it is while the later arguments are
computed:

    grow(&grid[0], pushRow(&grid))
    grow(&p.items, renew(&p))

Both are rejected: the call is to write the element, and the field, that the argument
names where it is written, and pushRow and renew put them somewhere else. A later
argument may change other parts, as in grow(&grid[0], push(&grid[1])) and
grow(&p.items, push(&p.rest)). A field of a struct and an element of an array stay
where they are, and are not held. A function value is lent to be called and to nothing
else, so run(f, f()) is accepted.

A slice parameter declared inout without var takes a window of the slice that is there
where the argument is written. A later argument may change the elements of that slice,
which the call then sees. It may not grow or move the slice, or give the variable another
one:

    fill(&st, inc(&st[0]))       one element is changed
    fill(&st, push(&st))         rejected: push may put the elements somewhere else

Two parts of one slice that share nothing may stand in one call, each lent whole for
writing: both(&grid[0], &grid[1]).

What a method is called on follows these rules like an argument that stands in front of
the others. st.fill(st.push(9)) and grid[0].grow(pushRow(&grid)) are rejected for a
method that changes its receiver; compute the argument first:

    n := pushRow(&grid)
    grid[0].grow(n)

A function literal that is only called borrows what it uses where the literal is
written. For a borrow that means the place the borrow refers to then:

    u := &a
    read := func() int { return u.n }
    u = &b                   read would go on with a
    println(read())

In Go the literal shares the variable u, and read would see b. cb does not give the
program another meaning without a word: the borrow is not given another place while
the literal is still used. Use the literal for the last time before, or declare a
second borrow for the other place. Before the literal is written, and after its last
use, the borrow goes from place to place as it likes; a literal that is written in a
loop, with a borrow declared in the loop, starts anew every turn.

Deferred calls run when the function returns, the last one deferred first, and each
runs to its end before the next one begins. What a deferred call was lent stays lent
until that call has run, so a call deferred after it, which runs before it, does not
change it:

    p := &ps[0]
    defer func() { println(p.n) }()
    defer func() { ps = append(ps, P{n: 3}) }()     the append would run first

Written the other way round, the program is accepted: the call that grows ps runs once
the call that reads through p is over. A defer statement in a loop defers a call in
every turn, and the calls of a later turn run before those of an earlier one, so two
defer statements in one loop are held to the rule in either order.

What a function with a from clause returns borrows from the parameter that the clause
names, and stays lent with it up to the return: the caller reads through it what the
parameter holds then.

    func (s inout Set) Grown() iter.Seq[string] from s {
        seq := s.All()
        s.items = append(s.items, "x")       seq would read the old items
        return seq
    }

Change the parameter first and make the function value after that. A deferred call
runs when the value to return is already made, so it reads the parameter and does not
change it.

A clause that names a whole value keeps all of it lent while the result is used. Where
everything that the function returns lies in one field, the clause can name the field,
and the rest of the value is free:

    func (r Reader) Pending() []byte from r.buf { return r.buf[r.pos:] }

    p := r.Pending()
    r.pos = 0             accepted while p is used

E0822 says what such a clause may name.
`},
	{MovedWhileBorrowed, "a value moved while a borrow of it is still used", `
A borrow refers to a value where it is. A value of a move type that is assigned to
another variable, returned, or passed to a sink parameter leaves its place, and the
place holds nothing afterwards. A borrow of it would be left with nothing to refer to.

Example of the mistake:

    func consume(xs sink []int) int { return len(xs) }

    func main() {
        nums := []int{1, 2, 3}
        w := nums[0:2]
        n := consume(nums)
        println(n, len(w))
    }

A borrow is in use from where it is made to where it is last used. Use it for the last
time before the value moves:

    func main() {
        nums := []int{1, 2, 3}
        w := nums[0:2]
        k := len(w)
        n := consume(nums)
        println(n, k)
    }

An assignment through a borrow stores its value after the value is computed, so the
borrow is in use by the statement itself. A value cannot be moved into a place that a
borrow reaches inside that same value:

    type Tree []Tree

    t := Tree{Tree{}, Tree{}}
    row := &t[0]
    row = t                  t would be stored inside itself

Nothing would reach the value afterwards, and nothing would free it. Store a value of
its own there: a clone, or a value made of other parts.

The same holds for a value that is assigned to itself through a borrow of it:

    xs := []int{1, 2}
    row := &xs
    row = xs                 xs is taken out of the place it is stored in

Remove the statement where the borrow always refers to that value: it would change
nothing.

A deferred call runs once, when the function returns, so it may give away a variable of the
function, itself or in a function literal:

    f := open(name) or return
    defer func() { f.Close() or { println(err.Error()) } }()

It takes f over when it runs. Until then the function has f and may use it, but not give
it away itself. The deferred calls run the last one first, so the others that name f are
function literals, which reach f when they run, and are deferred below this one. Where the
function gives the value away on some of its ways, let an optional hold it: take(&f) takes
the value out and leaves none for the deferred call to find.
`},
	{UsedWhileLent, "a value used while a borrow that is written through holds it", `
A borrow that the function writes through holds its value alone. From where the borrow
is made to where it is last used, no other name reaches the value: not to change it,
and not to read it either.

A borrow made with & is such a borrow when the function writes through it. A window
made with &, as w := &nums[1:3], always is.

That is decided for each place the borrow is given. A place is borrowed for writing
when the function writes through the borrow while it holds that place, itself or
through a borrow or a window that was made from it then; a write that may happen on
some way through the function counts. What the function writes through the same
variable while it holds another place does not:

    a, b := []int{1}, []int{2}
    x := &a
    y := x[0:1]
    x = &b
    x[0] = 20
    println(a[0])
    println(y[0])

is right: the one write through x reaches b, so a is borrowed for reading, and it may
be read while y, which was made from x when x held a, is still used. With x[0] = 9
before y := x[0:1], x would hold a for writing, and y would keep that hold until its
last use. The message shows the write that makes the borrow one for writing. A variable
that is given a window, as v := w for a slice w that is lent for writing, follows the
same rule for each window it is given.

A window that is written through is not copied when it is given to another variable:
v := w lends it on, as v := &w[:] does. w rests while v is in use, and can be used again
after the last use of v:

    w := &nums[0:2]
    v := w
    v[0] = 7
    w[1] = 8

is right, and a use of v after w[1] = 8 would make that assignment the mistake.

Example of the mistake:

    type user struct{ score int }

    func pass(users inout []user, i int, j int) {
        u := &users[i]
        u.score = users[j].score + 1
        println(u.score)
    }

    func main() {
        users := []user{{score: 1}, {score: 2}}
        pass(&users, 0, 1)
    }

i and j may be equal, so the compiler cannot know that the read does not see the
element that u is about to change. Two borrows for writing of users[i] and users[j]
are rejected for the same reason.

Read what is needed before the borrow is made:

    func pass(users inout []user, i int, j int) {
        other := users[j].score
        u := &users[i]
        u.score = other + 1
        println(u.score)
    }

or reach the value through the borrow until its last use. For two elements of one
slice, the builtin swap exchanges them, as swap(&xs[i], &xs[j]).

Two parts of one slice or array share nothing where the brackets show it: one of them ends
at the number or at the variable at which the other begins.

    func fill(xs inout []int, n int) {
        first, second := &xs[0], &xs[1]
        first, second = 1, 2
        head, tail := &xs[:n], &xs[n:]
        head[0], tail[0] = 3, 4
    }

Nothing is computed for that. xs[:n+1] and xs[n+1:] count as overlapping, and xs[:at] and
xs[at:] do not, after at := n+1. The variable has to keep its value for as long as the two
parts are used, and it has to be one of the function that nothing else can change: a field
and a package variable do not count, nor does a variable that a deferred call writes or
that unsafe.Addr was given. Copy such a value to a variable first.

The length of a slice belongs to the slice, and not to its elements. So len(xs) and cap(xs)
may be read while an element or a window of xs is lent for writing, and for i := range xs,
which takes no element, may count its turns. Neither goes beside p := &xs, through which xs
could be given another length, nor may the length of a map be read beside an entry that is
lent for writing.

The places that one return lends for writing are held together by the caller, so they have
to share nothing either: return xs[:n], xs[n:] is right, and this is refused, since i and j
may be equal:

    func (t inout Table) Pair(i int, j int) (Row, Row) from t {
        return t.rows[i], t.rows[j]
    }

Two fields of one struct are different places, and can be borrowed for writing at the
same time.

A function literal that is only called, or passed to a function, borrows the variables
it uses, from where it is written to the last use of the function value. One that
writes a variable borrows it for writing:

    total := 0
    add := func(n int) { total += n }
    add(1)
    println(total)
    add(2)

total is read while add, which writes it, is still used. Read it after the last call
of add. A method value that is kept in a variable borrows its receiver the same way,
for writing when the method has an inout receiver.

What a function with a from clause returns holds what the clause names, all of it. Where
the function reaches one field alone, let the clause name the field, as in from t.rows:
the rest of the value is then free while the result is used, as E0810 shows.
`},
	{BorrowOutlives, "a borrow that is used after the value it refers to is freed", `
A variable lives until the block that declares it ends, and what it owns is freed
there. A borrow of it that is still used afterwards would refer to storage that is
gone.

Example of the mistake:

    func main() {
        var w []int
        {
            inner := []int{1, 2, 3}
            w = inner[0:2]
        }
        println(len(w))
    }

inner is freed at the closing brace of the inner block, and w is read after it.

Declare the value where the borrow is declared, so that it lives as long:

    func main() {
        inner := []int{1, 2, 3}
        w := inner[0:2]
        println(len(w))
    }

or keep a value that owns what it holds in place of the borrow, with clone:

    func main() {
        var kept []int
        {
            inner := []int{1, 2, 3}
            kept = clone(inner[0:2])
        }
        println(len(kept))
    }

The values that a call gives to a ... parameter stand in a slice that is made for the call.
That slice ends with the statement, so nothing that the function returns may refer to it
longer, also where the values themselves stay:

    n := names(first, second)        refused where n is used afterwards

Declare the slice, and pass it with ... behind it:

    list := []string{first, second}
    n := names(list...)

In a loop over a function the turn is a call, and a borrow that is declared outside of the
loop goes on from one turn to the next. It is given nothing that ends with the turn, also
where nothing uses it later:

    last := &first
    for i := range count(3) {
        one := Item{n: i}
        last = &one              refused: one ends with the turn
    }

Declare the borrow in the body of the loop where only the turn needs it.

A deferred call runs when the function returns. A function literal that is deferred
uses the variables it names as they are then, so each of them has to live until the
function returns. A variable that a loop declares ends with every turn:

    for i := 0; i < 3; i++ {
        defer func() { println(i) }()
    }

Pass the value as an argument: an argument is computed where the defer statement
stands, and belongs to the call.

    for i := 0; i < 3; i++ {
        defer func(n int) { println(n) }(i)
    }

A borrow that the loop declares may be named by a deferred literal that only reads. The
literal has the place that the borrow leads to, which does not end with the turn, and
nothing changes that place until the calls have run:

    for i := range items {
        it := &items[i]
        defer func() { println(it.name) }()
    }

A literal that writes through such a borrow is refused, since the calls of two turns could
both have one place for writing.

A call that changes the value, or that uses one with a cleanup method, takes it over:

    for name := range 3 {
        f := open(name)
        defer func(f sink File) { f.Flush() }(f)
    }

A call that gives the value away needs no literal and no argument. It takes the value over
where the defer statement stands, and each deferred call owns the one of its turn. Here
Close is a method that is declared with func (f sink File):

    for name := range 3 {
        f := open(name)
        defer f.Close()
    }

Where the call does not have to wait for the function, put what one turn does into a
function of its own. What that one defers runs when it returns, at the end of the turn.

The same holds for a borrow that a loop makes in every turn, as r in
for _, r := range &rows: a deferred call that is lent r would hold it after the turn
ended. Do in the loop what does not have to wait, or defer one call outside the loop
that goes through the values again.

A value that no variable holds lives until its statement ends. A deferred call owns
such a value when it is given the whole of it, as in defer show(load()) and
defer grow(&load()). A window or a part of it is a borrow, and the value is gone when
the deferred call runs:

    defer show(load()[1:])

Give the value a name first, in a block that lasts until the function returns.

What a function with a from clause returns borrows from its argument, so it cannot be
held in a variable where the argument is a value that no variable holds:

    seq := Values(load())           refused: what load returned is freed at once

Range over it where it is made, for v := range Values(load()), which keeps the value
until the loop has ended, or name the value first:

    loaded := load()
    seq := Values(loaded)
`},
	{OperandsOverlap, "two operands of one call or builtin that reach the same value", `
An argument that is lent for writing with &, or given away to a sink parameter, has
to be the only way the call reaches that value. The function is compiled knowing that
what it may write is not also what it reads through another parameter.

Example of the mistake:

    func addAll(dst inout []int, src []int) {
        for i, v := range src {
            dst[i] += v
        }
    }

    func main() {
        nums := []int{1, 2, 3}
        addAll(&nums, nums)
        println(nums[0])
    }

Give the call two values that do not overlap. Read or clone one of them first:

    func main() {
        nums := []int{1, 2, 3}
        same := clone(nums)
        addAll(&nums, same)
        println(nums[0])
    }

Arguments that are only read may overlap freely, and so may two different fields of
one struct: f(&p.x, p.y) is accepted.

Two parts of one slice overlap unless the brackets show that they share nothing, which they
do where one ends at the number or the variable at which the other begins. So the first two
of these calls are accepted, and the third is not, since i and j may be equal:

    fill(&nums[:i], nums[i:])
    exchange(&nums[0], &nums[1])
    fill(&nums[:i], nums[j:])

cb explain E0812 says more about it. A function may also be lent the slice once, with the
index where its parts meet, and work on one part after the other.

An argument of a copy type, for a parameter that has no mode or is declared sink, is a
value and not a way to anything: the function gets its bytes, which are read before
the call is lent what it writes. So an argument may read a part of what the same call
changes:

    s.add(s.n)
    v.Set(v.Len()-1, x)
    bump(&xs[0], xs[2])

A number, a string, a raw pointer, and a struct or an array of them are such values. A
slice, a map, an owning pointer and every other move type are lent where they are, and
a type that holds a cell is handed over where it is, so those stay rejected, and so
does an argument written with &.

A mutating func that a call is lent is lent to be called, and each call of it may
change what it captured. So it has to be the only way the call reaches it, as what is
lent for writing has to be: twice(next, next) is rejected for a next that keeps a
count. A function whose type promises that a call changes nothing, a func() int, is
lent to be read, and may be passed twice.

The builtins that take two places follow the same rule. swap(&a, &a) and
swap(&p, &p.next) are rejected, and replace(&x, x) is rejected because the new value
would be moved out of the place it is stored in. One exception is made, because swap
is known to handle it: two places that are written alike and differ only in an index.
Two elements of one slice or array, as swap(&xs[i], &xs[j]), the same part of two
elements, as swap(&xs[i].name, &xs[j].name), and elements of two rows of a grid, as
swap(&g[i][0], &g[j][0]), are accepted: such places are one place or do not overlap,
and nothing happens when the indices are equal. An element and a part of an element,
as swap(&nodes[0], &nodes[0].kids[0]), are not written alike and stay rejected.

append and copy read elements and write elements, and both are written for a source
that is a part of the slice they change, as Go's are: xs = append(xs, xs...) and
copy(buf, buf[2:]) are accepted.

A function value that changes a value is a way to that value too. A call that is
given such a function value and is also lent the value has two ways to it:

    push := bag.Push
    defer each(bag.items, push)

each would read bag.items while push changes bag. Give the call a copy or a clone of
what it reads.

An argument that is copied is read before the call takes over an argument that is
moved, so eat(d, d.n) with a sink parameter for d passes what d.n held. An argument
that is lent is lent when the call is made: both(d, d), which lends d and gives it
away in one call, is rejected.
`},
	{LentAndNamed, "a package variable lent for writing to a function that uses it by name", `
A package variable is written only while the program is initialized: in its
initializer and in the init functions. After that it is frozen, and every function
reads it freely.

While the program is initialized, an init function may lend a package variable for
writing with &. The function that receives it then has two ways to the same value
when it also uses the variable by its name: its parameter, which it may write, and the
name, which it reads. That is the mistake of two arguments that overlap (E0814), in a
form no call shows.

Example of the mistake:

    type config struct{ items []string }

    var cfg config

    func setup(c inout config) {
        first := &cfg.items[0]
        c.items = append(c.items, "b")
        println(first)
    }

    func init() {
        cfg.items = append(cfg.items, "a")
        setup(&cfg)
    }

append moves the items to larger storage through c, and first still refers to the old
storage through cfg.

Use the parameter alone in the function that is lent the variable:

    func setup(c inout config) {
        c.items = append(c.items, "b")
        println(c.items[0])
    }

The rule looks through calls: a function that is lent the variable may not call another
that uses the variable by name. The compiler does not follow which function stands
behind a call through a value, so such a call counts as every function it could run:

  * a call through an interface value counts as the method of every type that
    implements the interface, whether or not a value of that type is ever stored in
    one, and as what those methods call;
  * a call through a function value counts as every function that the program uses
    as a value, function literals included, and as what those call;
  * a call of a function of C counts as every extern func with a body that C can know: one
    whose address the program takes, and one that has a name for C by //cb:symbol. qsort
    calls the function that it is given, and another one may keep what it was given before.

A function that no such call can run does not count: it may use the variable by name.

A deferred call is checked the same way. defer setup(&cfg) in an init function lends
cfg until init returns, and setup must not use cfg by name.
`},
	{CaptureRebound, "a borrow or a window given something else to refer to inside a function literal", `
A borrow and a window refer to a value that another place owns. cb checks, in the
function that declares them, that the value outlives them and is not changed while
they are used.

A function literal can use a borrow or a window of the function around it: it reads
and writes through it. It cannot make it refer to something else. The literal runs
when it is called, perhaps many times, and the check of the function around it does
not follow what a call would change.

Example of the mistake:

    func main() {
        a := []int{1, 2, 3}
        b := []int{4, 5, 6}
        w := a[0:2]
        pick := func() { w = b[0:1] }
        pick()
        println(w[0])
    }

Give the window its new elements in the function that declares it. The literal can
return what is needed to choose them:

    func main() {
        a := []int{1, 2, 3}
        b := []int{4, 5, 6}
        w := a[0:2]
        second := func() bool { return len(a) > 2 }
        if second() {
            w = b[0:1]
        }
        println(w[0])
    }

A window that only the literal needs is declared inside it:

    pick := func() int {
        mine := b[0:1]
        return mine[0]
    }

A slice that is declared without a value owns its elements or is a window by what it is
given first. A literal may give it elements of its own, and no window:

    var head []int
    pick := func() { head = clone(b[0:1]) }

The body of a loop is no such literal, whatever the loop goes through. Also in a loop over
a function a borrow and a window are given another place:

    best := &rows[0]
    for i := range table.Sorted() {
        if rows[i].score > best.score {
            best = &rows[i]
        }
    }

To write the value a borrow refers to, assign without &: u = v writes through u, and
u = &v would make u refer to v.
`},
	{ModeAsName, "inout or sink as the name of a parameter that needs no name", `
The words inout and sink are modes only where they follow the name of a parameter:

    func fill(p inout []byte) int

Before a type, with no name in front, the word is the name of the parameter, as it is in
Go, where a parameter may be called sink. So in

    type Filler func(inout []byte) int

the function type has one parameter in the default mode, and inout is its name. In a
function type and in a method of an interface the name of a parameter is never used, so
the mode was most likely meant, and the compiler says so.

Example of the mistake:

    type Reader interface {
        Read(inout []byte) int
    }

Give the parameter the name _, and the word after it is its mode:

    type Reader interface {
        Read(_ inout []byte) int
    }

A name of your own does as well, and tells the reader more: Read(p inout []byte) int.

Where one parameter of a list has a name, all of them have one, and names with commas
between them share the type that follows. In func(int, inout []byte) the word int is
therefore a name too, and both parameters are of the type []byte. Written with names, the
type that was meant is func(_ int, _ inout []byte).

The mode inout var stands after the name in the same way. Where there is a name and the
mode is written before it, as in func fill(inout p []byte), the two change places:
func fill(p inout []byte).

In the declaration of a function the same spelling is accepted, since Go code names
parameters that way: func drain(sink Writer) has a parameter named sink that is lent for
reading. A call that passes &x for it gets a message that points at the name (E0801).
`},
	{CopyHeldApart, "a variable is used as if a stored literal shared it, which holds a copy", `
A function literal that is stored, returned or given away can run when the function
that made it has returned. It cannot borrow the variables of that function, so it holds
copies of those of copy types that it uses: numbers, booleans, strings, structs of them.
In Go the literal and the function share such a variable. Nothing is unsafe in the
difference, and a program that could tell it is rejected, so that code which comes from
Go never does something else in silence.

Example of the mistake:

    func main() {
        hits := 0
        handlers := []func(){}
        handlers = append(handlers, func() { hits++ })
        for _, handler := range &handlers {
            handler()
        }
        println(hits)
    }

In Go this prints 1. Here the literal counts in its own copy, and hits is still 0 where
it is printed, so the read is an error.

Let the literal return what it computes:

    func main() {
        hits := 0
        handlers := []func(int) int{}
        handlers = append(handlers, func(n int) int { return n + 1 })
        for _, handler := range &handlers {
            hits = handler(hits)
        }
        println(hits)
    }

or lend it the variable when it is called, with a parameter hits inout int and
handler(&hits) at the call.

The rule has two halves. Once a literal that changes its copy is made, the variable is
not used again by the function: not read, not assigned, not given to another literal.
Once a literal that only reads its copy is made, the variable is not assigned again,
since the literal would go on seeing the old value:

    limit := 10
    check := func(n int) bool { return n < limit }
    checks = append(checks, check)
    limit = 20

Make the literal after the last change, or pass the value when the literal is called.

A variable of a move type, such as a slice, is not copied: a literal that may run later
takes it over. The function may not give the variable another value after that, since the
literal would see it in Go, and here goes on with the first one:

    batch := []int{1, 2}
    jobs = append(jobs, func() int { return len(batch) })
    batch = []int{}

Give the first value a name of its own, full := batch, and use that one in the literal.

A literal that gives a variable away takes it over as well, also one that is only held in a
variable or passed to a function. Another value is the same mistake as long as the literal
may still run:

    f := open("a")
    done := func() { f.Close() }
    f = open("b")
    done()

This closes the first file, and in Go it closes the second.

A literal that a goroutine runs is one of these: go func() { n++ }() changes a copy of n,
and the function that started it never sees the change. The same is said of go c.count(),
where count changes its receiver and c is copied. What two goroutines change together lies
behind a lock, or is handed from one to the other.

Later means on a path from the point where the literal is made. A literal that keeps a
count nobody else looks at is right, and so is a literal made in a loop from a variable
of the loop, which each turn has for itself:

    func counter() func() int {
        n := 0
        return func() int {
            n++
            return n
        }
    }

A literal that is only called, or passed to a function that calls it, borrows the
variables it uses and shares them, as in Go.

A use counts also when it is made through something that was given the variable before
the literal was made: a borrow, a window, a function value that is called later, a
deferred call, which runs when the function returns. And a bare return reads a named
result:

    func run(fs inout var []func()) (n int) {
        fs = append(fs, func() { n++ })
        fs[0]()
        return
    }

Last, a literal that is held as a value may be called more than once, and every call
finds the same variables. So a literal made inside it that changes a copy of one of them
is made several times, like a literal in a loop: each call hands out a function value
with a count of its own, where Go would hand out functions that share one.

    func factory() func() func() int {
        n := 0
        return func() func() int {
            return func() int {
                n++
                return n
            }
        }
    }

Declare the variable inside the literal that is called several times, when each
function value is meant to have its own, or pass it with inout when it is meant to be
one.

Two more forms have the same silent difference, and the same error.

A literal that escapes and uses an inout parameter or receiver, or a part of one, would
hold a copy of a variable of the caller. In Go the parameter is a pointer and the
literal shares the caller's variable through it, for as long as the literal lives. What
the caller does with its variable afterwards cannot be seen from the function, so the
literal itself is the error:

    func counter(n inout int) func() {
        return func() { n++ }
    }

Say which of the two is meant. For a literal with a value of its own, copy it first and
use the copy, as in mine := n before the literal. For one that changes the caller's
variable, give it the variable when it is called: func(n inout int) { n++ }, and &x at
the call.

A function that is declared with from may also return a literal that uses the caller's
variable itself, which stays lent for as long as the function value is used. For an
inout view the clause needs an & for that. Without it, the result borrows what the view
refers to, and the literal would go on in a copy of the view:

    func (l inout Lexer) Marks() (mutating func() int) from &l {
        return func() int { l.marks++; return l.marks }
    }

A method value is a function value too: c.Inc holds its receiver. When it is only
called by the function that made it, it borrows c and changes it. When it is kept, it
holds a copy of a receiver of a copy type. For a method that reads its receiver that is
what Go does. For a method that takes its receiver as inout, which is Go's pointer
receiver, Go's method value shares the variable, so here it is judged like a literal
that changes its copy: the variable is not used again once the method value is made.

    c := Counter{}
    handlers = append(handlers, c.Inc)
    handlers[0]()
    println(c.n)

In Go this prints 1. Keep a function that takes the receiver when it is called, as in
func(c inout Counter) { c.Inc() }, or call c.Inc where the change is wanted. A method
value that is kept of a receiver that is a borrow, as u.Inc with u := &cs[0], is the
error where it is made, since a kept function value cannot hold a borrow.

A deferred call that is given a variable takes it over when the function returns, so that
the function can use the variable until then. In Go the call has the value that the
variable holds at the defer statement, so the variable gets no other value once the
function has gone on with the first one:

    f := open("a")
    defer f.Close()
    println(f.size)
    f = open("b")                 the call would close b

Give the second value a variable of its own, with a defer statement of its own.

A variable that is an argument of the call is not changed in place either:

    func save(f sink File) { ... }

    f := open("a")
    defer save(f)
    f.size = 3                    in Go the call has the size from before
    f.grow()                      the same

Where the later value is meant, defer a function literal: defer func() { save(f) }()
runs when the function returns and sees every change. Where the earlier value is meant,
give the call a copy, as in defer save(clone(f)). What the argument leads to may change,
since Go shares it too: the elements of a slice, the entries of a map, what a pointer
points at. So may the receiver of the call, as in defer f.Close(), since a receiver that
is changed or ended is a pointer in Go.
`},
	{WindowLentWhole, "a window lent where the variable that owns a slice is needed", `
A parameter of a slice type that is declared inout var stands for a variable of the
caller that owns its slice. The function may append to it, cut it short and give it
another slice, as a Go function does through a *[]T. So what the caller lends must be a
place that owns a slice: a variable, a field, an element of a slice of slices.

A window is not such a place. It is a view of elements that another place owns: it has no
length of its own to change, and a slice that grows may move to new storage, which the
owner would know nothing of.

Example of the mistake:

    func fill(dst inout var []byte, n int) {
        for i := 0; i < n; i++ {
            dst = append(dst, byte(65+i))
        }
    }

    func main() {
        buf := []byte{1, 2, 3, 4, 5, 6}
        fill(&buf[2:], 3)
        println(len(buf))
    }

Lend the whole slice:

    fill(&buf)

These are windows, and none of them can be lent to an inout var parameter:

    &buf[2:]                 a part of a slice
    w := &buf[2:]            a variable that holds a window
    dst inout []byte         a parameter declared inout, without var

For the third, declare the parameter of the function you are in inout var as well, when
its callers lend it variables.

A variable that is declared with & from a place that owns its slice is that place for as
long as it lives, and can be lent in its turn:

    row := &grid[0]
    fill(&row, 4)

    if line := &pages["index"] {
        fill(&line, 1)
    }

    for _, row := range &grid {
        fill(&row, 1)
    }

These grow grid[0], the entry of the map and every row. Nothing else uses the place
while the variable lives. Such a variable is the place in every way:

    row = append(row, 5)     grows grid[0]
    row = []int{1, 2}        puts another slice in grid[0], and frees the old one
    row = &grid[1]           from here on, row is grid[1]

    row = row[:1]            cuts grid[1] short, as xs = xs[:1] cuts a slice of its own
    swap(&row, &xs)          exchanges grid[1] and xs
    old := replace(&row, ys) puts ys in grid[1] and yields what was there

A value without & is written to the place, as u = v is through a borrow of any other
type. With & before another place that owns its slice, the variable stands for that
place from then on.

One value makes the variable a window with a length of its own: a window, as in
row = row[1:], row = &grid[1][2:] or row = w for a variable w that holds one. It is
then a window in all of the function, and the message shows the assignment. Declare a
second variable for the window. A cut at the end alone, row = row[:n] with no low bound
or with 0 written for it, is no window: it shortens the slice where it is. A borrow of
what an interface value holds, as in if p := &a.(Stack), is a window too, since the
interface value may have been lent a part of a slice.

A variable that a function literal uses is not given another place while the literal
is still used: see E0810.

A function that only reads and writes elements needs no var: declared inout, its
parameter takes a window, a part of a slice and a whole slice alike. Keep var for the
functions that change how many elements there are.

The same holds for a method whose receiver is declared inout var, and for an interface
that lists a method as inout var: the value they are called on is a variable that owns
its slice.

    type Stack []int

    func (s inout var Stack) Push(v int) {
        s = append(s, v)
    }

    func main() {
        st := Stack{1, 2, 3}
        w := &st[1:]
        w.Push(4)
    }

Here w.Push(4) is the mistake, and st.Push(4) is right.

An interface value can be lent too, and then it holds the caller's value where it is.
What it holds may be a part of a slice: a parameter declared a inout Setter, where Setter
lists no inout var method, accepts set(&st[1:]). Inside such a function nothing says
whether a holds a window, so a is not asked, with & before it, for an interface that
lists a method as inout var:

    type Setter interface {
        inout Set(v int)
    }

    type Pusher interface {
        inout var Push(v int)
    }

    func sneak(a inout Setter) {
        if p := &a.(Pusher) {
            p.Push(1)
        }
    }

The test would find the type Stack, which has Push, and Push would grow a window.
Declare the parameter a inout Pusher: the caller then lends a variable that owns its
slice, and a.Push(1) needs no test. An interface value that owns what it holds, as in
var a any = Stack{1, 2, 3}, never holds a window and may be asked.
`},
	{VarNotSlice, "inout var on a value that is no slice, interface value or function", `
The word var after inout is for slices, for interface types and for function types. An
inout parameter of any other type is lent the caller's variable already: the function
may assign it as a whole, add entries to a map, and change every field of a struct.
Three kinds of type are different. The caller may lend a part of a slice, as in
&buf[4:], so that an inout slice is a window whose length is fixed. The caller may lend,
as an interface type, a variable of any type that implements it, so that an inout
parameter of an interface type holds the caller's value where it is and cannot be given
another one. And the caller may lend a function value that borrows, so that an inout
parameter of a function type is called and never replaced. inout var asks for the
caller's variable instead: one that owns its slice, which the function may grow, one of
the interface type itself, which the function may give another value, or one whose
function value the function may replace.

Example of the mistake:

    type Counter struct{ n int }

    func bump(c inout var Counter) {
        c.n++
    }

Remove var:

    func bump(c inout Counter) {
        c.n++
    }

The same holds for the receiver of a method. A named type whose underlying type is a
slice is a slice here, so this is right:

    type Stack []int

    func (s inout var Stack) Push(v int) {
        s = append(s, v)
    }

And so is this, for an interface type:

    type Shape interface {
        Area() int
    }

    type Square struct{ side int }

    func (s Square) Area() int { return s.side * s.side }

    func shrink(s inout var Shape) {
        s = Square{1}
    }

    func main() {
        var s Shape = Square{4}
        shrink(&s)
        println(s.Area())
    }

What is lent to shrink is a variable that is declared as a Shape. A variable of type
Square is none: the function may store any Shape in what it is lent.

And this, for a function type:

    type Gen mutating func() int

    func zero() int { return 0 }

    func restart(g inout var Gen) {
        g = zero
    }

Without var, restart could call g and could not assign it. See E0806.

A closed union, as in type Size interface { int | []int }, is written as an interface
and is none of the three kinds: its value is kept in the variable itself, as a struct is,
so inout lends the variable and var is refused on it.
`},
	{ReachedThroughTarget, "a place reached through what the same statement assigns", `
An assignment with several places on the left stores its values from left to right. A
place further right that is found through something an earlier place of the statement
assigns would be found through the new value:

    row := &grid[0]
    row, row[0] = &grid[1], 50     which row is row[0]?

In Go every place on the left is found before any value is stored, so Go writes to the
first row. A slice that a variable owns is freed when the variable is given another one,
so that for

    xs, xs[0] = ys, 8

Go's meaning cannot be given at all: the elements that xs had are gone. cb refuses such
a statement in place of giving it a meaning of its own. Write two statements, in the
order that is meant:

    row[0] = 50
    row = &grid[1]

A place that is written through a borrow is the place the borrow stands for:

    row := &grid[0]
    row, grid[0][0] = []int{7, 7}, 5      row is grid[0], so this assigns grid[0] first

The message shows where the borrow was given the place. For a borrow that the function
gives another place somewhere, the compiler does not follow which place it stands for
at the statement, and takes it for the one the later place is found through.

The rule covers what is found through a slice, a map, a pointer or a borrow: an element,
an entry, or a field behind a pointer. A field of a struct variable is part of the
variable, with nothing in between, so this is accepted, and means what it means in Go:

    p, p.n = q, 9

An index is computed before anything is stored, as in Go, so this is accepted too:

    i, a[i] = 2, 7                 stores 7 in a[i] for the i of before
`},
	{FromNamesNothing, "a from clause that names no parameter and no field of one", `
A function whose result borrows from one of its parameters says so. The clause ends the
signature and names that parameter, or the receiver. The result is a place of it, which
the caller uses where it is, or a function value that uses it later:

    func (s Set) At(i int) Item from s { return s.list[i] }

    func (s Set) All() iter.Seq[int] from s {
        return func(yield func(int) bool) {
            for v := range &s.items {
                if !yield(v) {
                    return
                }
            }
        }
    }

The name after the word must be the name of a parameter or of the receiver of the
function. This is refused:

    func (s Set) All() iter.Seq[int] from set { ... }      no parameter is named set

So is the name of a result, and the name of a variable of the package: a result can
borrow only from what the function is lent, because only that is certain to be there
for as long as the caller says.

Where the receiver has no name, give it one, and name it:

    func (Set) All() iter.Seq[int] from s        becomes
    func (s Set) All() iter.Seq[int] from s

A method that an interface lists has no name for the value that it is called on. There,
and only there, the clause calls it receiver:

    type Lister interface {
        All() iter.Seq[int] from receiver
    }

A function type has the clause as well, and the parameter that it names then has a name:

    type Lister func([]int) iter.Seq[int] from xs        becomes
    type Lister func(xs []int) iter.Seq[int] from xs

The clause may name a field of the parameter, and a field of that. The result then borrows
from the field alone, and the caller goes on using and changing the rest of the value:

    type Reader struct {
        buf []byte
        pos int
    }

    func (r Reader) Pending() []byte from r.buf { return r.buf[r.pos:] }

    p := r.Pending()
    r.pos = 0             accepted while p is used
    r.buf = []byte{}      refused while p is used

Each name leads to a field of a struct, which lies in the parameter. A method is no field,
and what is reached through a pointer, an optional or a result lies elsewhere, or may not be
there. Name what leads to it:

    func (l List) First() Item from l.head.item        becomes, where head is a pointer,
    func (l List) First() Item from l.head

The clause cannot name one element of a slice or a map: which one a result refers to is
found out while the program runs. In an interface it names receiver as a whole, since the
fields of the value behind it are not known.
`},
	{FromSeveral, "a from clause whose names do not go together", `
A result that may borrow from one of several parameters has a clause that lists them, in
parentheses:

    func longer(a []byte, b []byte) []byte from (a, b) {
        if len(a) > len(b) {
            return a[:]
        }
        return b[:]
    }

What is returned may be a place of each of them, so the caller keeps all of them lent for
as long as it uses the result. The order of the names says nothing. A result that is lent
for writing needs each of them inout: beside one that is only read, it is only read too.

A list has each name once. This is refused:

    func longer(a []byte, b []byte) []byte from (a, b, a) { ... }

Behind the results the clause speaks of every one of them. Among several, one whose type is
copied, as an int or a string, is a value of the caller's own. Any other is a place in what
the clause names, or a view of it, and all of that stays lent until the last of them has
been used:

    func cut(line []byte, sep byte) ([]byte, []byte, bool) from line { ... }

    key, value, ok := cut(line, ':')

A clause behind one result, in the list, speaks of that result alone. The caller keeps what
it names lent for as long as it uses that one, and a result without a clause is the
caller's own:

    func pair(a []byte, b []byte) ([]byte from a, []byte from b, []int) { ... }

    x, y, at := pair(a, b)
    a[0] = 0              accepted once x has been used for the last time

A signature has its clauses in the list, or one behind the list, and not both.

Fields of one parameter may stand in a list, and the rest of the parameter then stays free.
A parameter beside a field of it says the same thing twice, so this is refused as well:

    func (r Reader) Both() ([]byte, []byte) from (r.buf, r.spare)        accepted
    func (r Reader) Rest() []byte from (r, r.buf)                        refused

For a parameter that holds views, the clause tells two things apart. The name alone is what
the views borrow, and with & it is the variable that has them as well. Where the result is a
slice of views, only the second is a window of the slice. One result cannot be both:

    func pick(a []Row, b []Row) []Row from (&a, b) { ... }        refused
    func pick(a []Row, b []Row) []Row from (&a, &b) { ... }       a window of a or of b
    func join(a []Row, b []Row) []Row from (a, b) { ... }         a slice of its own

A function value that is taken over with sink stands alone in a clause. What is returned
then borrows from what that function value borrowed from, and owns what else it needs.
This is refused:

    func filter(seq sink iter.Seq[int], skip []int) iter.Seq[int] from (seq, skip)

Give the function the other value too, with sink, or make a value of the function's own
before the literal:

    func filter(seq sink iter.Seq[int], skip []int) iter.Seq[int] from seq {
        mine := clone(skip)
        return func(yield func(int) bool) { ... uses seq and mine ... }
    }
`},
	{FromNothingToBorrow, "a from clause on a result that has nothing to borrow", `
The clause speaks of what a function returns: it says that the result is a place of a
parameter, or a function value that borrows from one. A function without a result has
nothing that could borrow:

    func (s Set) Show() from s { ... }       refused

A parameter that the function only reads, or changes through inout, needs no clause:
it is lent for the call, and is free again when the call has returned. Remove the
clause.

A string has nothing to borrow from a slice of bytes either:

    func name(b []byte) string from b { return string(b[1:]) }       refused

A string is copied freely: whoever is given one may keep it for good, in a field or in a
map, and nothing shows for how long. If it referred to the bytes of b, it would be left
with bytes that are changed or gone. So string(b) makes a string with bytes of its own,
and the function is declared without the clause:

    func name(b []byte) string { return string(b[1:]) }

To hand the bytes out without a copy, return them as what they are. The caller then keeps b
lent for as long as it uses them, and a view may have such a field too:

    func name(b []byte) []byte from b { return b[1:] }

A function that is to read bytes as it reads a string takes both with a type parameter. It
is called with the bytes, and no string is made:

    func atoi[S ~string | ~[]byte](s S) int ! error { ... }

    n := atoi(h.Value) or { 0 }

A comparison with string(b), a switch over it, and m[string(b)] make no copy.

A string that lies in what the clause names is lent as any other value is:

    func (l List) At(i int) string from l { return l.names[i] }
`},
	{FromGiven, "a from clause that names a parameter the function is given", `
A result borrows from what the caller still owns. A parameter that is declared sink was
given to the function: it is the function's own, and is gone when the function returns.
There is nothing left to borrow from:

    func Last(c sink Cache) Entry from c { ... }                refused
    func Each(xs sink []int) iter.Seq[int] from xs { ... }      refused

To lend the caller a part of what it has, take the parameter in the default mode, or with
inout where the caller is to write through the result:

    func Last(c Cache) Entry from c { return c.entries[len(c.entries)-1] }

A function value that is returned may take the parameter along and own it. Remove the
clause then, and the caller may keep the result for as long as it likes:

    func Each(xs sink []int) iter.Seq[int] {
        return func(yield func(int) bool) {
            for _, v := range xs {
                if !yield(v) {
                    return
                }
            }
        }
    }

Two kinds of parameters are different: a view, which borrows what the caller still has, and
a function value, which may do so. An adapter takes a sequence over
and returns another sequence that calls it. The sequence it was given may itself borrow,
as the result of s.All() borrows s, and the adapter cannot know. Here sink with from
says that the result borrows from whatever the argument borrowed from:

    func Filter(seq sink iter.Seq[int], keep sink func(int) bool) iter.Seq[int] from seq

    evens := Filter(s.All(), isEven)        evens borrows s
    all := Filter(Count(10), isEven)        Count(10) owns what it holds, and so does all
`},
	{FromCopied, "a from clause that names a parameter which is copied", `
A value of a copy type (a number, a string, a struct or an array of such) is copied into
the function it is passed to. The function value that is returned holds a copy as well.
Nothing of the caller is borrowed, so the clause would keep the caller's variable lent
for no reason:

    func Upto(n int) iter.Seq[int] from n { ... }      refused

Remove the clause:

    func Upto(n int) iter.Seq[int] {
        return func(yield func(int) bool) {
            for i := 0; i < n; i++ {
                if !yield(i) {
                    return
                }
            }
        }
    }

A string is a copy type too: strings.SplitSeq(s, sep) keeps both strings and borrows
nothing.

Where the result is meant to change the caller's variable, lend the variable itself
with inout. The clause is accepted then, for every type:

    func (c inout Counter) Ticks() iter.Seq[int] from c

A result that is a place is lent in the default mode as well, where the parameter has
parts, a struct, an array or a slice:

    func (p Pair) First() int from p { return p.a }     a field of the caller's pair

A number, a boolean, a string and a value of an enum have no parts, and what a function
returns of such a parameter is a copy:

    func Same(n int) int from n { return n }            refused: remove the clause
`},
	{FromLentFunction, "a from clause that names a function value which is lent", `
A function value that is lent is lent to be called: by the function it is lent to, and
while that function runs. A result that borrowed it would be a second way to call it,
later, at a time when the caller may be calling it as well. For a function that changes
what it captured, that is two writers of one value:

    func Twice(seq iter.Seq[int]) iter.Seq[int] from seq { ... }      refused

A function that returns a sequence made of another sequence takes that one over. Declare
the parameter sink; with from, the result then borrows from whatever the argument
borrowed from:

    func Twice(seq sink iter.Seq[int]) iter.Seq[int] from seq {
        return func(yield func(int) bool) {
            for v := range seq {
                if !yield(v) || !yield(v) {
                    return
                }
            }
        }
    }

    for v := range Twice(s.All()) { ... }       s is lent for the loop

The same holds for an optional of a function, and for a parameter whose type is a type
parameter that may stand for a function type. Give such a parameter a shape that is no
function, as in []T, or take it with sink.
`},
	{FromNotAValue, "a method that lends from its receiver used as a value", `
A function that is declared with from is a value like any other. The clause is a part
of its type, which says which argument stays lent for as long as the result of a call
is used:

    func Values(xs []int) iter.Seq[int] from xs { ... }

    make := Values                  a func(xs []int) iter.Seq[int] from xs
    for v := range make(list) { ... }

A method value holds its receiver. Where the clause names the receiver, what a call
returns would borrow from something that the function value holds itself, and that no
type can say:

    func (s Set) At(i int) Item from s { return s.list[i] }

    at := s.At                      refused: at would hold s, and lend a place of it

Call the method where its result is needed:

    x := &s.At(i)

Or write a function literal that is passed what the result borrows from:

    at := func(s Set, i int) Item from s { return s.At(i) }
    x := &at(s, i)

A method whose clause names another parameter than the receiver is a value, as a
function is.

A method that is declared with from is ranged over by its result, with the parentheses:

    for v := range s.All { ... }        refused where All is declared with from
    for v := range s.All() { ... }

An interface lists such a method with the word receiver, and then lends what the value
in it lends (cb explain E0606):

    type Lister interface {
        All() iter.Seq[int] from receiver
    }

    func total(l Lister) int {
        n := 0
        for v := range l.All() {
            n += v
        }
        return n
    }
`},
	{NoModule, "an import of the program's own package, and no cb.mod", `
A program of several packages has a file named cb.mod at its root. It names the module
path of the program, and the import path of a package is that path followed by the
directory of the package:

    app/
        cb.mod              module example.com/app
        main.cb             import "example.com/app/store"
        store/
            store.cb        package store

cb finds cb.mod by walking up from the package it is asked to build. A program without
one is a single package by itself, and has nothing of its own to import.

Create the file at the root of the program:

    cb mod init example.com/app

The module path is yours to choose. By convention it is where the program would be
fetched from, but nothing is fetched to build it.
`},
	{BadModFile, "a cb.mod that cannot be read as one", `
A cb.mod has two lines in this version of cb:

    module example.com/app

    cb 0.1

The module line names the module path, which is the start of the import path of every
package of the program. It is made of elements with a slash between them, each of
letters, digits, dots, underscores, hyphens and tildes.

The cb line names the version of the comeback language the module is written in. A cb
that is older than that version refuses to build the module, since it does not know the
rules the module was written to.

Comments start with two slashes. The lines that name, fetch or replace other modules
(require, replace, retract, exclude) arrive with modules, and are reported as not
supported yet.

cb mod init writes the file, and never writes over one that is there.
`},
	{PackageNotFound, "an import of a package that does not exist", `
An import names a package by its whole path: the module path of the program, then the
directory of the package below the root of the module. The directory must exist and hold
at least one file that ends in .cb.

Example of the mistake, in a module named example.com/app with a directory store:

    import "example.com/app/stroe"          no such directory
    import "store"                          the module path is missing

Write the path as the module has it:

    import "example.com/app/store"

The files of a directory whose name starts with an underscore or a dot, and the files
that end in _test.cb, are not part of its package. A directory that holds only such
files is no package.

A path is written as its directories are named, letter for letter. On a disk that takes
upper and lower case for the same letter, the import "example.com/app/Store" would find
the directory store, and on another disk it would not; cb compares the names itself, so
a program that builds on one system builds on all. The message names the directory as it
is on the disk.

The same holds for the two Unicode forms of a letter. A letter such as ü can be written
with one code point, U+00FC, or with two, u and the combining diaeresis U+0308. The two
look the same; some disks keep them apart as two names, and others, as those of macOS
do, take them for one. cb compares the names in Unicode normalization form C, and when
the path and the directory write a letter in two forms, the message names the letter and
the code points of each. Write the path as the directory is named, or rename the
directory to the name the path writes.
`},
	{PackageClauseDiffers, "the files of one directory name two packages", `
A package is a directory, and every file of the directory starts with the same package
clause. The message shows the two files that disagree.

Example of the mistake, with both files in the directory store:

    package store           in store/open.cb
    package cache           in store/cache.cb

Name the same package in both, or move the file that belongs to another package into a
directory of its own.
`},
	{ImportCycle, "imports that lead back to where they started", `
A package is initialized after every package it imports. So the imports of a program can
never form a circle: no package could then be initialized first. The message shows every
import of the circle.

Example of the mistake:

    package store               import "example.com/app/cache"
    package cache               import "example.com/app/store"

Move what the two packages need of each other into a third package, which imports
neither of them, and import that one from both.
`},
	{InternalPackage, "an import of a package that is internal to another tree", `
A package below a directory named internal can be imported only by the packages of the
tree that holds that directory. With the path example.com/app/db/internal/wire, the
tree is example.com/app/db: that package and those below it may import wire, and no
other package may.

    package web                 import "example.com/app/db/internal/wire"        refused
    package db                  import "example.com/app/db/internal/wire"        accepted

It is how a group of packages keeps what it has not promised to anyone else. Use what
the tree offers to the outside, or move the package out of internal if others are meant
to use it.
`},
	{DotImport, "a dot import, which comeback does not have", `
Go lets a file take the names of a package without a qualifier:

    import . "example.com/app/shapes"       refused

comeback does not. Every name of another package is written with the package before it:

    import "example.com/app/shapes"

    func main() {
        c := shapes.Circle{Radius: 2}
        println(shapes.Area(c))
    }

A reader of the file then sees where each name comes from without reading the imports of
every file of the package, and so does every message of the compiler. Where the name of a
package is long, an import can give it a shorter one for the file:

    import sh "example.com/app/shapes"
`},
	{UnusedImport, "an import that the file does not use", `
A file imports a package to use its names. An import that nothing in the file uses is
left over from a change more often than not, and it makes the program depend on a
package, and run its initialization, for nothing.

Example of the mistake:

    import "example.com/app/shapes"

    func main() {
        println("no shape here")
    }

Remove the import. Imports belong to the file: a second file of the same package that
uses shapes has an import of its own.

A package that is imported only for what its init functions do is given the blank name,
which says so:

    import _ "example.com/app/register"

An import of c with a //cb:link above it is used by that alone, since a function of a
library may be declared with other types than those of c.
`},
	{ImportOfProgram, "an import of a package named main", `
A package named main is a program: a build ends in it, and its function main is where
the program starts. Nothing can import it.

What two programs share goes into a package of its own, which both import:

    app/
        cmd/server/main.cb      package main, imports example.com/app/core
        cmd/tool/main.cb        package main, imports example.com/app/core
        core/core.cb            package core
`},
	{NotExported, "a name that its package does not export", `
A package decides what the rest of the program may use by the first letter of each name.
A name that starts with an upper case letter is exported. Any other name belongs to the
package, and can be changed or removed without a look at the rest of the program.

    package shapes

    type Circle struct {
        Radius float64      exported: other packages read and write it
        cache  float64      not exported: only package shapes sees it
    }

    func Area(c Circle) float64 { ... }     exported
    func square(x float64) float64 { ... }  not exported

The rule is the same for the names a package declares, for the fields of a struct and
for methods. It follows that a struct with a field that is not exported can be built by
another package only with a literal that names its fields, never with one that lists
values by position, and that an interface with a method that is not exported can be
implemented only inside its package.

Use what the package exports. Where the package is yours and the name is meant for
others, give it an upper case first letter where it is declared.
`},
	{NotInPackage, "a name that the package does not declare", `
A name of another package is written with the package before it, shapes.Area, and the
package must declare it at its top level: a constant, a variable, a type or a function.

Example of the mistake:

    import "example.com/app/shapes"

    func main() {
        println(shapes.Aera(2))
    }

Where a name of the package is close to what was written, the message offers it. Methods
are not names of the package: a method is called on a value of its type, c.Area(), never
as shapes.Area(c) unless the package declares a function of that name too.
`},
	{PackageNotAValue, "a package used as a value", `
The name of an import stands for a package. A package is no value: it cannot be stored in
a variable, passed to a function, printed or compared. It is used through the names it
exports:

    import "example.com/app/shapes"

    func main() {
        x := shapes             refused
        println(shapes.Unit)    a name of the package
    }

A local variable or a parameter may have the name of an import. Inside its block the
name then stands for the variable, and the package cannot be reached there.
`},
	{ImportCaseDiffers, "import paths that differ only by upper and lower case or the form of a letter", `
Upper and lower case letters are different letters in an import path, and a program
never uses two paths that differ only by them.

Example of the mistake, in two files of one program:

    import "example.com/app/shapes"

    import "example.com/app/Shapes"

Some disks keep shapes and Shapes apart as two directories. Others, as the disks of macOS
and Windows usually are, take the two names for one directory. A program that used both
spellings would be made of two packages on one machine and of one package on another,
with two sets of package variables here and one set there. cb refuses it on every
machine, so that a program is built the same way everywhere.

The same holds for the start of the path: it is the module path exactly as cb.mod writes
it.

The same holds for the two Unicode forms of a letter. A letter such as ü can be written
with one code point, U+00FC, or with two, u and the combining diaeresis U+0308. The two
look the same, so two paths that write it in two forms look the same too; some disks keep
them apart as two directories, and others, as those of macOS do, take them for one. cb
compares paths in Unicode normalization form C, and the message names the letter and the
code points each path writes it with.

Write the path one way everywhere: the way the directory is named. The message offers
the spelling that the program already uses.
`},
	{MethodOnOtherPackage, "a method declared on a type of another package", `
The methods of a type are declared in the package that declares the type. A package that
could add methods to the types of another could change what those types do everywhere,
and two packages could give one type two methods of one name.

Example of the mistake:

    import "example.com/app/shapes"

    func (c shapes.Circle) Describe() string { ... }

Two ways out. A function takes the value as a parameter:

    func describe(c shapes.Circle) string { ... }

Or the package declares a type of its own with the other one beneath it, and gives its
methods to that:

    type Round shapes.Circle

    func (r Round) Describe() string { ... }

A value converts between the two types where the conversion is written: Round(c).

The methods of a cursor, as arena.Cursor[File, Node] is one, are declared in the package
that declares its graph, File.
`},
	{BadImportPath, "an import path that is no path", `
An import path is the module path of the program followed by the directory of the
package below the root of the module, with a slash between the elements:

    import "example.com/app/store"

It is never written from the directory of the file that imports, as Go allowed before
its modules, and it is no path on the disk:

    import "./store"                refused
    import "../store"               refused
    import "/home/me/app/store"     refused

It has no empty element, does not start or end with a slash, and holds no space and none
of the characters that a file name cannot have on every system.
`},
	{NoSourceFiles, "a directory without comeback source files", `
cb build and cb run take the directory of a package, or the files of one. The files of a
package are the files of its directory that end in .cb.

Left out are the files whose name starts with an underscore or a dot, and the files that
end in _test.cb, which are the tests of the package. A directory that holds nothing else
is no package, and the message says which files were left out.
`},
	{SeveralDirectories, "files of several directories named as one package", `
The files named on the command line are built as one package, and a package is the files
of one directory.

Example of the mistake:

    cb build main.cb store/store.cb

Name the package that the program starts in: the packages it imports are found by their
import paths, through the cb.mod at the root of the program.

    cb build .
    cb build main.cb
`},
	{ConversionElsewhere, "a conversion of a type with a cleanup method outside its package", `
A type with a cleanup method has one place where its values are made out of something
else and taken apart: the package that declares it. A conversion from or to such a type
is written there and nowhere else.

Example of the mistake, with package files declaring type Fd int and a cleanup method
that closes the descriptor:

    import "example.com/app/files"

    func main() {
        f := files.Fd(3)      refused: this makes an Fd that files never opened
        n := int(f)           refused: this takes the number out, and nothing closes it
    }

The cleanup method runs once for every value of the type, where the value dies, and it
counts on what its package put in the value. A conversion in another package would hand
it a value that the package never saw, or take a value out of its reach.

Use what the package exports: a function that makes a value, a method that gives what the
value holds. Inside the package that declares the type, the conversion is written as
usual.

The rule reaches what an optional holds, at any depth, and what a type parameter may stand
for: (func() int)?(c) for a c files.Closer?, and F(w) where F may stand for an optional of
the type, take a value apart or make one as the conversion of the value itself would. A
type with a cleanup method on the other side changes nothing. Two names for one optional
of the type convert into each other anywhere: no value of the type is made or taken apart.

The same holds for the other ways a number or a string of such a type could be made
without its package. Outside the package that declares the type, an untyped constant is
not given the type, and no operator yields it:

    var f files.Fd = 5        refused: the constant would become an Fd
    g := f + 1                refused: so would the sum
    f++                       refused
    for i := range f { }      refused: the loop would count in Fd values

A value of the type is still compared, with a constant too, and read:

    if f == 3 { }
    switch f { case 3: }
`},
	{NoFileForTarget, "a package with no file for the target", `
A file of a package is built for some targets only when its name ends in the name of a
system or of a processor, or when a //cb:build line above its package clause says so. A
package of which every file is left out this way has nothing to build on the target.

Example of the mistake, with net_linux.cb and net_darwin.cb as the only files of package
net, built with cb build --target=wasm32-wasip1:

    import "example.com/app/net"

The message lists each file with what leaves it out. Add a file for the target, with the
functions that the other files have too:

    net_wasip1.cb

or give what is the same everywhere a file of its own, with no system and no processor in
its name:

    net.cb

The names of systems are linux, darwin and wasip1, those of processors amd64, arm64 and
wasm. A file that is named on the command line is built whatever its name says, so cb
check net_linux.cb checks that file on any machine.
`},
	{TypeArgumentCount, "unsafe.Ptr, c.Func or another such type without its one type argument", `
Three types of package unsafe take a type argument in brackets: unsafe.Ptr[T], a raw
pointer to a T, unsafe.Cell[T], storage for one T, and unsafe.Room[T], storage for one T
that may be empty. So does c.Func[F] of package c, a pointer to a function of C, which has
the signature F. Each takes exactly one, and none is a type without it.

Example of the mistake:

    var p unsafe.Ptr

Say what the pointer points at:

    var p unsafe.Ptr[int]

A raw pointer that does not say what it points at has a type of its own, C's void*:

    var p unsafe.Pointer

An unsafe.Ptr[T] can be stored where an unsafe.Pointer is asked for. The other way
round is written, since it claims something: unsafe.Ptr[int](p).

A pointer to a function of C names what the function takes and returns:

    var compare c.Func[func(unsafe.Pointer, unsafe.Pointer) c.int]
`},
	{NullWithoutType, "unsafe.Null where nothing gives it a type", `
unsafe.Null is the null pointer of every raw pointer type. It has no type of its own:
it takes one from the variable it is stored in, the parameter it is passed to, or the
pointer it is compared with. Where nothing says which raw pointer type is meant, the
compiler does not pick one.

Example of the mistake:

    p := unsafe.Null

Write the type. The zero value of a raw pointer type is the null pointer:

    var p unsafe.Ptr[Node]

or convert:

    p := unsafe.Ptr[Node](unsafe.Null)

Two of them compared with each other, unsafe.Null == unsafe.Null, are the same mistake:
neither side gives the other a type.

unsafe.Null is not a nil: it fits raw pointers and nothing else. A value that may be
missing is an optional, and its missing value is none.
`},
	{OutsideUnsafe, "an operation that only an unsafe block may hold", `
A raw pointer is an address and nothing more. The compiler does not know whether the
storage it points at is still there, whether it holds a value of the type the pointer
names, or whether something else is using it. Everything that reaches through a raw
pointer is therefore written in an unsafe block, which marks the place where the
program, and not the compiler, has to be right.

Seven things need a block:

    *p, and p.f as its short form     a read or a write through a raw pointer
    unsafe.Read(p), unsafe.Write(p, v)
    unsafe.Slice(p, n)                a window from a pointer and a length
    an atomic operation
    a call of an extern function, or through a c.Func
    a call of an unsafe func
    c.Func[F](p) and unsafe.Pointer(f), which say what function lies at an address

Example of the mistake:

    func first(p unsafe.Ptr[int]) int {
        return *p
    }

Put the statement in a block:

    func first(p unsafe.Ptr[int]) int {
        unsafe {
            return *p
        }
    }

A block switches off no check. Every rule of the language holds inside it as outside:
types, ownership, borrows. It only allows the seven operations above.

Inside a block, a place behind a raw pointer is used like any other place, with one
thing to keep in mind: the compiler takes the storage to hold a value.

    *p = v                 frees what the storage held, then stores v
    unsafe.Write(p, v)     stores v and frees nothing: the first value of storage
                           that holds none yet, fresh from an allocator
    unsafe.Read(p)         takes the value out, and the storage holds none afterwards

An assignment to storage that holds no value frees bytes that are no value, and a value
that is read out twice is freed twice. A value of a move type cannot be read out of
such a place by x := *p, which would leave two owners; unsafe.Read(p) is the way.

Making a raw pointer, copying it, comparing it and computing with it need no block:
unsafe.Addr(&x), unsafe.Add(p, 1) and p == unsafe.Null are safe anywhere, since a raw
pointer does nothing until something reaches through it. The operand of unsafe.Sizeof
is not evaluated, so unsafe.Sizeof(*p) needs no block either.

A block is lexical. A function literal written inside a block is inside it; a function
that is called from a block is not.

A function declared unsafe func is one whose caller must uphold something the compiler
cannot check, so each call of it needs a block. Its own body is checked like any body:
what it does through raw pointers still stands in blocks of its own.

    unsafe func fill(p unsafe.Ptr[int], n int) {
        unsafe {
            *p = n
        }
    }

    func main() {
        x := 0
        unsafe {
            fill(unsafe.Addr(&x), 3)
        }
    }
`},
	{UnsafeUnused, "an unsafe block that holds nothing which needs one", `
An unsafe block marks where the program does something the compiler cannot check. A
reader who reviews a package for such places reads its blocks. A block that holds none
of the operations which need one sends that reader to code with nothing to review, so
it is a mistake, as an import that nothing uses is.

Example of the mistake:

    unsafe {
        p := unsafe.Addr(&x)
        println(p == unsafe.Null)
    }

Making a raw pointer and comparing it are safe. Remove the word, which leaves a plain
block, or remove the block:

    p := unsafe.Addr(&x)
    println(p == unsafe.Null)

What needs a block: a read or a write through a raw pointer (*p, p.f), unsafe.Read,
unsafe.Write, unsafe.Slice, an atomic operation, a call of an extern function, and a
call of an unsafe func. A block whose only such operation stands in a function literal
inside it is fine: the literal is inside the block.

The compiler reports this only for a program that has no other mistake, since another
mistake may hide the operation the block was written for.
`},
	{UnsafeNested, "an unsafe block inside another unsafe block", `
An unsafe block allows what is written inside it, down to the blocks and the function
literals it holds. A second unsafe inside it allows nothing more, and makes the code
look as if the lines around it were checked.

Example of the mistake:

    unsafe {
        n := *p
        if n > 0 {
            unsafe {
                *q = n
            }
        }
    }

Remove the inner word:

    unsafe {
        n := *p
        if n > 0 {
            *q = n
        }
    }

Where only a few lines of a long stretch need a block, the better fix is often the
other way round: several small blocks, each around the lines that reach through a
pointer, and safe code between them.
`},
	{UntypedDeref, "reaching through an unsafe.Pointer, which names no type", `
unsafe.Pointer is a raw pointer to anything, C's void*. It can be stored, compared,
passed to a C function and converted. It cannot be dereferenced: nothing says what
type of value is there, or how many bytes it takes.

Example of the mistake:

    func first(p unsafe.Pointer) int {
        unsafe {
            return *p
        }
    }

Convert it to a pointer that names the type. The conversion is the claim that a value
of that type is there, and it is written so that a reader sees it:

    func first(p unsafe.Pointer) int {
        unsafe {
            return *unsafe.Ptr[int](p)
        }
    }

The same holds for a field, p.f, for unsafe.Read, unsafe.Write and unsafe.Slice: each
takes an unsafe.Ptr[T].

A c.Func is the address of a function of C. What lies there is code and no value, so
nothing is read, written or computed through one: it is copied, compared, and called in an
unsafe block, as f(1).
`},
	{UnsafeFuncValue, "a function used as a value that only a call can use", `
A function declared unsafe func asks of its caller something that the compiler cannot
check: that a pointer points at a value which is still there, that a length is right.
Every call of it is therefore written in an unsafe block, where the caller answers for
it. A function value has no such place. It is stored, passed on and called by code that
does not know what it holds, so an unsafe func is called only: it is never a value, and
neither is a method declared that way.

Example of the mistake:

    unsafe func fill(p unsafe.Ptr[int], n int) {
        unsafe {
            *p = n
        }
    }

    func main() {
        f := fill
    }

Write a function literal that makes the call in a block. The literal is a function like
any other, and the block in it answers for every call made through the value:

    f := func(p unsafe.Ptr[int], n int) { unsafe { fill(p, n) } }

Where the literal can check what it is given, or captures a pointer that it knows to be
good, the value is safe to hand out. Where it cannot, the unsafety has only been hidden,
and the better answer is to pass the data and call fill where a block can stand.

For the same reason an unsafe func implements no method of an interface: a call through
an interface value does not know which method it reaches.

An extern function, which is written in C, is a value by its name: a c.Func, the pointer
to the function, which is called in a block like the function itself. One that takes over
a value with a cleanup method, by a sink parameter, is called only:

    type Fd c.int

    func (fd inout Fd) cleanup() { ... }

    extern func close(fd sink Fd) c.int

A call of close ends the value, and the compiler sees to it that the method does not run.
A call through a pointer passes a plain number, and could not. Declare the function a
second time, under another name and with the plain type, and use that one as the value:

    //cb:symbol close
    extern func closeNumber(fd c.int) c.int

    f := closeNumber
`},
	{UnsafeFuncNoCaller, "main, init or a cleanup method declared unsafe func", `
Only an unsafe block may call an unsafe func. Three kinds of function are called with no
call written anywhere in the program, so that no block can stand around the call:

    main                the program starts in it
    init                runs by itself before main
    a cleanup method    the compiler calls it when the owner of a value dies

None of them may be declared unsafe func.

Example of the mistake:

    unsafe func main() {
        p := unsafe.Addr(&counter)
        unsafe {
            *p = 1
        }
    }

Remove the word. The body of a function is checked in the same way with it and without
it, so what the function does through raw pointers stays in unsafe blocks inside it:

    func main() {
        p := unsafe.Addr(&counter)
        unsafe {
            *p = 1
        }
    }

The word unsafe before func says one thing: the caller must uphold something that the
compiler cannot check. A function that nobody calls by name has no caller to ask.
`},
	{CellUse, "a cell used as the value it holds", `
unsafe.Cell[T] is storage for one T that may be written while it is lent for reading. It
is what a counter, a lock or a cache is built from: a value whose methods only read their
receiver, and change what is inside all the same.

Because of that, the compiler cannot say what a cell holds at any moment, and safe code
never looks inside one. A cell is moved, lent and freed like any other value. It is not
read as the T it holds, not assigned one, not computed with, not printed, not compared,
not cloned, and it has no fields. There is no conversion between a cell and what it holds,
in either direction.

Example of the mistake:

    type Counter struct {
        n unsafe.Cell[int64]
    }

    func (c Counter) Get() int64 {
        return c.n
    }

    func (c Counter) Add(d int64) {
        c.n += d
    }

What a cell holds is reached through a raw pointer, which unsafe.CellData yields, and a
raw pointer is read and written in an unsafe block:

    func (c Counter) Get() int64 {
        p := unsafe.CellData(&c.n)
        unsafe {
            return *p
        }
    }

    func (c Counter) Add(d int64) {
        p := unsafe.CellData(&c.n)
        unsafe {
            *p += d
        }
    }

A cell is made from the value it holds with unsafe.Cell[T](v). This is no conversion: the
cell is a new value, and it takes v over. A type that is defined over a cell is converted
from a cell:

    type Count unsafe.Cell[int64]

    n := Count(unsafe.Cell[int64](5))

The way back is written the same way. unsafe.Cell[int64](n) is a conversion, since n is of a
type that is defined over that very cell.

The zero value of a cell holds the zero value of its T, so a struct with a cell needs no
more than Counter{}.

unsafe.Room[T] is a cell that may hold nothing, for a container that has no T yet. It is
made empty, with unsafe.Room[T](), and that is its zero value, whatever T is. A value goes
in with unsafe.Write and comes out with unsafe.Read, both in an unsafe block:

    type Slot struct {
        room unsafe.Room[File]
        full bool
    }

    func (s inout Slot) Put(f sink File) {
        unsafe {
            unsafe.Write(unsafe.CellData(&s.room), f)
        }
        s.full = true
    }

A room does not know whether it is full, so the type that has it keeps that, as full does
here, and what is left in a room is never freed. Where the T may simply be absent, an
optional, File?, does all of this without a block.

The block is where the program answers for what the compiler cannot check. Storage that
is lent for reading is written only where it lies in a cell, and a type that writes
through its cell from a method which only reads its receiver must be safe to use from
several goroutines at once: with the atomic operations of package unsafe, or behind a
lock.
`},
	{AtomicType, "an atomic operation on a type it does not take", `
The atomic operations of package unsafe read and write storage in one step, so that two
threads which use the same storage at once never see half of a value:

    unsafe.AtomicLoad(p)                     what is there
    unsafe.AtomicStore(p, v)                 stores v
    unsafe.AtomicSwap(p, v)                  stores v, yields what was there
    unsafe.AtomicCompareAndSwap(p, old, new) stores new if old is there, yields whether
    unsafe.AtomicAdd(p, d)                   adds d, yields the sum
    unsafe.AtomicAnd(p, m)                   keeps the bits of m, yields what was there
    unsafe.AtomicOr(p, m)                    sets the bits of m, yields what was there

p is an unsafe.Ptr[T], and each call stands in an unsafe block. A processor does this in
one step for an integer and for a pointer, so T is one of:

    int8 to int64, uint8 to uint64, int, uint, uintptr
    a type defined over one of them, without a cleanup method
    a raw pointer type: unsafe.Ptr[U] or unsafe.Pointer

The last three operations compute with a number and take integers only. Every operation
is sequentially consistent: it happens at one point of one order that all threads see.

Example of the mistake:

    type Flag struct {
        set unsafe.Cell[bool]
    }

    func (f Flag) Raise() {
        p := unsafe.CellData(&f.set)
        unsafe {
            unsafe.AtomicStore(p, true)
        }
    }

Keep the value in a type the operations take. A flag is a small integer:

    type Flag struct {
        set unsafe.Cell[uint32]
    }

    func (f Flag) Raise() {
        p := unsafe.CellData(&f.set)
        unsafe {
            unsafe.AtomicStore(p, 1)
        }
    }

For the other types: keep the bits of a floating point number in an unsigned integer of
its size, keep a raw pointer where an owning pointer was meant, and guard a struct, a
string or a slice with a lock, or keep it behind a raw pointer and exchange the pointer.
An integer type with a cleanup method is a move type, which an atomic operation would
copy: keep the number in storage of its underlying type.
`},
	{BadExtern, "an extern function with a receiver, type parameters or words C has no use for", `
extern func without a body declares a function that is written in C, so that comeback code
can call it. The declaration gives the name the function has in C and the types it takes
and returns there, and nothing else: a C function is no method, and it takes no type
parameters. The ... that ends the parameters of a function such as printf stands alone,
without a type: C says nothing of the arguments behind the others.

Example of the mistake:

    extern func (p Process) getpid() c.int

Leave the receiver out. The linker finds the function in the C library:

    extern func getpid() c.int

What comeback adds to a C function is written around it, in a function of comeback that
calls it: a method, a function with comeback's own types, a result with an error.

    func (p Process) ID() int {
        unsafe {
            return int(getpid())
        }
    }

extern func with a body is the other direction: a function of comeback that C calls. Its
name stands for its address, a c.Func, which a function of C is given:

    extern func byValue(a unsafe.Pointer, b unsafe.Pointer) c.int {
        unsafe { return c.int(*unsafe.Ptr[int32](a) - *unsafe.Ptr[int32](b)) }
    }

It is no method and takes no type parameters either, since C knows of neither, and it has no
..., because nothing would say what C passes there. What it needs beside its arguments
comes to it as C has it: most functions of C that take the address of a function take an
unsafe.Pointer with it, and pass that on.

extern blocking func declares a function of C that may wait for long, for a file, another
program or a lock of C. While it waits, another thread runs the other goroutines:

    extern blocking func read(fd c.int, to unsafe.Pointer, n c.size_t) c.ssize_t

That holds for a call by this name. A call through a value, as f(0, p, 8) after f := read,
is one of a function without the word, and so is every call in a program that runs with
CB_SEED: one thread runs all its goroutines, in an order that the seed decides.

It is not written before a function with a body. One that C calls may wait for a channel or
a lock as it is, and the other goroutines run meanwhile.
`},
	{ExternType, "a type that an extern signature cannot name", `
An extern declaration says what a function of C takes and returns, and the compiler
believes it. It can only name types that C has too, and that have the same size on both
sides:

    the types of package c       c.int, c.long, c.size_t, c.char, c.double, ...
    raw pointers                 unsafe.Ptr[T], unsafe.Pointer
    pointers to functions of C   c.Func[func(c.int) c.int], for int (*)(int)
    bool                         for bool and _Bool; most of the C library says int
    numbers of a fixed width     int8 to int64, uint8 to uint64, float32, float64
    structs                      whose fields are of these types, of arrays of them, or
                                 such structs, in the order that they have in C

Everything else is refused, each with what to write in its place.

    int, uint         64 bits in comeback, 32 in C: c.int, c.uint, or c.size_t for a size
    uintptr           64 bits in comeback on every target: c.uintptr_t, or uint64
    a string          unsafe.Ptr[c.char]: c.NewText makes a copy for C, which ends in a
                      zero byte, and c.String copies a text of C into a string
    a slice           its data pointer and its length, as two parameters
    an array          a pointer to its first element
    a struct with a   a struct whose fields are all of types of C, or a pointer to it:
    string or an int  C would find other fields than those that comeback has there
    *T                unsafe.Ptr[T]: C knows nothing of owning pointers
    a type with a     sink, where the function takes the value over, as close does: the
    cleanup method    call ends the value, and the method does not run. The same word on a
                      function that C calls has it own what C gives away. Elsewhere the type
                      under it, c.int for type Fd c.int, and the number of the value
    a closed enum     the integer type it is stored as, also behind a raw pointer and in
                      a struct: C can hand over any number, so the program converts where
                      the value crosses, with State(n), which yields State?, and c.int(s)
    func(c.int)       c.Func[func(c.int)]: a function value of comeback has what it
                      captured beside its code, and C could not call it

What a call passes behind the ... of a function of C needs a type of C as well, and goes
there as what it is: an int8 as an int, a float32 as a double. A constant has no type, so
the program gives it one, as in c.int(5) and c.double(0.5). No struct stands there. The ...
itself has no type in the signature of a c.Func either, since C says nothing of what comes.

The signature in the brackets of a c.Func is held to the same rule. It is the function type
itself, func(...) with no mutating or once before it, and not the name of a type.

Example of the mistake:

    extern func write(fd c.int, p []byte) c.ssize_t

Declare what C declares, and pass the parts of the slice:

    extern func write(fd c.int, p unsafe.Ptr[byte], n c.size_t) c.ssize_t

    func put(text []byte) {
        unsafe {
            write(1, unsafe.SliceData(&text), c.size_t(len(text)))
        }
    }

The types of package c have the width the target's C gives them, and each is a type of
its own: a c.long is no int64, even where both have 64 bits, so a program is written
with the same conversions for every target. A uintptr of comeback has 64 bits on every
target, and C's uintptr_t has the width of a pointer, which is 32 bits in WebAssembly:
c.uintptr_t, c.intptr_t and c.ptrdiff_t are the types of C that follow the pointer.
`},
	{ExternMode, "a mode on a parameter of an extern function that is no raw pointer", `
A function of C gets a copy of every argument. On a parameter that is a raw pointer, an
extern declaration may still write sink or inout: sink says that the C function takes
over what the pointer points at, as free does, and inout that it writes there, as read
does. The word is for the reader and for the documentation. The compiler checks nothing
by it, and the argument is the pointer either way, written without &.

On a number the word would say nothing, so it is refused there. A type with a cleanup
method, over a number or a raw pointer, is another matter: sink says there that the call
ends the value, and the compiler holds the program to it.

Example of the mistake:

    extern func abs(n sink c.int) c.int

Remove the mode:

    extern func abs(n c.int) c.int

The signature of a c.Func, a pointer to a function of C, has no modes at all: two
functions with the same parameters have one type.

An extern func with a body, which C calls, is given copies, so no mode stands on a number, a
raw pointer or a struct there. A type with a cleanup method takes sink there too: C gives
the value away, the function owns it, and the method runs where the value dies.

    extern func forget(p sink Handle) {}

Where a mode has its place:

    extern func free(p sink unsafe.Pointer)
    extern func close(fd sink Fd) c.int
    extern func read(fd c.int, buf inout unsafe.Ptr[byte], n c.size_t) c.ssize_t
`},
	{ExternResult, "an extern function that fails with ! or returns several values", `
A function of C returns one value, or none. It has no second value and no error beside
its result, so an extern declaration has neither.

Example of the mistake:

    extern func close(fd c.int) c.int ! Errno

C reports a failure through the value it returns, often -1 or a null pointer, and keeps
the number of the error where c.Errno() reads it. Declare the function as C has it, and
turn the failure into a result in a function of comeback around the call:

    extern func close(fd c.int) c.int

    func Close(fd int) int ! Errno {
        unsafe {
            if close(c.int(fd)) != 0 {
                return Errno{code: int(c.Errno())}
            }
        }
        return 0
    }

Read c.Errno() right after the call that failed: the next call of C may change it.

A C function that gives back more than one value writes the others through pointers
that it is passed. Declare those as parameters of a raw pointer type.
`},
	{ExternDiffers, "one C function declared in two ways", `
The name of an extern function is a symbol, and a symbol is one function for the linker,
wherever the program declares it. Two packages may each declare a C function they call.
Both declarations then name the same function, so both must pass the same values: the
same number of parameters, each of the same size and kind, and the same result.

Example of the mistake, in two packages of one program:

    extern func strlen(s unsafe.Ptr[c.char]) c.size_t      // package text
    extern func strlen(s unsafe.Ptr[c.char]) c.int         // package names

One of them is wrong about the C function, and a call through it would read a result
that is not there. Read the C header, and correct the declaration that differs.

Two declarations may write a value in two ways that pass the same. c.int and int32 are
both an integer of 32 bits, and every raw pointer is a pointer:

    extern func write(fd c.int, p unsafe.Ptr[byte], n c.size_t) c.ssize_t
    extern func write(fd int32, p unsafe.Pointer, n c.size_t) c.ssize_t

What passes the same on one target may not on another, since the types of package c
have the target's widths: c.long and int64 agree on Linux and not on wasm32.

The same rule holds for the functions that cb calls in the support routines of every
program, such as write, calloc, free and memcmp. A program may declare one of them, and
its declaration must pass what cb passes. The message shows what that is.

It holds for a function of the program that has a name for C as well, by //cb:symbol: only
one has the name, and where a header that the program imports declares it, C calls it as the
header says. So it takes and returns the same values.

    //cb:symbol app_log
    extern func log(level c.int, text unsafe.Ptr[c.char]) {
        ...
    }

The program calls such a function by its own name, without an unsafe block, and has no
second declaration of it.
`},
	{ExternReserved, "an extern declaration of a name that is taken", `
The name of an extern function is the name the function has in C. A few names cannot
be declared that way.

main is the function the system starts a program in. cb writes it for every program,
around the main of comeback, so a second function of that name cannot be linked. A
module of WebAssembly starts in __main_void in the same way, and the name is kept on
every target, so that a program that builds for one builds for the others.

__stack_low is a variable: the linker of WebAssembly gives it to every module, and cb
reads it to report a stack that overflows, so a function declared under that name could
not be linked with it. environ is a variable of the C library, and __executable_start and
_mh_execute_header are what the linkers of Linux and macOS mark the start of a program
with: a call of one would run what is no code. These names are kept on every target as
well.

_Unwind_RaiseException and the functions beside it that go up the stack belong to panics:
the cleanups on the way read what the runtime of cb wrote about the panic.

init is no name in comeback: it marks the functions of a package that run before main,
and nothing can call one. A C function of that name could not be called either. The
blank name _ names no function of C at all.

A function that C calls, an extern func with a body, has a name for C where //cb:symbol
gives it one. More names are taken then, those of every function that a program has from its
system or that cb may call in one: malloc, write, memcpy, pthread_create. The linker would
give the function to all who call the one of the system. A name that begins with that of
the program or the package is free: app_log, mydb_compare.

Example of the mistake:

    extern func main() c.int

A program's own entry is the main of comeback:

    func main() {
    }
`},
	{UnknownDirective, "a directive that cb does not know", `
A line comment that starts with //cb: and no space is a directive: a word to the
compiler about what stands below it. A directive that the compiler does not know is an
error and not a comment, so that a misspelled one is never skipped in silence.

Example of the mistake:

    //cb:biuld linux

    package net

Write the directive as the compiler knows it. A program writes three. One stands above the
package clause and says for which targets the file is built:

    //cb:build linux

    package net

One stands above the import of c, and names the libraries of C that the program is linked
with. One stands above an extern function, and says which function of C it is, where that
one has another name:

    //cb:link sqlite3
    import "c"

    //cb:symbol sqlite3_libversion_number
    extern func version() c.int

A comment that only happens to start this way gets a space after the slashes, as every
comment has by convention:

    // cb: the command this file documents

The line of Go that says for which targets a file is built is told of too, since the file
would be built for every target without a word:

    //go:build linux

    package net

It has another name in comeback, and calls the systems and the processors by the names that
Go has for them:

    //cb:build linux

    package net

It asks about the target alone. comeback has no tags of a user's own, no cgo and no go1.21
in it, and a file that no build is to have, which Go marks with ignore, gets a name that
begins with an underscore.
`},
	{MisplacedDirective, "a directive that does not stand where it applies", `
A //cb:build line is about the whole file, so it stands above the package clause, with
nothing but blank lines and line comments above it.

Example of the mistake:

    package net

    //cb:build linux && amd64

Move the line to the top of the file:

    //cb:build linux && amd64

    package net

Every other directive stands directly above what it is about: //cb:link above the import,
also inside of the parentheses of a group, and //cb:symbol above the extern function.
`},
	{DirectiveMisused, "a directive on what it does not apply to, or one that is written wrongly", `
A file has one //cb:build line. Two conditions are written as one:

    //cb:build unix && !arm64

//cb:link applies to the import of c, and takes the names of one or more libraries: without
lib in front and without the ending, and never a flag of the linker or a path. An import
has one such line. //cb:symbol applies to an extern function, and takes the one name that
the function has in C.

Example of the mistake:

    //cb:link -lssl -L/opt/ssl/lib
    import "c"

A flag could have the linker read or write any file of the machine that builds the
program. The source names the libraries, and whoever builds the program says where they
lie, with cb build --c-lib=/opt/ssl/lib:

    //cb:link ssl crypto
    import "c"

//cb:nopreempt is for the packages that come with cb. It says that a goroutine is not asked
for its turn inside a function, as the steps of the scheduler itself need.

Example of the mistake:

    //cb:nopreempt
    func (c inout Counter) add() { c.n++ }

It would give a function of a program nothing. Goroutines run on several threads, and those
on other threads run on while this one keeps its turn, so the directive keeps none of them
away from what the function uses. The function is written without it:

    func (c inout Counter) add() { c.n++ }
`},
	{BuildLineUnreadable, "a //cb:build line that cannot be read", `
A //cb:build line has one condition on the target: the names of systems and processors,
with ! for not, && for and, || for or, and parentheses. The file is part of its package
where the condition holds.

Example of the mistake:

    //cb:build linux darwin

    package net

A space joins nothing. Write which of the two is meant:

    //cb:build linux || darwin

    package net

Nothing follows the condition. A comment about it goes on a line of its own above it:

    // The system calls below have these numbers on amd64 only.
    //cb:build linux && amd64

    package net
`},
	{BuildLineName, "a name that a //cb:build line does not know", `
The names in a //cb:build line are those of Go:

    systems       linux, darwin, wasip1
    processors    amd64, arm64, wasm
    a family      unix, which holds on linux and on darwin

The other systems and processors that Go names, such as windows, freebsd or riscv64, are
known too, and hold on no target that cb builds for. Any other name is a mistake: taken
for a condition that never holds, it would leave the file out of every build in silence.

Example of the mistake:

    //cb:build macos

    package net

Write the name the system has here:

    //cb:build darwin

    package net

Tags of a program's own, which Go sets with its flag -tags, are not part of this version.
To keep a file out of every build, start its name with an underscore.
`},
	{CFileRefused, "a C file that clang refuses", `
The C files in the directory of a package, those whose names end in .c, are compiled with
the package. This message is what clang says about one of them, at the place in the C.

Example of the mistake, in the file area.c:

    int area(int width) {
        return width * heigth;
    }

clang reads the C as C17 with the extensions of GNU, and its warnings are not shown.

A header that is not found is reported here too. A header of the system stands in angle
brackets, as in #include <zlib.h>, and its library has to be installed with the files for
building programs. One that lies in a folder of its own is found when whoever builds names
the folder:

    cb build --c-include=/opt/zlib/include

A header of the program stands in quotes, and its name starts from the directory of the
file that includes it: #include "shapes.h".

The name of a C file says for which system and processor it is, as that of a comeback file
does: poll_linux.c is compiled on Linux alone. A name that starts with _ keeps a file out,
and so it may be included by another.

cb writes some C itself. A struct of a header that crosses by value, and a function that a
header holds with its body, are called by a function of C that stands behind the header, so
that clang decides how. Where a declaration has structs of several headers, one file reads
these headers one after the other, in the order of the declaration. This message then says
that they do not go together: two of them declare the same name in two ways, or a macro of
one changes a struct of the next. A function of C that takes the address of one of the two
structs needs no such file.
`},
	{CFileReads, "a C file that reads a file from elsewhere", `
A C file reads the files of its program, which lie below the directory of cb.mod, and the
headers of the system. It reads no other file, by #include or by #embed, and a link that
leads out of the program does not count as a file of it.

Example of the mistake:

    const char secret[] = {
    #embed "/home/ada/.ssh/id_ed25519"
    };

A package may come from anyone. A C file that could read every file of the machine on which
a program is built could put it into the program.

Copy the file to the program. For a library that lies in a folder of its own, whoever builds
names the folder of its headers:

    cb build --c-include=/opt/zlib/include

What a file reads has to be plain from its text. A macro or a pragma that writes a directive
is refused, whatever file that names:

    #define HASH #
    HASH include "table.h"

And so is a name with a backslash beside a file that is read, since the list in which clang
names the files it read shows the backslash as a slash.
`},
	{CFileOptions, "assembly, or an option for the linker, in a C file", `
Two things that a C compiler takes are refused in the C files of a package, since they can
bring any file of the machine that builds the program into it, and nothing in a build says
so. Building a package that came from someone else has to be safe.

The first is assembly:

    __asm__(".incbin \"/etc/passwd\"");

Whoever builds the program may allow it, for all of its C files, with a flag:

    cb build --c-asm

Much of what assembly is written for has a function of clang, which every processor
understands: __builtin_bswap32, __builtin_popcount, __atomic_fetch_add.

The second is a pragma that speaks to the linker:

    #pragma comment(lib, "curl")

A library is named in the comeback source, above the import of the package that needs it:

    //cb:link curl
    import "c"
`},
	{CSymbolTwice, "a name of C that is defined twice", `
What a C file defines without the word static has one name for the whole program, whatever
package the file belongs to. So the same name cannot be defined again: not in another C
file, not by the program itself, whose main is the one of package main, and not where the C
library has a function of that name which the program calls.

Example of the mistake:

    ssize_t write(int file, const void *text, size_t length) {
        return length;
    }

A linker says nothing about this one. It would give the function to everyone who calls
write, and the program would print nothing any more, though the file belongs to a package
that has nothing to do with printing.

The same holds for a C file of another package that calls a function of the system, such as
abs, whose declaration it has from a header like stdlib.h. And no C file defines what every
program has from its system, whether or not the program calls it: malloc and the functions
around it, those with which a program starts and ends, such as _start, and those that find
the way through the stack, such as _Unwind_RaiseException.

The C library becomes a part of a static program and of a module for WebAssembly, and its
functions call each other by their names. There no C file defines one that the library
needs, such as the vsnprintf that is behind snprintf.

Write static in front of a function that only its file uses, and begin the names of the
others with that of the package:

    static ssize_t write_all(int file, const void *text, size_t length);
    ssize_t calc_write(int file, const void *text, size_t length);

The functions of a C file are called by the package that the file is compiled with. Another
package that means one of them imports that package, and does not declare the function. The
same goes for a function of the program that has a name for C by //cb:symbol: the C files of
its package call it. Another package is given its address, as a c.Func.

Neither do the libraries that are loaded with a program get what its C files define: one of
them may have the name for something else. A few are made to ask the program for a function
or a variable, as flex does for yylex, and glibc for the text that --version prints. The
definition says so then:

    __attribute__((visibility("default"))) const char *argp_program_version = "calc 1.2";
`},
	{CFileNotTaken, "a C file that cannot be part of its package", `
Every file whose name ends in .c in the directory of a package is compiled with it, and is a
part of every program that imports the package. Two kinds are refused.

A package that declares no function of C cannot call what its C files hold. They are there
by mistake, or a declaration is missing:

    extern func area(width c.int, height c.int) c.int

And the name of a C file is made of the letters A to Z in either case, digits, _, +, - and
the period, so that it means the same to every C compiler and on every disk.

A C file that is no part of the package, an example or a tool, lies in another directory, or
has a name that starts with _ or ends in _test.c.
`},
	{HeaderImport, "a header of C that is not imported as one", `
A file imports a header of C by its path, as it stands behind #include, and gives it a name:

    import sqlite "sqlite3.h"

    unsafe {
        code := sqlite.sqlite3_open(path.Ptr(), &db)
    }

The name is needed, since a header has no package clause that could give it one. It stands
before everything that is taken from the header. The import does not put the names of the
header beside those of the file, as an import with a period does for a package: a header
declares hundreds of names, and any of them could be one of the program after the next
update of its library.

The name cannot be c, which is the package with the types of C in every file.

Examples of the mistake:

    import "sqlite3.h"
    import . "sqlite3.h"
    import c "sqlite3.h"

The path is made of the letters A to Z in either case, digits, _, +, -, the period and the
slash. It neither starts at the root of the disk nor leads out of the folder in which it is
looked for: another machine has other folders. A header that lies in the program outside of
the folder of the package is reached through a small one in it, which includes the other:

    #include "../shared/table.h"
`},
	{HeaderNotFound, "a header of C that was not found", `
A header is looked for in the folder of the package that imports it, and after that where
clang looks for the headers of the system.

A header that comes with a library is often a package of the system of its own: the library
is installed with the system, and its header with what is named libsqlite3-dev on Debian and
Ubuntu, sqlite-devel on Fedora. For a library in a folder of its own, whoever builds names
the folder of its headers:

    cb build --c-include=/opt/sqlite/include --c-lib=/opt/sqlite/lib

The path is written as the file is named. A disk that takes upper and lower case for the
same letter finds Table.h for table.h, and another one does not, so cb compares the names
itself.
`},
	{HeaderRefused, "a header of C that clang refuses", `
clang reads a header that a program imports, by itself and before anything else, as the C of
2017 with the extensions of GNU. The message shows what clang says of it, where it says it.

A header ends after a declaration that is whole. Where the last one lacks its semicolon or
a brace, it goes on in the file that includes the header, and means something else in each.

Many a header needs another one before it, and does not include it. Write a small header in
the folder of the package that includes both, in their order, and import that one:

    #include <stdio.h>
    #include <jpeglib.h>

It is also the place for a macro that a library wants to see before its header is read:

    #define PCRE2_CODE_UNIT_WIDTH 8
    #include <pcre2.h>
`},
	{HeaderName, "a name of a header that a program cannot use", `
A program uses the functions, the constants and the types that a header of C declares. For
some things of C comeback has no way:

    a macro with parameters, and one that stands for no constant
    a constant of more than 64 bits, and one that is another at every place or on every
        day, such as __LINE__ and __DATE__
    a variable, and the address of one
    a function that takes or returns a value of a type which only C makes
    a field of a union, a bit field, and an array whose length C does not say
    the types long double, _Complex, va_list, and those that are volatile or _Atomic

Each of them can be used from C. So write a function of C around it, in a .c file of the
package, which takes and returns what comeback has a type for:

    #include <sys/wait.h>

    int exit_code(int status) {
        return WIFEXITED(status) ? WEXITSTATUS(status) : -1;
    }

The function is declared with extern in the package, or in a header of the package that the
program imports beside the other one.
`},
	{HeaderOpaque, "a value of a type that only C makes", `
Of some types of C a program has no value, and only a raw pointer to one: those of which the
header does not say what is in them, those that C places at a multiple of more bytes than
comeback does, as aligned and _Alignas ask for, and those that end in an array whose length
C does not say.

    import sqlite "sqlite3.h"

    var db unsafe.Ptr[sqlite.struct_sqlite3]

Another name for void is such a type too, as in "typedef void CURL;": what lies there is
known to the library alone. A pointer to one is not taken for a pointer to another. A name
with "void" in it, as GLvoid, means void itself.

The library makes such a value, hands its address out, and takes the value back in the end.
So a variable, a field, an element or a parameter of the type itself is a mistake, and so is
reading one through the pointer, or a step from one to the next:

    var db sqlite.struct_sqlite3
    unsafe {
        copied := *p
    }

It is no type argument either, since what is written for every type may make a value of it:

    var held Box[sqlite.struct_sqlite3]
    var held Box[unsafe.Ptr[sqlite.struct_sqlite3]]    // the pointer can be given
`},
	{EnumSameValue, "two members of a closed enum with the same value", `
The members of a closed enum are its values. Each has a value of its own: a switch
could not tell two members with one value apart, and nothing could say which of the two
names a value has.

Example of the mistake:

    type Opcode enum uint8 {
        Query  = 'Q'
        Parse  = 'P'
        Simple = 'Q'
    }

To give a member a second name, declare the name outside the enum. It is a constant
of the type, with the value of the member:

    type Opcode enum uint8 {
        Query = 'Q'
        Parse = 'P'
    }

    const Simple = Query

A member that is given no value counts on: it has the value of the member above it
plus one, and the first member has 0. That is the other way to this error, when the
count reaches a value that a member above was given.

    type Level enum {
        Info  = 5
        Debug = 4
        Warn          // 5: the value of Info
    }

Give the member a value of its own, or put it where the count is free:

    type Level enum {
        Debug = 4
        Info          // 5
        Warn          // 6
    }

A line that is written with iota has the value it has in a const block, where iota is
the number of the line, and the members below it count on from that value.

A line named with a blank declares no member and leaves its value out: no member has
it. So a member that is given the value of such a line is this error too, since the two
lines say opposite things about one value.

    type Level enum {
        _ = iota      // 0 is left out: Level has no zero value
        Low           // 1
        High          // 2
        Off = 0       // error: the line above says that no member is 0
    }
`},
	{NoSuchMember, "a constant that is no member of a closed enum", `
A closed enum has only the values of its members. A constant meets the type in an
assignment, an argument, a comparison, a case or a conversion, and wherever it does its
value has to be that of a member. This is checked when the program is compiled.

Example of the mistake:

    type Color enum uint8 {
        Red = iota + 1
        Green
    }

    const Purple Color = 7      // no member has the value 7

    func isRed(c Color) bool {
        return c == 9           // nor the value 9
    }

Name the member that is meant:

    func isRed(c Color) bool {
        return c == Red
    }

A constant with no type that has the value of a member is that member, by the rule
that lets 1 be an int or a float64 as the place asks: c == 1 compares with Red. A
constant declared outside the block may give a member a second name, const Default =
Red, and never a value that the block does not have. To add a value to the set, add a
member to the block.

A value that a line named with a blank leaves out is the value of no member: in the
Color above with a first line _ = iota, the constant 0 is this error, and the message
shows the line.

Through a union a constant with no type is never taken as a member. With

    type Event interface { Color | Shape }

the line var e Event = 1 would mean Red only as long as no member of Shape has the
value 1, and a reader would need both declarations to tell. The program names the
member, var e Event = Red, and the compiler offers it when one member has the value.
Beside an integer type, as in interface { Color | int }, the constant is the integer.
The rule is the same wherever the union stands: under an optional or several, as the
value of a result, and in the case of a switch on a value of the union.

A number that is known only when the program runs is another matter: Color(n) tests it
there, and yields a Color?, which is none when no member has the value.
`},
	{EnumOperator, "arithmetic on a closed enum", `
The values of a closed enum are compared, with == != < <= > and >=, and never computed
with. An operator such as + could yield a value that no member has, and the type has
only its members. So +, -, *, /, %, the bitwise operators, the shifts, ++ and -- are
errors on it, and so are unsafe.AtomicAdd, unsafe.AtomicAnd and unsafe.AtomicOr on
storage that holds one.

Example of the mistake:

    type State enum {
        Idle
        Running
        Stopped
    }

    func next(s State) State {
        return s + 1            // what follows Stopped?
    }

Compute with the number and convert the result. The conversion is checked, and yields
State?, so the program says what happens past the last member:

    func next(s State) State {
        return State(int(s) + 1) or { Stopped }
    }

Often a switch says it better, and the compiler then checks that every member is
dealt with:

    func next(s State) State {
        switch s {
        case Idle:
            return Running
        case Running, Stopped:
            return Stopped
        }
    }

Flags that are combined are no closed set: Read | Write is a value that no single flag
has. They are written in Go's form, a defined integer type with a const block, which
stays open and keeps every operator:

    type Perm uint8

    const (
        Read Perm = 1 << iota
        Write
        Exec
    )

A state that is kept in an atomic is read, stored and exchanged as the member it is:
unsafe.AtomicLoad, unsafe.AtomicStore, unsafe.AtomicSwap and
unsafe.AtomicCompareAndSwap all take a pointer to a closed enum.
`},
	{EnumSwitch, "a switch on a closed enum that does not name every member", `
A switch on a value of a closed enum names every member in its cases, or has a
default. That is the point of the type: when a member is added, every switch that has
no default stops compiling, and the compiler shows each place where the new member has
to be dealt with.

Example of the mistake:

    type State enum {
        Idle
        Running
        Stopped
    }

    func name(s State) string {
        switch s {
        case Idle:
            return "idle"
        case Running:
            return "running"
        }
        return "?"
    }

Add the case, or a default where the other members are all treated alike:

    func name(s State) string {
        switch s {
        case Idle:
            return "idle"
        case Running:
            return "running"
        case Stopped:
            return "stopped"
        }
    }

A switch that names every member has a clause for every value of the type, so a
function may end in one with no return after it, as above.

What counts as naming a member: the member, a constant declared outside the block with
its value (const Default = Idle), and a constant with no type that has its value (case
0). A case that is computed when the program runs names none, since nothing proves
what it covers, so a switch that has such a case needs a default.

A member of another package that is not exported cannot be written outside that package,
and a case that writes its number names it no more than a name could. A switch there
needs a default, and the message says which members it stands for. A package can use
this on purpose: an enum that is meant to grow lists a member that is not exported, and
every switch outside the package then has a default from the start.

The rule checks a switch whose value has the type of the enum. A switch with no value
(switch { case s == Idle: }) is not checked, as in Go, and neither is a switch on an
optional of the enum yet.

A value that is no member can only be made in unsafe code. Where one reaches a switch
that names every member, the program ends there with a fatal error.

A switch on a value of a type parameter that may stand for a closed enum needs a default:
the function is checked once, for every type the parameter may stand for, and which
members an enum has is known for each use only. That is every type parameter whose
constraint lists no types (any, comparable) or lists a closed enum.
`},
	{EnumConversion, "a conversion between a closed enum and a type that is no integer", `
A closed enum converts with the integer types and with other closed enums, and with
nothing else.

    State(2)       a constant: checked when the program is compiled, and a State
    State(n)       a number known when the program runs: a State?, none for a number
                   that no member has
    State(other)   a member of another enum: by its number, in the same two ways
    int(s)         the number of a member, for every integer type

The test of State(n) is on the number as it stands, before any narrowing: for an enum
of bytes, 0x151 is no member though its low byte may be.

A float and a string are refused, both ways. Go would convert a float to an integer
type by cutting off its fraction, and string(n) of an integer is the text of the code
point n, which is neither the name of a member nor its digits.

Example of the mistake:

    type State enum {
        Idle
        Running
    }

    func ratio(s State) float64 {
        return float64(s) / 2
    }

Convert the member to its number first:

    func ratio(s State) float64 {
        return float64(int(s)) / 2
    }

For the name of a member, write a method with a switch. The compiler checks that it
names every member:

    func (s State) String() string {
        switch s {
        case Idle:
            return "idle"
        case Running:
            return "running"
        }
    }
`},
	{BadEnum, "a closed enum that is not declared as one", `
A closed enum is declared as

    type State enum {
        Idle
        Running
        Stopped
    }

    type Opcode enum uint8 {
        Query = 'Q'
        Parse = 'P'
    }

The integer type that the members are stored as follows the word enum, and is int when
none is written. The body lists the members, one on a line or after a semicolon. A
member is given a value as a constant is, also with iota, or it is given none and has
the value of the member above it plus one, 0 for the first. This code reports a
declaration that does not have that form.

No members. The members are the only values of the type, so an enum with none would be
a type that no variable could be given a value of.

    type State enum { }

A type under the enum that is no integer type. A float, a string, a boolean and another
closed enum are refused.

    type Ratio enum float64 { Half; Whole }

A type written in a member. Every member has the type of the enum, and the integer type
is written once, after enum.

    type State enum {
        Idle State = 0        // write: Idle = 0
    }

Members joined by commas, as other languages separate them. In a const block a comma
joins the names that one line declares, and such a line gives each of them a value, as
in A, B = 1, 2.

    type State enum { Idle, Running, Stopped }    // write: Idle; Running; Stopped

Only lines named with a blank. Such a line leaves its value out and declares no member,
which is how a type is given no zero value; with nothing else in the body the type has
no member at all.

    type Level enum {
        _ = iota              // leaves 0 out: add the members below it
    }

A type defined over a closed enum. It would have the set of the enum and no member of
its own, since the members are all of the first type. An alias is the enum itself
under a second name, and a second enum has members of its own.

    type Mode State           // write: type Mode = State
`},
	{RecoverDeferred, "recover deferred by itself", `
A call of recover stops a panic when a function that a defer statement names makes it.
In "defer recover()" there is no such function: recover is the deferred call itself. In
Go the statement compiles and recovers nothing.

Example of the mistake:

    func serve() {
        defer recover()
        work()
    }

Defer a function literal that calls it:

    func serve() {
        defer func() { recover() }()
        work()
    }

recover yields a value only in a function that the defer statement names: a function
literal, a function, or a method of a type that the statement knows. In a function that
one of those calls, or that is deferred through a function value or an interface value,
it yields none, and the panic goes on. A function that can stop a panic is compiled in
another way than one that cannot, so the statement has to say which it is.
`},
	{RecoverUnnamed, "a function that can recover has results without names", `
When a deferred call recovers a panic, the function with the defer statement returns. The
panic ended it before any return statement was done, so it returns what its named results
hold at that point. Results without names hold nothing that the function could return.

Example of the mistake:

    func count(list []string) int {
        defer func() { recover() }()
        return work(list)
    }

Name the result. It starts as the zero value of its type, and the deferred function may
assign it:

    func count(list []string) (out int) {
        defer func() {
            r := recover() or { return }
            log(r)
            out = -1
        }()
        return work(list)
    }

A function with a from clause lends its caller a place, and a result that it lends has no
name: after a panic there is no place to return. Such a function defers nothing that
recovers. Recover in the function that calls it, or in one that it calls for the part
which may panic.

A function that can fail has two forms. In "(out int) ! error" the name stands for the
value of a success: after a recovery the function succeeds with what out holds, unless it
was returning an error already. In "(out int ! error)" the name stands for the whole
result, and the deferred function can give it an error.

The rule holds for every function that defers one which calls recover, also one of another
package. A function that is deferred through a function value or an interface value never
gets a panic from recover, so it asks for nothing.
`},
	{ResultAcrossPanic, "a result that holds no value when a panic is recovered", `
After a recovery a function returns what its named results hold, so each of them must hold
a value wherever a panic can come from: every call, every index, every division.

Example of the mistake:

    func names() (out []string) {
        defer func() { recover() }()
        out = load()
        store(out)            // out is moved into the call, which can panic
        out = []string{}
        return
    }

Leave a value behind when the result is given away:

    store(replace(&out, []string{}))

For an optional, take(&out) does the same and leaves none. A result that is not needed
while the call runs can also live in a variable of its own, and go to the result last.
`},
	{ResultNotGiven, "a recovered panic leaves a result without a value", `
Some types have no zero value: a pointer, a result that can fail as "T ! error", a struct
that holds one of them. A named result of such a type holds nothing until it is assigned,
and a panic can come before that. So the deferred function literal that stops the panic has
to give the result its value, on every way from recover to its end.

Example of the mistake:

    func open(path string) (c *Conn) {
        defer func() {
            if v := recover() {
                log(v)                  // and c?
            }
        }()
        return connect(path)
    }

Assign the result where recover yields a value:

        defer func() {
            if v := recover() {
                log(v)
                c = offline()
            }
        }()

A way on which there is nothing to return can end with a panic. For a result that can
fail, "(c *Conn ! error)", an error is a value too: c = err makes the function return it.

Where recover yields none, no panic was stopped and nothing has to be assigned. The
compiler sees that where the program tests what recover yielded: with "if v := recover()",
with "recover() or { return }", or by comparing it with none. The value can go to a
variable first, as in "r := recover()", and r is tested in its place, as long as nothing
changes r. Where nothing is tested, every way counts as one on which a panic was stopped.
`},
	{ResultUnsure, "a deferred call uses a result that may hold nothing", `
A named result whose type has no zero value holds nothing until it is assigned. A deferred
function literal runs also when a panic passes the function, and the panic can come before
the assignment. So the literal may read such a result only where it surely holds a value.

Example of the mistake:

    func open(path string) (c *Conn) {
        defer func() { log(c.name) }()  // no c when connect panics
        c = connect(path)
        return
    }

There are three ways out. Write the defer statement after the assignment, when the call is
for a value that is there:

        c = connect(path)
        defer func() { log(c.name) }()
        return

Or ask recover first: where it yields none, the function returned, and the result holds its
value; where it yields one, assign the result before it is used:

        defer func() {
            if v := recover() {
                c = offline()
            }
            log(c.name)
        }()

Or give the result a value before the defer statement.

In a function that returns "(c *Conn) ! error", a return of an error leaves c without a
value as well. No panic passes then, so recover yields none and says nothing about c.
`},
	{ResultLentBeside, "a result is borrowed while a deferred function literal has it", `
A named result whose type has no zero value may hold nothing when a panic passes. A deferred
function literal that names it is therefore handed the result when the function is left: it
can see whether there is a value, give one, and hand the result back when it has run. While
the deferred calls run the result is not in its own place, so nothing else may borrow it
then: no other deferred call, no borrow that is used later, and no other function literal.

Example of the mistake:

    func open(path string) (c *Conn) {
        defer func() {
            if v := recover() { c = offline() }
        }()
        c = connect(path)
        defer touch(&c)                 // a second deferred call that needs c
        return
    }

Do the work in the literal that has the result:

        defer func() {
            if v := recover() { c = offline() }
            touch(&c)
        }()

Inside that literal the result is in one place until the literal returns, so a function
literal written there, deferred or not, may name it and may give it another value.

A result that surely holds a value where the defer statement stands, and wherever the
function is left after it, is not handed over: it stays in its place, and any number of
deferred calls may borrow it.
`},
	{RecoverInLoop, "recover in the body of a loop over a function", `
A call of recover stops a panic when the function that a defer statement names makes
it itself. A loop over a function is one call of that function, which is handed the body
of the loop and calls it for every turn. A call of recover that is written in the body
is so made by another function than the one it is read in, and yields none: the panic
goes on. In Go the program compiles and recovers nothing.

Example of the mistake:

    func serve(jobs iter.Seq[Job]) (failed bool) {
        defer func() {
            for job := range jobs {
                if recover() != none {
                    failed = true
                }
                job.Close()
            }
        }()
        work()
        return false
    }

Ask before the loop, in the deferred function itself, and use the answer in the body:

    func serve(jobs iter.Seq[Job]) (failed bool) {
        defer func() {
            r := recover()
            for job := range jobs {
                if r != none {
                    failed = true
                }
                job.Close()
            }
        }()
        work()
        return false
    }

The body of a plain loop, over a slice, a map, a number or a condition, is part of the
function it is written in, and recover works there as anywhere else in that function.
`},
	{ConstraintAsType, "a constraint where a type of values is expected", `
An interface is a constraint only, and no type for values, when it has a ~T term, when it
embeds comparable, copyable, cloneable or returnable, or when it embeds an interface that
is a constraint only. It describes a set of types: the types a type parameter may stand
for. No value holds "some type of the set", so a variable, a parameter, a field or a result
cannot have it as its type. The four predeclared constraints are constraints only as well.

Example of the mistake:

    type Integer interface {
        ~int | ~int64
    }

    func double(n Integer) Integer {
        return n + n
    }

Declare a type parameter with the constraint, and give the values its type:

    func double[T Integer](n T) T {
        return n + n
    }

An interface that lists types by name alone, without ~, is a closed union, and that is a
type for values: a value of it holds one of the types it lists.

    type Number interface {
        int | float64
    }

    var n Number = 2.5
`},
	{BadConstraint, "a mistake in a constraint", `
A constraint says which types a type parameter may stand for. It is an interface, or the
short form of one: a list of terms such as ~int | ~string. The rules for its terms are
those of Go.

A term ~U admits every type whose underlying type is U, so U must be a type that is its own
underlying type: int, []string, map[string]int. A declared type, an interface and a type
parameter cannot follow the ~.

    type Celsius float64

    type Temperature interface {
        ~Celsius            // reported: write ~float64, or Celsius
    }

A term names a type that is known where the constraint is written. A type parameter is no
term, and it is no constraint either. An interface is a term only when it lists types and
nothing else; one that asks for methods, and comparable, copyable and cloneable, stand on a
line of their own. No term is a result type: the one constraint that admits result types is
returnable.

    type Shown interface {
        ~int | Stringer      // reported: Stringer asks for a method
    }

    type Shown interface {
        ~int
        Stringer            // every type declared as an int that has the method
    }

A type is admitted by one term. A term that is listed twice, and a type listed beside the
~U term that admits it already, are reported.

An interface that lists types on several lines admits the types that every line admits,
and comparable, copyable and cloneable narrow the list to the types that have the property.
When nothing is left, no type argument could ever be given, and the constraint is reported.

    type Nothing interface {
        ~int
        ~string             // reported: no type is declared as both
    }

A type with a cleanup method is in no ~U term. Code written over ~int copies its values and
makes new ones, and a type with a cleanup method is never copied and never made in silence.
A term that names such a type itself admits it.

returnable stands alone. It admits every type, and every result type with them, such as
int ! error and ! error: whatever a call gives back as one value. A result has no methods
and is in no list of types, and a value that may hold an error is not compared, copied or
cloned by code that does not know its type. So an interface that embeds returnable says
nothing else, and returnable is no term beside others.

    type Shown interface {
        returnable
        String() string     // reported: no result type has a method
    }
`},
	{UnsatisfiedConstraint, "a type argument that does not satisfy its constraint", `
A function or a type with type parameters says, for each of them, which types it may stand
for: its constraint. A type argument satisfies a constraint when

  - one of the terms the constraint lists admits it, where it lists any: a term T admits
    the type T, and a term ~T every type whose underlying type is T and that has no cleanup
    method;
  - it has every method the constraint asks for, with a receiver that asks for no more than
    the constraint grants: a method listed without a mode only reads the value. A parameter
    is weighed in the same way: a method that takes it by inout satisfies one that is listed
    with inout var, and not the other way round (cb explain E0606 says why);
  - it can be compared with ==, is a copy type, or is accepted by clone and holds no raw
    pointer, where the constraint holds comparable, copyable or cloneable.

The message names the one thing that is missing.

Example of the mistake:

    func Max[T ~int | ~float64](a T, b T) T {
        if a > b {
            return a
        }
        return b
    }

    longest := Max[string]("a", "b")

string is none of the types the constraint lists. Use a type it lists, or widen the
constraint where that is what the function means:

    func Max[T ~int | ~float64 | ~string](a T, b T) T

A closed union used as a constraint means its members. The union itself is not one of
them: code written for T may add two values of T, and two values of a union may hold
different members. To take values of the union, declare them with the union as their type,
without a type parameter.

    type Number interface {
        int | float64
    }

    func Sum[T Number](xs []T) T

    total := Sum[int](counts)       // T is int
    total := Sum[Number](mixed)     // reported

A result type such as int ! error satisfies no constraint but returnable: a type parameter
stands for the type of a value that is there. Handle the result first, and give the type of
what it held.

returnable admits every type and every result type. A function declares a type parameter
with it when it gives back what another function returns, whatever that is:

    func (m inout Mutex[T]) LockGet[R returnable](f func(v inout T) R) R {
        return f(&m.v)
    }

    n := m.LockGet(func(v inout int) int ! error {
        return check(v)
    }) or return

In the body, a value of type R is moved, returned, passed on and stored, and nothing
else. It is not stored in an interface value, it is not compared, a call statement does
not drop it, and it is neither the value nor the error of a result type. The caller, who
knows what R stands for, handles the error it may hold. A type parameter with the
constraint returnable is a type argument for returnable alone.

A function that returns nothing, or several values, gives no one value for the type
parameter to stand for: the scoped call is then given a function that returns one.

cloneable admits no type that holds a raw pointer, unsafe.Pointer and unsafe.Ptr[T]
included. clone copies a raw pointer by itself as an assignment does; inside a slice, a map
or another value that owns storage, the copy of the pointer would point into the storage of
the first value. With raw pointers left out, a slice, a map or a struct of a cloneable
type is cloned, which is what a container needs. So copyable does not grant cloneable: a
type parameter that is copyable may stand for a raw pointer. A constraint that lists its
types, such as ~int | ~string, grants both.

comparable admits the types that == compares: numbers, strings, booleans, enums,
interface values, and a struct, an array or an optional made of such types. A
slice, a map and a function value have no ==, and an owning pointer is the only pointer to
its value, so two of them are never the same. Two shared values have none either: it could
ask whether they are one value, as same(a, b) does, or whether the values are equal, as
*a == *b does. A struct or an array that holds one of these is not comparable either, and
the message names the field that stands in the way.

A type parameter is a type argument where its own constraint says as much: inside
func Find[T any], a T does not satisfy comparable, since T may stand for a slice. Give T
the constraint that is asked for. One such mistake is reported once for a function, also
where the function writes the type that needs it more than once.
`},
	{TypeArgCount, "the wrong number of type arguments", `
A declaration with type parameters is given at most one type argument for each of them, in
the order they are declared. A type is written with all of its type arguments wherever it
is used.

Example of the mistake:

    type Pair[K comparable, V any] struct {
        key   K
        value V
    }

    var p Pair[string]

Give every type parameter its type argument:

    var p Pair[string, int]

The name of such a type alone is no type: var p Pair and Pair{} are refused the same
way, since there would be nothing to say which Pair is meant.

A method with type parameters of its own takes a list for those only. The type
parameters of its type are said by the value that the method is called on:

    func (p Pair[K, V]) With[W any](w sink W) Pair[K, W] { ... }

    q := p.With[bool](true)
`},
	{EmbeddedParam, "a type parameter embedded in a struct", `
An embedded field gives a struct the fields and the methods of the field's type, under
their own names. Which fields and methods a type parameter has is known for each use of
the declaration, and the declaration is checked once, for every type the parameter may
stand for. So a type parameter is not embedded, as in Go.

Example of the mistake:

    func wrap[T Named](x sink T) string {
        w := struct{ T }{x}
        return w.Name()
    }

Give the field a name, and call the methods that the constraint lists through it:

    func wrap[T Named](x sink T) string {
        w := struct{ value T }{x}
        return w.value.Name()
    }
`},
	{GenericNotValue, "a function with type parameters used as a value without type arguments", `
A function that is declared with type parameters stands for one function for each list
of type arguments: Map[int, string] and Map[string, bool] are two functions, with two
types. A value is one of them, so the name alone is no value. Where the function is
called, cb can work the type arguments out from the arguments of the call. Where a
function type is expected of it, cb works them out from that type: Map(xs, Text) passes
the Text that takes what xs holds, and var pick func(int, int) int = Max stores the Max
of int. The same holds for an assignment, a result, a field or an element of a
literal, and what append adds. Where no type is expected, or where the type does not
say every type argument, the list is written.

Example of the mistake:

    func Max[T int | float64](a, b T) T {
        if a > b {
            return a
        }
        return b
    }

    func main() {
        pick := Max
        println(pick(1, 2))
    }

Say which function is meant:

    pick := Max[int]

Where a function type is expected, the same name needs no list when the type says it:

    func fold(xs []int, f func(int, int) int) int { ... }

    fold(xs, Max)

    var pick func(int, int) int = Max

A parameter says too little when its own type is still open, as in Look(Max) for
func Look[T any](x T), or when a type parameter of the function that is passed
appears in none of its parameters and in no result. The message then says which type
argument is missing, and the list is written: Look(Max[int]).

A method with type parameters of its own is no value without them either. With
func (c Counter) Scale[N int | float64](by N) N, the value c.Scale names one method
for each N, and c.Scale[int] names one of them.
`},
	{TypeTooDeep, "a type argument that grows without end", `
cb makes one function for each list of type arguments that the program uses. A function
with type parameters that calls itself with a larger type each time asks for a new
function at every step: for a slice of T, then a slice of slices of T, and so on without
end. cb stops when a type argument is more than 64 types deep, or made of more than 10000
types, and shows the first steps.

Example of the mistake:

    func Nest[T any](depth int, x sink T) int {
        if depth == 0 {
            return 0
        }
        return 1 + Nest[[]T](depth-1, []T{x})
    }

    func main() {
        println(Nest[int](3, 1))
    }

The call would stop when it runs, since depth counts down; which functions a program
needs is decided when it is compiled, and there the chain has no end. Call the function
with a type argument that stays what it is, and keep what grows in a value:

    func Nest[T any](depth int, xs sink []T) int {
        if depth == 0 {
            return len(xs)
        }
        return 1 + Nest[T](depth-1, xs)
    }

A type can ask for instances of itself without end in the same way:

    type Grow[T any] struct {
        next *Grow[[]T]?
    }

A Grow[int] holds a pointer to a Grow[[]int], which holds one to a Grow[[][]int], and
each of them is a type of its own that cb would have to lay out. No limit is needed to see
this: the declaration names an instance of itself whose type argument holds its own type
parameter and more. So it is refused where it is declared, whether the program uses it or
not. The way back may lead through other declarations, and through several type parameters:

    type Page[T any] struct {
        link *Link[T, []T]?
    }

    type Link[From, To any] struct {
        to *Page[To]?
    }

A Page[T] leads to a Page[[]T] here. The message stands at the name of a declaration that
makes a type argument larger, and points at each instance on the way back. Hold an
instance whose type argument does not grow, as in *Grow[T]? and *Link[T, T]?. A type
argument that grows on a way that does not lead back is no mistake.

A type argument that has an end may be too large all the same: the limits of 64 types deep
and of 10000 types hold for it too. Eight declarations that each hold an instance of the
next with a type argument four times as large as their own pass the second limit. An alias
is replaced by the type it stands for, so a chain of aliases can double in the same way:
with type A = func(int, int), type B = func(A, A) and so on, each stands for twice as much
as the one before it. Declare a type of its own for a part of it, without the =: a declared
type counts as one.

A third limit counts instances: a declaration may lead to at most 4000 of one type with its
own type parameters in them. A type that holds an instance of itself with its type
parameters in other places comes back to where it began, and stays far below that limit as
a rule:

    type Turn[A, B, C any] struct {
        value A
        next  *Turn[B, C, A]?
    }

With seven type parameters and a second field that changes the places of two of them there
are 5040 instances, one for each order of seven types, and cb would have to lay out every
one of them. Hold an instance with the type parameters in their own order, as in
*Turn[A, B, C]?, which is the type itself. The types of a program may have at most 100000
instances without a type parameter in them, and 600000 in all.

The limit on size counts every type that a type argument is made of: the parts of a slice
or a map, the fields of a struct, and what the methods and members of an interface type
name. A method whose signature names a deeper instance than the type it belongs to, such as
Wrap() List[List[T]], passes the limit on a value that is itself at the limit: the message
then stands where the method is called, or where the instance is written when the value is
stored in an interface, which has all its methods. Use the method on a value whose type
is less deep.

Two kinds of method are made without being called by name: every method of a value that
is stored in an interface value, since a call through the interface may reach it, and the
cleanup method of every instance that the program makes a value of. A body of such a
method that makes a deeper instance of its own type asks for the same method again:

    func (l List[T]) Wrap() any {
        return List[List[T]]{}
    }

Storing a List[int] in an interface value asks for Wrap of List[int], whose body stores a
List[List[int]], which asks for Wrap of that, without end. The message stands where the
program asked for the first of them, and points at the body. Make no instance in such a
method whose type argument is the type of the receiver or holds it.
`},
	{TypeNotFormed, "type arguments that make a type the language does not have", `
A function with type parameters is checked once, as it is written, and a body that passes
is good for every type argument its constraints admit. One thing remains for each use: the
types that the type arguments make must be types of the language. A result type T ! E
needs a value and an error that can be told apart, and a value has a largest size. A
declaration that writes T ! error is fine; used with error for T it would need the type
error ! error, which nobody can write either.

Example of the mistake:

    type Failed struct{}

    func (f Failed) Error() string {
        return "failed"
    }

    func Try[T any](x sink T, ok bool) T ! error {
        if !ok {
            return Failed{}
        }
        return x
    }

    func main() {
        var cause error = Failed{}
        e := Try[error](cause, true) or { return }
        println(e.Error())
    }

The message points at the type arguments, and shows the place in the declaration where
the type is written. Use a type argument that the declaration can take: here a struct
that holds the error.

    type Cause struct {
        err error
    }

    c := Try[Cause](Cause{err: cause}, true) or { return }

The same holds for an instance of a type: what the type arguments make of its
declaration, and of every type that it holds, must be types of the language. It is
checked where the program writes the instance.

    type Reply[T any] struct {
        get func() T ! error
    }

    var r Reply[error]       // needs the type error ! error

A third type that only type arguments can make is a union that lists one member twice.
The members of a union are different types: the value says which of them it holds.

    type Vec[T any] []T

    type Either[A, B any] interface {
        Vec[A] | Vec[B]
    }

    var e Either[int, int]   // lists Vec[int] twice

Give the instance type arguments that make every member a type of its own.
`},
	{NotInferred, "a call that does not say what a type parameter is", `
A call of a function with type parameters may leave the type arguments out: cb works
them out from the arguments of the call. An argument says what the type parameters in
the type of its parameter stand for: with xs []T, a []string says that T is string. A
constraint that gives its types one structure says it too: with S ~[]E, a slice type for
S says what E is. A constant without a type comes last, and is the type it has by
itself: 1 is an int, 2.5 a float64.

Nothing else is looked at. A type parameter that is in the type of no parameter, or
whose argument says nothing (none, or a value whose type is built another way), stays
open, and the call is refused. What the value of the call is used for does not count:
var f float64 = Convert(3) does not say what Convert returns.

Example of the mistake:

    func Convert[To int | float64, From int | float64](x From) To {
        return To(x)
    }

    func main() {
        println(Convert(3))
    }

Write the type arguments that the call does not say, from the first one on; the rest
is still worked out:

    println(Convert[float64](3))

Inside a type, and between two types with names, types are compared as they are
written. A value of a type with a name of its own says nothing for a parameter of
another named type of the same form, and an unnamed type says nothing for a type with a
cleanup method:

    type Hook mutating func() int

    type G[T any] mutating func() T

    func call[T any](g inout G[T]) T { return g() }

    var h Hook = one
    call(&h)                 h is a Hook, and no G[T]

The type arguments in brackets would not change that: call[int](&h) lends a Hook where
a G[int] is asked for. Write the conversion, G[int](h), and lend a variable that holds
its value.

A function stands where one that asks its callers for more is asked for, one function
at a time and one optional deep, and it says what the type parameters are through that
step, also where one of the two function types has a name. Two types with names of
their own take no step and say nothing through it, and a type parameter of the function
that makes the call is compared as the type it is. A type with a cleanup method is told
apart from its unnamed form there as at the top: an optional of it says nothing for an
optional of that form, and the conversion is written. What holds functions keeps its
type, and says nothing through it:

    func aps[T any](fs []mutating func() T) int { return len(fs) }

    fs := []func() int{one}
    aps(fs)                  a []func() int is no []mutating func() T

For a parameter of an optional type, an optional says what it holds, and is not taken
as the value that the parameter's optional would hold. An optional two deep says the
type arguments through the step once it is converted:

    func app[T any](g sink ((mutating func() T)?)?) int { return 0 }

    var f (func() int)? = one
    app(f)                   f says func() int, which is no (mutating func() T)?
    app[int](f)              f is given as the value the parameter's optional holds

    var ff ((func() int)?)? = (func() int)?(one)
    app((mutating func() int)??(ff))

None of this holds for an inout parameter: & lends a place as the type it has, and a
place is wrapped by nothing. Where the place does not say the type arguments, a
conversion written under the & says them and lends the place itself, as under E0402, or
a variable is lent whose type is the parameter's, with a type in place of each type
parameter. A parameter of an interface type that is inout without var takes the type
arguments in brackets instead: a place is lent as an interface that its type implements.
`},
	{ReceiverTypeParams, "a receiver that does not name the type parameters of its type", `
A method of a type with type parameters is declared for every instance of the type at
once. Its receiver writes the type with a list in brackets, and the list names the type
parameters for the method: one name for each, in the order of the declaration.

    type List[T any] struct {
        items []T
    }

    func (l List[T]) Len() int {
        return len(l.items)
    }

The names are new names. They may differ from those of the declaration, and _ stands
for a type parameter that the method does not use. Since the list declares names, it
chooses no instance: there is no method for List[int] alone.

Example of the mistake:

    func (l List[int]) Sum() int {
        total := 0
        for _, x := range l.items {
            total += x
        }
        return total
    }

In Go this compiles, and int is then a new name for T inside Sum: the type int is
hidden, and total += x is refused with a message about T. In comeback a name in the
list that is a type in scope is an error where it is written. Name the type parameter,
and write what holds for one instance only as a function:

    func Sum(l List[int]) int {
        total := 0
        for _, x := range l.items {
            total += x
        }
        return total
    }

The same code is reported for a receiver that leaves the list out, func (l List) ...,
for one with too few or too many names, and for an entry that is no name, as in
List[[]T].
`},
	{DeclaredAsParam, "a type declared as its type parameter alone", `
A type with type parameters is declared as a type that may mention them: a struct with a
field of type T, a slice of T, a function that takes a T. It is not declared as the type
parameter itself and nothing more.

Example of the mistake:

    type Tagged[T any] T

    func (t Tagged[T]) Tag() string {
        return "tagged"
    }

What a declared type may do is checked where it is declared. An interface and a pointer
type have no methods of their own, for one: a method called on an interface value is the
method of the value it holds. Tagged[error] would be an interface with a method Tag of
its own, and Tagged[*int] a pointer with one, and the declaration cannot be checked for
either, since it is read once for every T. Go refuses the form for the same reason.

Give the type a shape of its own that holds the type parameter:

    type Tagged[T any] struct {
        value T
    }

An alias is not declared as its type parameter alone either: with type Id[T any] = T,
Id[int] would be a second way to write int, and nothing more. Write the type itself.
`},
	{ReturnNotLent, "a result with a from clause that is not lent from there", `
A function with a from clause lends its caller a place of the parameter that the clause
names. The place stays where it is: nothing is moved or copied, and the caller frees
nothing. So the function returns such a place, and nothing else:

    type Cache struct {
        entries []Entry
        spare   Entry
    }

    func (c Cache) At(i int) Entry from c {
        if i < len(c.entries) {
            return c.entries[i]     an element of a slice that c owns
        }
        return c.spare              a field of c
    }

Example of the mistake:

    func (c Cache) Named(name string) Entry from c {
        return Entry{name: name}
    }

The Entry is made in the function. The caller would take it for a part of the cache and
would not free it, and the function has returned, so nobody would. The same holds for a
local variable, for a place of another parameter and for a package variable: what the
clause does not name is not known to be there for as long as the caller uses the result.

To return values that the caller owns, declare the function without the clause:

    func Named(name string) Entry { return Entry{name: name} }

Where there are no elements to lend, []T{} is a window of nothing, which a function whose
result is a slice may return. Where there may be nothing to lend, declare the result as
an optional and return none. A function that can fail returns its error as every other
does:

    func (c Cache) Get(name string) Entry? from c {
        for _, e := range &c.entries {
            if e.name == name {
                return e
            }
        }
        return none
    }

Where the clause names a field, only what lies in that field is lent, and another field of
the same parameter is refused as another parameter is:

    func (c Cache) At(i int) Entry from c.entries {
        if i < len(c.entries) {
            return c.entries[i]
        }
        return c.spare              refused: from (c.entries, c.spare) names both
    }

A variable that is declared with a value of a copy type holds a copy, which is a place of
the function and not of the parameter. Bind it with & to return the place:

    e := &c.entries[i]
    return e

In a loop the & stands before what is ranged over, as in Get above.

Nothing says what a place belongs to that is reached through a raw pointer. A return inside
an unsafe block lends such a place, and the author answers for it that it is a part of what
the clause names:

    func splitAt(s inout []int, i int) ([]int, []int) from s {
        p := unsafe.SliceData(&s)
        n := len(s)
        if i < 0 || i > n {
            panic("the index is out of range")
        }
        unsafe { return unsafe.Slice(p, i), unsafe.Slice(unsafe.Add(p, i), n-i) }
    }

A function literal with the clause lends what it is passed. What it captured belongs to
the function around it, and whoever calls the literal knows nothing of that: give the
literal a parameter for it, and name the parameter in the clause.

A function value that is returned is made by the function, and borrows from the
parameter through what its literal captures. Each of these has to be borrowed from what
the clause names, or be owned by the literal. A literal that borrows from another
parameter as well is refused:

    func Both(l Leaf, other Leaf) iter.Seq[Row] from l {
        return func(yield func(Row) bool) {
            if yield(l.Row(0)) {
                yield(other.Row(0))         other is not in the clause
            }
        }
    }

Where the parameter is a view, the clause from l stands for what the view refers to, and
from &l for the view itself, which then has to stay where it is as well.

A result that is declared as a type parameter is the place that holds the whole value,
for every type that the parameter stands for. A window is a part of a slice, and no place
holds it, so it cannot be returned there. Declare the result as a slice, as in
[]T from xs: such a result is a window.

A field of a view that is declared with a type parameter is such a place too. For a
window that a variable of the function has it refers to the variable, which is gone when
the function returns; a field that is declared as []T refers to the elements.
`},
	{LentNotOpened, "a borrow that may be absent, used as a value", `
A function with a from clause whose result is an optional lends a place, or nothing. One
that can fail lends a place, or returns an error. What is lent stays where it is, and an
optional or a result that holds a borrow is no value of its own: it is not stored in a
variable, passed to a function or put in another value. It is unwrapped where the call is:

    type Entry struct {
        size int
        tags []string
    }

    func (c Cache) Get(name string) Entry? from c { ... }

    if e := c.Get("a") {                e is the entry, in the cache
        println(e.size)
    }
    e := c.Get("a") or { return }       from here on e is the entry, in the cache

Example of the mistake:

    found := c.Get("a")

An Entry holds a slice, so it is moved, not copied, and found could not have an entry of
its own without taking it out of the cache. For a type that is copied the same line is
right, and found is an optional that holds a copy.

The block of an or leaves, with return, break, continue or a call of panic, or it gives
another place, which is borrowed as the first one is. Where the type is moved it gives no
value of its own: such a value would have no owner beside a place that has one.

    e := c.Get("a") or { Entry{} }      refused: nothing owns this entry
    e := c.Get("a") or { empty }        from here on e is the entry in the cache, or empty

The place has to be there for as long as it is used, so it is no variable that the block
declares. To go on with a value that is made on the spot, test for the place:

    if e := c.Get("a") {
        show(e)
    } else {
        show(Entry{})
    }

To ask only whether it is there, compare the call with none:

    if c.Get("a") != none { ... }

To keep a value of your own, make one from what is lent:

    var kept Entry? = none
    if e := c.Get("a") {
        kept = clone(e)
    }
`},
	{ViewKept, "a view where it could outlive what it borrows from", `
A view is a value of a type that is declared as a view struct. It refers to values that
live elsewhere, and copies nothing:

    type Line view struct {
        Number int
        Text   []byte           lent: the line refers to bytes that something else owns
        words  sink []int       owned: a field that is marked sink belongs to the line
    }

What it borrows from has to be there for as long as the view is used, and must not change
in the meantime. The compiler follows both for a view that is held by a variable of a
function, a parameter, a result or another view, and for a slice, an array and an optional
of views that is held by one of these. It cannot follow a value that is kept anywhere else,
so a view is refused in a package variable, a field of an ordinary struct, a map, a pointer,
an interface value, an error, a raw pointer, a cell, a channel and a shared value.

Example of the mistake:

    type Log struct {
        last Line
    }

    var current Line

To keep the data beyond that, keep a value that owns it. By convention the method that
makes one is named Own:

    type OwnedLine struct {
        Number int
        Text   []byte
    }

    func (l Line) Own() OwnedLine {
        return OwnedLine{Number: l.Number, Text: clone(l.Text)}
    }

    type Log struct {
        last OwnedLine
    }

A struct that has a use for a view while a function runs, and is not kept, can be declared
as a view struct itself. It is then held to the same rules.
`},
	{ViewDeclared, "a view that is declared with what a view cannot have", `
A view struct refers to what other values own. It may be copied as often as the program
likes, and nothing is released when a copy ends:

    type Line view struct {
        Number int
        Text   []byte
    }

So its declaration cannot have what needs one owner:

    func (l inout Line) cleanup() { ... }     it would run once for every copy
    func (l sink Line) Close() { ... }        a method would be given nothing to keep
    nocopy                                    a field that says that a value exists once

Put these in the struct that owns the resource, and let the view borrow that struct.

A view may own a part of what it holds, by a field that is marked sink. Such a view is moved
and not copied, and the part is released when the view ends, as the type of the field has
it. So the view itself needs no cleanup method, and has none. Neither has a declared slice,
array or optional of views: the method would run where the value ends, and what its views
refer to may be gone by then. A function takes such a view over with a parameter that is
marked sink, and so does a method with its receiver:

    type Request view struct {
        Path    []byte             lent
        Headers sink []Header      owned
    }

    func (r sink Request) Done() { ... }

A field of a view has a name. An embedded field gives a struct the methods of its type,
also those that change the value, and a view only reads what it borrows:

    type Page view struct {
        Buffer              refused
        buf Buffer          the page refers to a buffer, and reads it as p.buf
    }
`},
	{FieldBorrows, "a value that no variable holds, for a field that borrows", `
A field of a view struct refers to a value where it is, unless the type of the field is
copied, as that of a number or a string is, or the field is marked sink. What the field is
given has to be there for as long as the view is used, so a variable holds it, or it is a
part of what one holds:

    type Line view struct {
        Number int
        Text   []byte
    }

    buf := []byte("one")
    l := Line{Number: 1, Text: buf}          l refers to the bytes that buf owns
    w := Line{Number: 1, Text: buf[1:]}      and w to some of them

Example of the mistake:

    l := Line{Number: 1, Text: []byte("one")}
    println(string(l.Text))

The slice has no owner that lasts: it is freed where the statement ends, and l would refer
to storage that is gone. Give the value a name first, as above, or let the view own it:

    type OwnLine view struct {
        Number int
        Text   sink []byte
    }

    l := OwnLine{Number: 1, Text: []byte("one")}    such a line is moved, not copied

A view that is written as an argument is made for one call, by itself or in a slice or an
array that is written there. It may refer to such a value, which is freed after the call:

    show(Line{Number: 1, Text: []byte("one")})
    n := width([]Line{{Number: 1, Text: []byte("one")}, l})

The same holds for a value that has to be made of another one. A field that is declared as
an interface borrows an interface value, and one that is declared as an optional borrows
an optional, so a variable of that type holds it:

    var out io.Writer = file
    v := Report{to: out}

An empty slice or map is accepted as it is written, []byte{}: there is nothing in it that
could be gone.
`},
	{ViewSource, "a view that is returned with nothing to say what it borrows from", `
A view that a function returns refers to something that the caller has, since what belongs
to the function is gone when it returns. The caller must know what, to keep that in place
for as long as it uses the view. Where one parameter alone could be meant, nothing has to be
written:

    func first(buf []byte) Line { ... }            the line refers to buf
    func (r inout Reader) Next() Line? { ... }     and here to what r has

A parameter counts when it is lent, in the default mode or as inout, and is a view or of a
type that is not copied. A function does not count: it is lent to be called. A parameter
that is a view, or a slice of views, counts with sink as well: the function is given the
view, and what it refers to stays with the caller. The receiver counts as a parameter. One
whose type is copied, as an array is, does not count, and the clause can name it:

    func (b Buffer) Line() Line from b { ... }     Buffer holds a [64]byte

The value that a method of an interface is called on counts too, and is named receiver:

    type Lines interface {
        Line(i int) Line                           refers to the value that has it
        After(prefix []byte) Line from receiver
    }

Example of the mistake:

    func longer(a []byte, b []byte) Line { ... }

The line could refer to a or to b. The clause at the end of the signature names one, and
the function returns a view of that one alone:

    func after(buf []byte, prefix []byte) Line from buf { ... }

Where the view may refer to either, the clause names both. The caller then keeps both in
use for as long as it uses the view:

    func longer(a []byte, b []byte) Line from (a, b) { ... }

Where nothing is lent to the function there is nothing that a view could refer to: take the
value as a parameter, in the default mode and not with sink, or return a value that owns
its data.

A result that is a slice of views is a slice of its own, which the caller comes to own, and
the clause says what its views refer to. With & the clause lends the slice itself:

    func odd(rows []Row) []Row from rows { ... }       new rows, over the same bytes
    func half(rows []Row) []Row from &rows { ... }     a window of rows

Behind several results the clause is about every one that is no copy: beside the view, a
slice is then lent as well, and is not the caller's to keep. A clause may stand behind each
result instead. One that has none is then a value that the caller comes to own, and a view
always says what it borrows from:

    func search(buf []byte, word []byte) (Line from buf, []int) { ... }
`},
	{ViewGiven, "a view that is given a borrow that its owner does not know of", `
A view may be given another value to refer to where a variable holds it:

    type Lexer view struct {
        rest []byte
    }

    l := Lexer{rest: buf}
    l.rest = other               from here on l borrows from other too

The compiler then knows that l refers to other as well, and keeps both in place while l is
used. Through a parameter, or through another borrow of the view, it can know no such thing:

    func (l inout Lexer) restart(buf []byte) {
        l.rest = buf             refused
    }

The caller holds the view, and nothing in the signature of restart says that the view goes
on to refer to buf. It could free buf after the call, and use the view.

A field that is marked sink takes its value over and refers to nothing, so it may be given
one wherever the view may be changed.

What the view borrows already may be stored in it, and so a method can move on in its
input:

    func (l inout Lexer) skip(n int) {
        l.rest = l.rest[n:]      a part of what l refers to
    }

To give the view something else, return that, and let the caller store it where a variable
holds the view:

    l = Lexer{rest: buf}

The same holds for a borrow of a view that the function has itself: after e := &l, write
l.rest = other and not e.rest = other.

A function literal that changes a view of the function around it is held to the same
rule, since that function is not told what the literal stores. What the literal is
given is lent to it for one call, and is not kept in such a view:

    last := Lexer{rest: buf}
    each(files, func(l Lexer) { last = l })          refused

The body of a loop over a function may give such a view another value, as the body of every
loop may. An item that the loop lends to its body is gone when the turn ends, so a view that
lasts longer is not given it (E0813): keep what tells the item, such as its number, or a
value that owns its data.

Such a body may move a borrow on from one view to another. In the next turn it does not know
which view that is, and has no name for what the view borrows. What it takes from there is
used in the turn, or given back to the same view, and is not kept past the turn:

    cur := &lexers[0]
    for i := range steps {
        last = cur                 refused
        cur.rest = cur.rest[1:]    a part of what that view refers to
        cur = &lexers[i]
    }

Behind the loop cur is known again, so last = cur may stand there. In a body that writes
nothing through cur, last = lexers[i] takes the view from the variable that holds it.
`},
	{ViewOfItself, "a view that refers to its own storage", `
A view may have storage of its own, as an array in a field is, or what a field that is
marked sink holds. A field that borrows cannot refer to it:

    type Scanner view struct {
        input []byte
        saved [16]byte
        token []byte
    }

    func (s inout Scanner) keep(n int) {
        s.token = s.saved[:n]    refused
    }

A view is a value like any other: it is assigned, passed and returned, and saved goes along.
The token of the copy would refer to the storage of the first scanner, which may be gone.

Keep the position instead, and take the part where it is used:

    type Scanner view struct {
        input []byte
        saved [16]byte
        size  int
    }

    func (s Scanner) token() []byte from &s {
        return s.saved[:s.size]
    }

The clause from &s lends the scanner itself, and not only what it refers to: the caller
keeps it where it is for as long as it uses the token.
`},
	{SharedWritten, "a write to what several owners share", `
A shared T is one of the owners of a value on the heap. It is copied, each copy is one more
owner, and the value is freed with the last of them. Every owner may read the value at any
time, so nothing changes it as long as there is one.

Example of the mistake:

    type Config struct {
        Name  string
        ports []int
    }

    func main() {
        cfg := shared(Config{Name: "a", ports: []int{80}})
        other := cfg
        cfg.ports[0] = 81        refused: other reads it too
        println(other.ports[0])
    }

The same holds for everything that is reached through the value: a field, an element, an
entry of a map, what a pointer in it owns. None of it is assigned, lent with &, moved out,
or changed by a method, and a mutating func that is kept there is not called.

To change a value, change it before it is shared, or change a copy and share that:

    mine := clone(*cfg)
    mine.ports[0] = 81
    cfg = shared(mine)

The variable cfg is then the owner of another value, and other still reads the first one.

Where every change makes a new value in this way, the owners that kept the old one go on
reading what they had. A value that several owners change in place needs a lock around it,
which this version of cb does not have yet.
`},
	{NoLogInGraph, "a cursor of a graph that has no Log for it", `
An arena.Cursor[G, T] is a place in a graph: a struct of the type G that has the Logs of
its values as fields. A link that is read through it, as a field of the type arena.Ref[U]
is, is followed in the one field of G that is an arena.Log[U]. A list of links, a field of
the type arena.Span[arena.Ref[U]], needs the Log that the links lie in as well, an
arena.Log[arena.Ref[U]].

Example of the mistake:

    type File struct {
        nodes arena.Log[Node]
    }

    type Node struct {
        name   string
        symbol arena.Ref[Symbol]
    }

    func show(n arena.Cursor[File, Node]) {
        println(n.symbol.name)   no field of File has a Symbol
    }

Add the Log to the graph, or read the Ref itself and ask the Log that it is of:

    println(symbols.Get((*n).symbol).name)

where symbols is that Log.

The mistake is also told of a graph that has two Logs of one type, since a Ref does not
say which of them it is of: a type of its own for the values of one of them, as in type
Comment Node, tells the two apart, and lists of links all lie in one Log. No cursor is made
in a graph whose type is a type parameter, since its fields are not known. And where the
field of the Log is not exported, a cursor is made by the package of the graph only, which
exports a function that returns one where others are to have it.
`},
	{GoLends, "a goroutine is given something that is only lent", `
A go statement starts a goroutine and does not wait for it: the function goes on, and may
return while the goroutine still runs. So the goroutine owns what its call uses. A value of
a copied type is copied for it, any other is moved, and nothing is lent.

Examples of the mistake:

    func fill(buf inout []int) { buf[0] = 1 }

    func main() {
        buf := []int{0}
        go fill(&buf)            fill would write a variable of main
    }

    type Row view struct { cells []int }

    func show(r Row) { println(len(r.cells)) }

    func start(r Row) {
        go show(r)               r refers to values that live elsewhere
    }

Start a function literal that takes over what the call needs, and lend it there:

    go func() { fill(&buf) }()

The literal has buf from here on. It can call as many functions as it likes with parts of
buf, in any mode, since all of them return before the goroutine ends. In the same way the
literal makes a view of what it owns:

    go func() { show(rowOf(cells)) }()

What the function needs as well is copied first, with clone, or shared: shared(cells) is a
value that both read, and that is freed when the last of them is done with it.

Where a value is needed, go load(url) is a channel on which the result comes. What the
goroutine owned is gone by then, so a result that borrows from it cannot come, nor one that
is lent. Have the goroutine return a value that owns what it holds:

    r := go func() []int { return clone(largest(rows)) }()
`},
	{ChannelDirection, "a channel is used in the direction that its type leaves out", `
The type of a channel says what may be done with it. A chan T sends and receives, a
chan<- T only sends, and a <-chan T only receives. A function that takes one of the last two
promises its callers to do no more than that.

Example of the mistake:

    func produce(out chan<- int) {
        out <- 1
        println(<-out or { 0 })  nothing is received from a chan<- int
    }

A chan T is given for either of the other two, and neither of them for a chan T. Closing a
channel belongs to those who send on it, so a <-chan T is not closed.

Declare the parameter with the direction that it needs, or as a chan T, which has both.
`},
	{SelectLoses, "a case would take out a value that another case leaves unsent", `
A select works out what every one of its cases needs before it waits: the channels, and the
values to send. Then one case is taken. A variable that a case sends is given away only
where that case is taken, and holds its value with every other one. What is taken out of a
place on the way, or received there, has no such place to stay in.

Example of the mistake:

    select {
    case out <- pop(&queue) or { return }:   the job is off the queue, sent or not
        println("sent")
    case <-stop:
        println(len(queue))
    }

Take it out before the select, and send the variable:

    next := pop(&queue)
    select {
    case out <- next:
        println("sent")
    case <-stop:
        println(len(queue))
    }

The variable next is an optional here. Where it is none its case is left out, and where the
case is taken the value goes and leaves none in it.

A variable may also be sent as a value of another type, as a Failure is on a chan error. The
error is made of it before the choice, and the variable has its value again where another
case is taken. That asks for three things. The type that it had can be found again in what
is made of it, which is not so for an interface value or a type parameter that becomes
another interface value. One case alone sends the variable, though another one may send
another field of it. And no borrow of the variable from before the select is used after it,
since the value was away for a while: borrow it again in the body of a case. For the first
two, the value of the other type is made before the select:

    var next error = e
    select {
    case errs <- next:
    case more <- next:
    }
`},
	{SelectBreak, "a break without a label leaves only the select", `
A break without a label leaves the innermost for, switch or select around it, as in Go. In
the operation of a case, where a receive finds its channel closed, it leaves the select, and
a loop around that goes on. A closed channel is always ready, so the loop would go round
without end.

Example of the mistake:

    for {
        select {
        case job := <-jobs or break:   the loop goes on once jobs is closed
            run(job)
        case <-tick:
            println("still here")
        }
    }

Give the loop a label, and name that:

    loop: for {
        select {
        case job := <-jobs or { break loop }:
            run(job)
        case <-tick:
            println("still here")
        }
    }

To go on without the case, hold the channel in an optional variable and set that to none: a
case whose channel is absent is never taken.
`},
	{SelectCase, "a case of a select neither sends nor receives", `
A select waits until one of its cases can send or receive, and runs that one. So each case
is one send or one receive, whose value may be named, stored or handled where the channel is
closed:

    case out <- v:
    case <-stop:
    case v := <-in:
    case v = <-in:
    case v := <-in or { return }:

Example of the mistake:

    select {
    case len(queue) > 0:   this is a condition, and nothing waits for one
        run(queue)
    case v := 2 * (<-in or { 0 }):   the receive is only a part of the value
        println(v)
    }

A condition is asked with an if before the select, or by a channel that may be absent: a
case whose channel is none is never taken. What is done with a value that was received is
written in the statements of the case.
`},
	{OfOneGoroutine, "a value that one goroutine at a time may reach is given to several", `
A type that writes through an unsafe.Cell from a method that only reads its receiver is safe
to use from several goroutines at once, or it holds the marker unsafe.NoShare. The marker is
a field that takes no space:

    type Count struct {
        n unsafe.Cell[int]
        _ unsafe.NoShare
    }

    func (c Count) Add() {
        unsafe { *unsafe.CellData(&c.n) += 1 }
    }

Add takes no lock, so two goroutines that count at once would lose what one of them wrote. A
value of such a type is given to a goroutine, sent over a channel, and returned. It is not
given to what several goroutines may reach at once.

Example of the mistake:

    func main() {
        c := shared(Count{})
        go c.Add()
        c.Add()
    }

A package variable and an interface value do not hold such a value either, and a type
parameter stands for its type only where the constraint is unshared. So code that is written
for every type may share a value, and need not ask.

Let a lock hold the value. It lends it to one goroutine at a time, and can be shared:

    c := shared(sync.NewMutex(Count{}))
    c.Lock(func(n inout Count) { n.Add() })

A cell hides what it holds: who writes a type with an unsafe.Cell[T] sees to it that one
goroutine at a time reaches the T, and may then declare the type parameter as T unshared.
That is what sync.Mutex does.
`},
	{LinkerWarns, "the linker warns of a function of C", `
This is a warning: the program was built, and it can be run.

A C library can give a function some words that the linker repeats to everyone who calls
it. The one of Linux does for functions that cannot be called safely, that are gone from
the standards, or that always fail on this system.

Example:

    extern func tmpnam(name unsafe.Ptr[c.char]) unsafe.Ptr[c.char]

The linker says that the use of tmpnam is dangerous: another program can create the file
between the moment in which its name is made and the one in which it is opened. It names
mkstemp, which makes the name and the file at once.

The compiler knows nothing of the function but its declaration, so it shows the words as
they are, at the declaration. A program that needs the function all the same is right to
keep it.

A warning of the linker that is about no function of the program is not shown.
`},
	{StrayAddress, "an address is kept longer than what it leads to", `
This is a warning: the program was built, and it can be run.

A value that no variable holds is gone when its statement ends. An address that was taken
from it is good for a call in the same statement, and leads nowhere afterwards:

    p := (c.NewText(name) or { return }).Ptr()
    unsafe {
        println(strlen(p))
    }

Here p leads to memory that was given back. The same address is right as an argument:

    unsafe {
        println(strlen((c.NewText(name) or { return }).Ptr()))
    }

Give the value a name, which holds it for as long as the address is used:

    text := c.NewText(name) or { return }
    p := text.Ptr()

What an if or a for finds in an optional or a result lives until its block is left, so an
address that is taken from it is good in the block.

The warning is given where an address is stored in a variable, a field or an element, sent
to a channel, returned, or given to a deferred call or a goroutine. The address is that of
the value or of a part of it, or one that the value holds and its cleanup method sees to.

It is no error, because a raw pointer is the business of the unsafe block that follows it.
What a function of C returns is not looked at: cb cannot tell what it leads to.
`},
	{EndlessRecursion, "a function calls itself on every way through it", `
This is a warning: the program was built, and it can be run.

A function that calls itself needs a way on which it does not, or no call of it ever
returns:

    func count(n int) int {
        return count(n-1) + 1
    }

Each call waits for the one that it makes. Without -O the program uses up its stack and
stops with a report. With -O the calls can become a loop, which runs for ever and reports
nothing.

Look for the case that needs no further call, ahead of the one that is made:

    func count(n int) int {
        if n == 0 {
            return 0
        }
        return count(n-1) + 1
    }

A method often calls itself where the method of a field was meant:

    func (e ReadError) Error() string {
        return "cannot read: " + e.Error()
    }

It is the field that has the other one:

    func (e ReadError) Error() string {
        return "cannot read: " + e.cause.Error()
    }

Where a function is meant to go on for ever, write a for loop, which needs no stack.

A deferred call counts where it runs, which is where the function returns or panics.

Nothing is said where the function returns, panics or stays in a loop on one way before it
calls itself, even if no program ever goes that way, nor where two functions call each
other without end. A program that is built without -O reports those when it is run.
`},
	{CountsKept, "cb kept counts that it could have left out", `
This is a warning: the program was built, and it does what it says. The mistake is in cb,
and nothing has to be changed in the program.

A string, a shared value and a channel are counted: a copy of one adds to its count, and the
end of a copy takes from it. Before cb generates code it leaves out the counts that nobody
can see, as in the call here, where the function only reads what it is given:

    func size(name string) int {
        return len(name)
    }

    n := size(user.name)

What cb makes of the program this way is checked again, as strictly as the program itself.
Where that check refuses it, cb goes on with the form from before, which had passed: all
counts are taken, and the program may be slower than it could be.

Please report it as a defect in cb, with the program and the message.
`},
	{NeverWritten, "a parameter is declared `inout` and never written", `
This is a hint: the program is correct, and nothing has to be changed. It is given by
cb check with the flag --hints, and by no build.

A parameter that is declared inout asks the caller for a place that can be written, and
the function has that place for itself until it returns. This one only reads it:

    func total(xs inout []int) int {
        sum := 0
        for _, x := range xs {
            sum += x
        }
        return sum
    }

    n := total(&prices)

Nothing else may use prices during the call, and a function to which a slice was lent for
reading cannot call total at all. Without a word a parameter is lent for reading, which any
number of functions may do at once:

    func total(xs []int) int {
        sum := 0
        for _, x := range xs {
            sum += x
        }
        return sum
    }

    n := total(prices)

The declaration and the calls in the package are changed by cb fix --hints.

A parameter counts as written where the function assigns it or a part of it, lends it for
writing, calls a method on it that may change it, or returns a place of it, also where that
is done through a borrow, by a deferred call or in a function literal.

Nothing is said about a function that another package can call, since its signature is a
promise that may ask for more on purpose: the flag --hints=all looks at those as well. Nor
is anything said where the change could make the program do something else, or where the
word is there for a reason:

    a function of a program that has an unsafe block or a function of C, where that is in a
    package of yours or in one that you import, and not in one that comes with cb
    a method with the name of one that an interface asks for
    a function that is used as a value
    one that a file for another target, a test, or a file that was not named names as well
    one that uses what a file for another target declares in a way of its own
    one that a function literal calls, in a program that asks for the types of functions
    one that does nothing yet
    a parameter of a large type that is copied, where inout saves the copy
    a parameter whose type has a sync.Mutex or an atomic value in it

Without inout a small value is copied for the call, before the arguments behind it are
computed. So of such a parameter nothing is said where a later argument runs something, or
where two arguments may panic.
`},
	{NeverReplaced, "a parameter is declared `inout var` where `inout` would do", `
This is a hint: the program is correct, and nothing has to be changed. It is given by
cb check with the flag --hints, and by no build.

A slice parameter that is declared inout var asks for the variable that owns the slice,
since the function may then grow it, cut it short or give it another value. This one does no
more than change its elements:

    func reset(xs inout var []int) {
        for i := range xs {
            xs[i] = 0
        }
    }

For that inout is enough:

    func reset(xs inout []int) {
        for i := range xs {
            xs[i] = 0
        }
    }

The function can be called for more then, with a part of a slice for one:

    reset(&scores[2:5])

The word is taken out by cb fix --hints, and the calls stay as they are. Of a function that
does not write the elements either W0310 is said in place of this. That page tells where no
hint is given.
`},
	{NeverMutates, "a type is declared `mutating func` and holds none that changes anything", `
This is a hint: the program is correct, and nothing has to be changed. It is given by
cb check with the flag --hints, and by no build.

A function of a type that is declared mutating func may change what it captured, so it can
be called only through a place that can be written. No function that is stored in this type
does that:

    type Rule mutating func(int) bool

    type Filter struct {
        rule Rule
    }

    func keep(f Filter, n int) bool {
        return f.rule(n)
    }

    f := Filter{rule: func(n int) bool { return n > 3 }}

The call in keep is refused, since f is lent for reading. With func in its place it is
accepted:

    type Rule func(int) bool

The word is taken out by cb fix --hints. A function that changes what it captured can no
longer be stored in the type then, and cb says so where one is.

Nothing is said where a file that is no part of the program, as a test or one for another
target, may store such a function, nor where another package can, unless --hints=all is
given. Nor is anything said in a package that has an unsafe block or a function of C, or in
a program that asks for the types of functions as it runs.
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
