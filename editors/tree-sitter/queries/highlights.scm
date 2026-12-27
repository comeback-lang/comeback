; The highlights of comeback.
;
; Where patterns capture the same node, the last one wins, as in tree-sitter's own
; highlighter and in Neovim: the patterns that say less come before the ones that say
; more. Every token is captured, and the corpus test in the comeback repository checks
; that each one gets the class the compiler gives it.
;
; Two groups have captures of their own, since they are what comeback adds to Go and
; what its safety rests on. Each falls back to a standard capture in a theme that does
; not know it:
;
;   ownership            @keyword.modifier.ownership, @operator.borrow,
;                        @function.builtin.ownership
;   absence and errors   @keyword.exception.absence, @operator.optional,
;                        @operator.result
;
; The words of comeback for C, extern and blocking, are captured as @keyword.modifier,
; and so is unsafe where it is a keyword: before a block and before the func of a
; declaration. A directive, a line comment that starts with //cb:, is captured as
; @comment.directive, which falls back to @comment.

; ---- Names

(identifier) @variable

(type_identifier) @type

(field_identifier) @property

(package_identifier) @module

(label_name) @label

(parameter_declaration
  name: (identifier) @variable.parameter)

(variadic_parameter_declaration
  name: (identifier) @variable.parameter)

(receiver
  name: (identifier) @variable.parameter)

(const_spec
  name: (identifier) @constant)

(enum_member
  name: (identifier) @constant)

((identifier) @boolean
  (#any-of? @boolean "true" "false"))

((identifier) @constant.builtin
  (#eq? @constant.builtin "none"))

((type_identifier) @type.builtin
  (#any-of? @type.builtin
    "any" "bool" "byte" "cloneable" "comparable" "copyable" "error" "float32" "float64"
    "int" "int8" "int16" "int32" "int64" "nocopy" "returnable" "rune" "string" "uint" "uint8"
    "uint16" "uint32" "uint64" "uintptr" "unshared"))

; A list of type arguments in an expression is read as names, as the compiler reads it;
; the names stand for types.
(instance_expression
  type_arguments: (type_arguments
    (identifier) @type))

((instance_expression
  type_arguments: (type_arguments
    (identifier) @type.builtin))
  (#any-of? @type.builtin
    "any" "bool" "byte" "cloneable" "comparable" "copyable" "error" "float32" "float64"
    "int" "int8" "int16" "int32" "int64" "nocopy" "returnable" "rune" "string" "uint" "uint8"
    "uint16" "uint32" "uint64" "uintptr" "unshared"))

; ---- Functions

(function_declaration
  name: (identifier) @function)

(extern_declaration
  name: (identifier) @function)

(method_declaration
  name: (field_identifier) @function.method)

(method_elem
  name: (field_identifier) @function.method)

(call_expression
  function: (identifier) @function.call)

(call_expression
  function: (selector_expression
    field: (field_identifier) @function.method.call))

; A function called with its type arguments, as in Map[int, string](xs, f).
(call_expression
  function: (instance_expression
    operand: (identifier) @function.call))

(call_expression
  function: (instance_expression
    operand: (selector_expression
      field: (field_identifier) @function.method.call)))

((call_expression
  function: (identifier) @function.builtin)
  (#any-of? @function.builtin
    "append" "cap" "clear" "copy" "delete" "len" "make" "max" "min" "new" "panic"
    "pop" "print" "println" "recover" "replace" "same" "swap" "take"))

((call_expression
  function: (identifier) @function.builtin.ownership)
  (#eq? @function.builtin.ownership "clone"))

; A conversion to a named type reads as a call.
((call_expression
  function: (identifier) @type.builtin)
  (#any-of? @type.builtin
    "bool" "byte" "float32" "float64" "int" "int8" "int16" "int32" "int64" "rune"
    "string" "uint" "uint8" "uint16" "uint32" "uint64" "uintptr"))

; ---- Keywords

; Ownership: the modes of a parameter or a receiver, the marks of a function type (one that
; may change what it captured, one that is called at most once), a shared type, a view
; struct and the from clause.
[
  "inout"
  "sink"
  "mutating"
  "once"
  "shared"
  "view"
  "from"
] @keyword.modifier.ownership

; The words of comeback for C, and unsafe where it is a keyword: before a block and
; before the func of a declaration. Where unsafe is a name, as in unsafe.Pointer, it is
; an identifier and is captured as one.
[
  "extern"
  "blocking"
  "unsafe"
] @keyword.modifier

; Absence and errors: "or" handles a value that is absent or an error.
"or" @keyword.exception.absence

"func" @keyword.function

"return" @keyword.return

[
  "if"
  "else"
  "switch"
  "select"
  "case"
  "default"
] @keyword.conditional

"for" @keyword.repeat

"go" @keyword.coroutine

[
  "import"
  "package"
] @keyword.import

[
  "type"
  "struct"
  "interface"
  "enum"
  "map"
  "chan"
] @keyword.type

[
  "break"
  "const"
  "continue"
  "defer"
  "goto"
  "range"
  "var"
] @keyword

; The statement is the one word.
(fallthrough_statement) @keyword

; ---- Operators

; A prefix "&" borrows; the binary "&" is a bitwise and.
(unary_expression
  operator: "&" @operator.borrow)

(type_switch_guard
  borrow: "&" @operator.borrow)

(_
  from: "&" @operator.borrow)

(binary_expression
  operator: "&" @operator)

; The "!" of a result type; the prefix "!" is a logical not.
(result_type
  "!" @operator.result)

(function_declaration
  "!" @operator.result)

(method_declaration
  "!" @operator.result)

(extern_declaration
  "!" @operator.result)

(func_literal
  "!" @operator.result)

(function_type
  "!" @operator.result)

(method_elem
  "!" @operator.result)

(unary_expression
  operator: "!" @operator)

; The "?" of an optional type.
(optional_type
  "?" @operator.optional)

[
  "+"
  "-"
  "*"
  "/"
  "%"
  "|"
  "^"
  "<<"
  ">>"
  "&^"
  "&&"
  "||"
  "=="
  "!="
  "<"
  "<="
  ">"
  ">="
  "="
  ":="
  "+="
  "-="
  "*="
  "/="
  "%="
  "&="
  "|="
  "^="
  "<<="
  ">>="
  "&^="
  "++"
  "--"
  "..."
  "<-"
  "~"
] @operator

; ---- Punctuation

[
  "("
  ")"
  "["
  "]"
  "{"
  "}"
] @punctuation.bracket

[
  ","
  ";"
  "."
  ":"
] @punctuation.delimiter

; The statement is the one semicolon.
(empty_statement) @punctuation.delimiter

; ---- Literals

(interpreted_string_literal) @string

(raw_string_literal) @string.raw

(escape_sequence) @string.escape

(rune_literal) @character

(int_literal) @number

(float_literal) @number.float

(imaginary_literal) @number.imaginary

; ---- Comments

(comment) @comment

; A directive, a word to the compiler about the declaration below it, as //cb:nopreempt,
; or about the whole file, as //cb:build.
((comment) @comment.directive
  (#match? @comment.directive "^//cb:"))
