/**
 * @file The tree-sitter grammar of comeback.
 * @license BSD-3-Clause
 */

// This grammar is written from doc/spec/grammar.ebnf in the comeback repository, which
// is the reference for every comeback compiler. The production of grammar.ebnf that a
// rule stands for is named in the comment above it. Where the two differ, grammar.ebnf
// is right, and the corpus tests in the comeback repository say so: every program the
// compiler accepts must be read here without an error, and every token must be given
// the class the compiler gives it.
//
// Semicolons. comeback inserts a semicolon at the end of a line as Go does: after an
// identifier, a literal, one of the keywords break, continue, fallthrough and return,
// or one of the tokens ++ -- ) ] } ?. Here a newline is a token wherever a statement
// or a declaration may end, and white space everywhere else, which comes to the same
// for a correct program without a scanner written in C.
//
// Contextual keywords. inout, sink and or are keywords only where a production names
// them. tree-sitter reads a word as a keyword wherever the keyword may stand, so the
// few places where the same word may also be a name say so (see modeWord). unsafe is a
// keyword in two places only, before the block of an UnsafeStmt and before the func of
// a declaration, and the name of a package nearly everywhere else, so every place
// where a name may stand reads the word as one (see name). mutating and once are keywords
// only before the func of a function type and are read as names in the same way. shared
// is a keyword only where a type is expected and another type follows it.
//
// Forms the compiler does not compile yet. grammar.ebnf lists only what this version of
// the compiler reads; it reports the other forms of the language as valid comeback that
// it does not compile yet (E0199). They are read here too, so that a file that holds
// one is colored as the language has it: goto and struct tags, which the specification
// keeps as Go has them. The comment above each such rule says which.

/* eslint-disable arrow-parens, camelcase, max-len */

const PREC = {
  primary: 7,
  unary: 6,
  multiply: 5,
  add: 4,
  compare: 3,
  and: 2,
  or: 1,
  composite_literal: -1,
};

const unaryOperators = ['+', '-', '!', '^', '&', '*'];
const multiplyOperators = ['*', '/', '%', '<<', '>>', '&', '&^'];
const addOperators = ['+', '-', '|', '^'];
const compareOperators = ['==', '!=', '<', '<=', '>', '>='];
const assignOperators = ['=', '+=', '-=', '|=', '^=', '*=', '/=', '%=', '<<=', '>>=', '&=', '&^='];

// The lexical productions of grammar.ebnf, as regular expressions.
const decimalDigits = /[0-9](_?[0-9])*/.source;
const hexDigits = /[0-9a-fA-F](_?[0-9a-fA-F])*/.source;
const decimalLiteral = `(0|[1-9](_?${decimalDigits})?)`;
const binaryLiteral = /0[bB]_?[01](_?[01])*/.source;
const octalLiteral = /0[oO]?_?[0-7](_?[0-7])*/.source;
const hexLiteral = `0[xX]_?${hexDigits}`;
const intLiteral = `(${binaryLiteral}|${hexLiteral}|${octalLiteral}|${decimalLiteral})`;
const decimalExponent = `[eE][+-]?${decimalDigits}`;
const decimalFloat = `(${decimalDigits}\\.(${decimalDigits})?(${decimalExponent})?|${decimalDigits}${decimalExponent}|\\.${decimalDigits}(${decimalExponent})?)`;
const hexMantissa = `(_?${hexDigits}\\.(${hexDigits})?|_?${hexDigits}|\\.${hexDigits})`;
const hexFloat = `0[xX]${hexMantissa}[pP][+-]?${decimalDigits}`;
const floatLiteral = `(${hexFloat}|${decimalFloat})`;

// A newline or a semicolon ends a statement, a declaration, or an element of a group.
// So does a general comment that spans lines, which acts like a newline, as in Go.
const terminator = $ => choice('\n', ';', alias($._comment_with_newline, $.comment));

module.exports = grammar({
  name: 'comeback',

  extras: $ => [$.comment, /\s/, '﻿'],

  word: $ => $.identifier,

  supertypes: $ => [$._expression, $._type, $._statement, $._simple_statement],

  inline: $ => [$._type_name, $._top_level_declaration, $._string_literal, $._interface_element],

  conflicts: $ => [
    // A name followed by "!" is a type, as in (int ! ParseError); the reading as a name
    // followed by a result type that has no value loses by its dynamic precedence.
    [$.receiver, $._type_identifier],
    [$.parameter_declaration, $._type_identifier],
    // An identifier in a parameter list is a name or a type until what follows it shows.
    [$.parameter_declaration, $.variadic_parameter_declaration, $._type_identifier],
    [$._named_result, $._type_identifier],
    [$._named_result, $.variadic_parameter_declaration, $._type_identifier],
    // shared is a name or the start of a shared type until what follows it shows: a type
    // named shared with its type arguments, a receiver, a parameter, a method, or an
    // operand, as that of the builtin that makes a shared value.
    [$.shared_type, $._type_identifier],
    [$.shared_type, $._type_identifier, $.receiver],
    [$.shared_type, $._type_identifier, $._primary_expression],
    [$.shared_type, $._type_identifier, $._shared_name],
    [$.shared_type, $._primary_expression],
    [$.shared_type, $._shared_name],
    [$.shared_type, $._field_identifier],
    [$.shared_type, $._plain_type],
    [$._shared_name, $._type_identifier],
    // In a parameter list, whether its parameters have names, and whether the list is that
    // of a function with a body, shows further on: the precedences of the lists decide.
    [$._named_parameters],
    [$._unnamed_parameters],
    [$._unnamed_results],
    [$._named_results],
    [$.parameter_list, $._typed_parameter_list],
    // (mutating func()) and (once func()) are parameters of a marked function type, or ones
    // named by the word, of a function type; the first reading wins by its dynamic
    // precedence.
    [$.function_type],
    // pkg.T is a selector or a qualified type until a "{" shows a composite literal.
    [$._primary_expression, $._package_identifier],
    // An identifier before "?" or "{" is a type, otherwise an operand.
    [$._primary_expression, $._type_identifier],
    // (int?) is an operand in parentheses or a type in parentheses.
    [$._plain_type, $._expression],
    // In a struct, List[int] embeds a type with its type arguments, and list [4]int is a
    // field of an array type: what follows the brackets shows which.
    [$._field_identifier, $._type_identifier],
    // In a view struct, sink[int] is a type with its type arguments, and sink [4]int is a
    // mode before an array type.
    [$._sink, $._sink_type],
  ],

  rules: {
    // SourceFile = PackageClause ";" { ImportDecl ";" } { TopLevelDecl ";" } .
    source_file: $ => seq(
      $.package_clause,
      repeat(seq(terminator($), $.import_declaration)),
      repeat(seq(terminator($), $._top_level_declaration)),
      optional(terminator($)),
    ),

    // PackageClause = "package" PackageName .
    package_clause: $ => seq('package', field('name', $._package_identifier)),

    // TopLevelDecl = Declaration | FunctionDecl | MethodDecl | ExternDecl .
    _top_level_declaration: $ => choice(
      $._declaration,
      $.function_declaration,
      $.method_declaration,
      $.extern_declaration,
    ),

    // ImportDecl = "import" ( ImportSpec | "(" { ImportSpec ";" } ")" ) .
    import_declaration: $ => seq('import', choice($.import_spec, $.import_spec_list)),
    import_spec_list: $ => group($, $.import_spec),

    // ImportSpec = [ PackageName ] ImportPath .
    // Go's dot import is read too, so that it is colored while the compiler explains
    // that comeback has none (E0907).
    import_spec: $ => seq(
      optional(field('name', choice($._package_identifier, '.'))),
      field('path', $._string_literal),
    ),

    // ---- Declarations

    // Declaration = ConstDecl | TypeDecl | VarDecl .
    _declaration: $ => choice($.const_declaration, $.type_declaration, $.var_declaration),

    // ConstDecl = "const" ( ConstSpec | "(" { ConstSpec ";" } ")" ) .
    const_declaration: $ => seq('const', choice($.const_spec, group($, $.const_spec))),

    // ConstSpec = IdentifierList [ [ Type ] "=" ExpressionList ] .
    // A type without a value is read too, so that it is colored while the compiler
    // explains that the value is missing (E0411).
    const_spec: $ => prec.left(seq(
      commaSep1(field('name', name($))),
      optional(choice(
        seq(optional(field('type', $._type)), '=', field('value', $.expression_list)),
        field('type', $._type),
      )),
    )),

    // TypeDecl = "type" ( TypeSpec | "(" { TypeSpec ";" } ")" ) .
    type_declaration: $ => seq('type', choice($.type_spec, $.type_alias, group($, choice($.type_spec, $.type_alias)))),

    // TypeSpec = identifier ( [ TypeParameters ] ( [ "=" ] Type | ViewType ) | EnumType ) .
    // A type named view or enum, as in Go code, is still a name: type T enum.
    type_spec: $ => seq(
      field('name', $._type_identifier),
      optional(field('type_parameters', $.type_parameter_list)),
      field('type', choice($._type, $.view_struct_type, $.enum_type, alias(choice('view', 'enum'), $.type_identifier))),
    ),
    type_alias: $ => seq(
      field('name', $._type_identifier),
      optional(field('type_parameters', $.type_parameter_list)),
      '=',
      field('type', $._type),
    ),

    // comeback's view struct, a struct that holds borrows:
    // ViewType  = "view" "struct" "{" { ViewField ";" } "}" .
    // ViewField = IdentifierList [ "sink" ] Type .
    view_struct_type: $ => seq('view', field('struct', alias($._view_struct, $.struct_type))),
    _view_struct: $ => seq('struct', alias($._view_fields, $.field_declaration_list)),
    _view_fields: $ => block($, alias($._view_field, $.field_declaration)),
    // An embedded field, which a view cannot have, is read too.
    _view_field: $ => choice(
      seq(
        commaSep1(field('name', $._field_identifier)),
        choice(
          seq(optional(field('mode', alias($._sink, $.mode))), field('type', $._type)),
          field('type', choice(alias('sink', $.type_identifier), alias($._sink_type, $.generic_type))),
        ),
      ),
      field('type', choice($._type_name, $.generic_type)),
    ),
    // A type named sink, as in Go code, is still a name: x sink, x sink[int].
    _sink: _ => 'sink',
    _sink_type: $ => prec.dynamic(1, seq(
      field('type', alias('sink', $.type_identifier)),
      field('type_arguments', $.type_arguments),
    )),

    // comeback's closed enum (specification, Enums), a type whose only values are the
    // members of its block:
    // EnumType = "enum" [ TypeName ] "{" { EnumMember ";" } "}" .
    // The type after "enum" is the integer type under the enum, int when left out.
    enum_type: $ => seq(
      'enum',
      optional(field('underlying', choice($._type_identifier, $.qualified_type))),
      field('members', $.enum_member_list),
    ),
    enum_member_list: $ => block($, $.enum_member),

    // EnumMember = IdentifierList [ [ Type ] "=" ExpressionList ] .
    // A member is written as a line of a const block is. A type in a member is read
    // too, so that it is colored while the compiler explains that the members have the
    // type of the enum (E1206).
    enum_member: $ => prec.left(seq(
      commaSep1(field('name', name($))),
      optional(choice(
        seq(optional(field('type', $._type)), '=', field('value', $.expression_list)),
        field('type', $._type),
      )),
    )),

    // TypeParameters = "[" TypeParamDecl { "," TypeParamDecl } [ "," ] "]" .
    type_parameter_list: $ => seq(
      '[',
      commaSep1($.type_parameter_declaration),
      optional(','),
      ']',
    ),

    // TypeParamDecl = IdentifierList TypeUnion .
    type_parameter_declaration: $ => seq(
      commaSep1(field('name', $._type_identifier)),
      field('constraint', alias($.type_elem, $.type_constraint)),
    ),

    // VarDecl = "var" ( VarSpec | "(" { VarSpec ";" } ")" ) .
    var_declaration: $ => seq('var', choice($.var_spec, group($, $.var_spec))),

    // VarSpec = IdentifierList ( Type [ "=" ExpressionList ] | "=" ExpressionList ) .
    var_spec: $ => seq(
      commaSep1(field('name', name($))),
      choice(
        seq(field('type', $._type), optional(seq('=', field('value', $.expression_list)))),
        seq('=', field('value', $.expression_list)),
      ),
    ),

    // ExpressionList = Expression { "," Expression } .
    expression_list: $ => commaSep1($._expression),

    // ---- Functions and methods

    // FunctionDecl = [ "unsafe" ] "func" identifier [ TypeParameters ] Signature Block .
    function_declaration: $ => seq(
      optional('unsafe'),
      'func',
      field('name', name($)),
      optional(field('type_parameters', $.type_parameter_list)),
      ...signature($),
      field('body', $.block),
    ),

    // MethodDecl = [ "unsafe" ] "func" Receiver identifier [ TypeParameters ] Signature Block .
    method_declaration: $ => seq(
      optional('unsafe'),
      'func',
      field('receiver', $.receiver),
      field('name', $._field_identifier),
      optional(field('type_parameters', $.type_parameter_list)),
      ...signature($),
      field('body', $.block),
    ),

    // ExternDecl = "extern" [ "blocking" ] "func" identifier Signature [ Block ] .
    // A function of C, or with a body one that C calls: it has no receiver. One of C that is
    // declared blocking may wait, and another thread runs the other goroutines meanwhile.
    extern_declaration: $ => seq(
      'extern',
      optional('blocking'),
      'func',
      field('name', name($)),
      ...signature($),
      optional(field('body', $.block)),
    ),

    // Receiver = "(" [ identifier [ Mode ] ] Type ")" .
    receiver: $ => seq(
      '(',
      optional(seq(field('name', name($)), optional(field('mode', $.mode)))),
      field('type', $._type),
      ')',
    ),

    // Mode = "inout" [ "var" ] | "sink" .
    mode: _ => choice(seq('inout', optional('var')), 'sink'),

    // Parameters = "(" [ ParameterList [ "," "..." ] [ "," ] ] ")" .
    // ParameterList = ParameterDecl { "," ParameterDecl } .
    // Each parameter of a list has a name, or none has.
    //
    // (shared Config) is a parameter named shared, or one without a name of a shared type.
    // The compiler reads a name in a function with a body, unless the name would stand
    // there twice, and a type in the type of a function, in the method of an interface and
    // in a list of results. The dynamic precedences say so: a list without names costs 6 in
    // the first, and one with names 6 in the others, while each name shared costs 4.
    parameter_list: $ => seq(
      '(',
      optional(seq(choice($._named_parameters, prec.dynamic(-6, $._unnamed_parameters)), optional(seq(',', $.any_arguments)), optional(','))),
      ')',
    ),
    _typed_parameter_list: $ => seq(
      '(',
      optional(seq(choice(prec.dynamic(-6, $._named_parameters), $._unnamed_parameters), optional(seq(',', $.any_arguments)), optional(','))),
      ')',
    ),
    _result_list: $ => seq(
      '(',
      optional(seq(choice(prec.dynamic(-6, $._named_results), $._unnamed_results), optional(','))),
      ')',
    ),
    // ResultList = ResultDecl { "," ResultDecl } .
    // ResultDecl = ParameterDecl [ FromClause ] .
    _unnamed_results: $ => commaSep1(alias($._unnamed_result, $.parameter_declaration)),
    _named_results: $ => commaSep1(choice(alias($._named_result, $.parameter_declaration), $.variadic_parameter_declaration)),
    _unnamed_result: $ => seq(field('type', $._type), optional(fromClause($))),
    // from is the name of a type too, as in (x from, ok bool): no name follows a type, so that a
    // name behind the word shows a clause.
    _named_result: $ => seq(
      ...parameterNames($),
      field('type', choice($._type, alias('from', $.type_identifier), alias($._optional_from, $.optional_type))),
      optional(fromClause($)),
    ),
    _optional_from: $ => seq(field('type', alias('from', $.type_identifier)), '?'),
    _named_parameters: $ => commaSep1(choice($.parameter_declaration, $.variadic_parameter_declaration)),
    _unnamed_parameters: $ => commaSep1(choice(
      alias($._unnamed_parameter, $.parameter_declaration),
      alias($._unnamed_variadic_parameter, $.variadic_parameter_declaration),
    )),

    // A function of C may end its list in "..." alone, without a type: it takes any number of arguments. In a
    // function of comeback the compiler says what is missing, so the list is read there too.
    any_arguments: _ => '...',

    // ParameterDecl = [ IdentifierList [ Mode ] ] [ "..." ] Type .
    parameter_declaration: $ => seq(...parameterNames($), field('type', $._type)),
    variadic_parameter_declaration: $ => seq(...parameterNames($), '...', field('type', $._type)),
    _unnamed_parameter: $ => field('type', $._type),
    _unnamed_variadic_parameter: $ => seq('...', field('type', $._type)),
    _shared_name: $ => prec.dynamic(-4, alias('shared', $.identifier)),

    // ---- Types

    // Type = [ PlainType ] "!" PlainType | PlainType .
    _type: $ => choice($._plain_type, $.result_type),
    // In a parameter list a name followed by "!" is the value of a result, as the
    // compiler reads it: (string, int ! Failed) is two results, the second of which may
    // fail, and (x ! E) is one. The form without a value loses wherever both readings
    // hold, whatever else the other reading costs.
    result_type: $ => choice(
      seq(field('value', $._plain_type), '!', field('error', $._plain_type)),
      prec.dynamic(-1000, seq('!', field('error', $._plain_type))),
    ),

    // PlainType = CoreType { "?" } .
    _plain_type: $ => choice($._core_type, $.optional_type),
    optional_type: $ => seq(field('type', $._plain_type), '?'),

    // CoreType = TypeName [ TypeArgs ] | TypeLit | "(" Type ")" .
    // TypeLit = ArrayType | SliceType | MapType | StructType | InterfaceType |
    //           PointerType | FunctionType .
    _core_type: $ => choice(
      $._type_name,
      $.array_type,
      $.slice_type,
      $.map_type,
      $.struct_type,
      $.interface_type,
      $.pointer_type,
      $.function_type,
      $.channel_type,
      $.shared_type,
      $.generic_type,
      $.parenthesized_type,
    ),
    // A result in parentheses is a list of results: the low precedence says so.
    parenthesized_type: $ => prec(-1, seq('(', $._type, ')')),

    // TypeName = identifier | QualifiedIdent .
    _type_name: $ => choice($._type_identifier, $.qualified_type),

    // A TypeName with its TypeArgs, as in unsafe.Ptr[int].
    // TypeArgs = "[" Type { "," Type } [ "," ] "]" .
    generic_type: $ => seq(
      field('type', $._type_name),
      field('type_arguments', $.type_arguments),
    ),
    type_arguments: $ => seq('[', commaSep1($._type), optional(','), ']'),

    // SharedType = "shared" CoreType .
    // The word is a name where no type follows it, as in var x shared.
    shared_type: $ => seq('shared', field('type', $._core_type)),

    // QualifiedIdent = PackageName "." identifier .
    qualified_type: $ => seq(
      field('package', $._package_identifier),
      '.',
      field('name', $._type_identifier),
    ),

    // ArrayType = "[" ( Expression | "..." ) "]" CoreType .
    array_type: $ => seq(
      '[',
      field('length', choice($._expression, '...')),
      ']',
      field('element', $._core_type),
    ),

    // SliceType = "[" "]" CoreType .
    slice_type: $ => seq('[', ']', field('element', $._core_type)),

    // MapType = "map" "[" PlainType "]" CoreType .
    map_type: $ => seq('map', '[', field('key', $._plain_type), ']', field('value', $._core_type)),

    // PointerType = "*" CoreType .
    // In an expression, a "*" in front is a dereference: *T?(x) reaches the value of
    // the conversion T?(x). The low precedence says so.
    pointer_type: $ => prec(-1, seq('*', $._core_type)),

    // FunctionType = [ "mutating" | "once" ] "func" Signature .
    // A function type reaches as far as its signature does. In (mutating func()) the
    // word is the mark of the type and not the name of a parameter, as the compiler
    // reads it; the dynamic precedence says so. Before func the word is never a name,
    // which the precedence of the two words says.
    function_type: $ => prec.right(choice(
      seq('func', ...signature($, $._typed_parameter_list)),
      prec.dynamic(10, seq(prec(1, seq(choice('mutating', 'once'), 'func')), ...signature($, $._typed_parameter_list))),
    )),

    // ChannelType = ( "chan" [ "<-" ] | "<-" "chan" ) CoreType .
    // The element is a CoreType, as that of a pointer or a slice is: a "?" after it makes
    // the channel optional, and chan (int?) carries optional values. As in Go, a "<-"
    // belongs to the leftmost "chan" it may: chan<- chan int sends channels.
    channel_type: $ => choice(
      $._chan_type,
      seq('<-', 'chan', field('value', $._core_type)),
    ),
    _chan_type: $ => choice(
      prec.left(1, seq('chan', field('value', $._core_type))),
      prec.left(1, seq('chan', '<-', field('value', $._core_type))),
    ),

    // InterfaceType = "interface" "{" { InterfaceElem ";" } "}" .
    interface_type: $ => seq('interface', block($, $._interface_element)),

    // InterfaceElem = MethodSpec | TypeUnion .
    _interface_element: $ => choice($.method_elem, $.type_elem),

    // MethodSpec = [ Mode ] identifier Signature .
    method_elem: $ => seq(
      optional(field('mode', $.mode)),
      field('name', choice($._field_identifier, modeWord($, $.field_identifier))),
      ...signature($, $._typed_parameter_list),
    ),

    // TypeUnion = TypeTerm { "|" TypeTerm } .
    // TypeTerm = [ "~" ] PlainType .
    type_elem: $ => seq($._type_term, repeat(seq('|', $._type_term))),
    _type_term: $ => choice($._plain_type, $.underlying_type),

    // The term ~T, which stands for every type whose underlying type is T.
    underlying_type: $ => seq('~', $._plain_type),

    // StructType = "struct" "{" { FieldDecl ";" } "}" .
    struct_type: $ => seq('struct', $.field_declaration_list),
    field_declaration_list: $ => block($, $.field_declaration),

    // FieldDecl = IdentifierList Type | EmbeddedField .
    // EmbeddedField = TypeName [ TypeArgs ] .
    // Go's tag, a string after the field, is read too.
    field_declaration: $ => seq(
      choice(
        seq(commaSep1(field('name', $._field_identifier)), field('type', $._type)),
        field('type', choice($._type_name, $.generic_type)),
      ),
      optional(field('tag', $._string_literal)),
    ),

    // ---- Statements

    // Block = "{" StatementList "}" .
    block: $ => seq('{', optional($._statement_list), '}'),

    // StatementList = { Statement ";" } .
    // A label may end a list, before the closing "}".
    _statement_list: $ => choice(
      seq(
        $._statement,
        repeat(seq(terminator($), $._statement)),
        optional(seq(terminator($), optional(alias($.empty_labeled_statement, $.labeled_statement)))),
      ),
      alias($.empty_labeled_statement, $.labeled_statement),
    ),

    // Statement = Declaration | LabeledStmt | SimpleStmt | ReturnStmt | BreakStmt |
    //             ContinueStmt | FallthroughStmt | Block | IfStmt | SwitchStmt | ForStmt |
    //             DeferStmt | UnsafeStmt .
    // Go's GoStmt, GotoStmt and SelectStmt are read too.
    _statement: $ => choice(
      $._declaration,
      $.labeled_statement,
      $._simple_statement,
      $.return_statement,
      $.break_statement,
      $.continue_statement,
      $.fallthrough_statement,
      $.block,
      $.if_statement,
      $.expression_switch_statement,
      $.type_switch_statement,
      $.for_statement,
      $.defer_statement,
      $.unsafe_statement,
      $.go_statement,
      $.goto_statement,
      $.select_statement,
      $.empty_statement,
    ),

    // SimpleStmt = ExpressionStmt | IncDecStmt | Assignment | ShortVarDecl .
    // Go's SendStmt is read too.
    _simple_statement: $ => choice(
      $.expression_statement,
      $.send_statement,
      $.inc_statement,
      $.dec_statement,
      $.assignment_statement,
      $.short_var_declaration,
    ),

    // An empty statement, as in ;; is read too, as the compiler does.
    empty_statement: _ => ';',

    // ExpressionStmt = Expression .
    // One expression that ends the block of an "or" is a statement, and no list of one.
    expression_statement: $ => prec(1, $._expression),

    // SendStmt = Expression "<-" Expression .
    send_statement: $ => seq(field('channel', $._expression), '<-', field('value', $._expression)),

    // IncDecStmt = Expression ( "++" | "--" ) .
    inc_statement: $ => seq($._expression, '++'),
    dec_statement: $ => seq($._expression, '--'),

    // Assignment = ExpressionList assign_op ExpressionList .
    assignment_statement: $ => seq(
      field('left', $.expression_list),
      field('operator', choice(...assignOperators)),
      field('right', $.expression_list),
    ),

    // ShortVarDecl = IdentifierList ":=" ExpressionList .
    short_var_declaration: $ => seq(
      field('left', $.expression_list),
      ':=',
      field('right', $.expression_list),
    ),

    // LabeledStmt = identifier ":" [ Statement ] .
    labeled_statement: $ => seq(field('label', $._label_name), ':', $._statement),
    empty_labeled_statement: $ => seq(field('label', $._label_name), ':'),

    // ReturnStmt = "return" [ ExpressionList ] .
    return_statement: $ => seq('return', optional($.expression_list)),

    // BreakStmt = "break" [ identifier ] .
    break_statement: $ => seq('break', optional(field('label', $._label_name))),

    // ContinueStmt = "continue" [ identifier ] .
    continue_statement: $ => seq('continue', optional(field('label', $._label_name))),

    // FallthroughStmt = "fallthrough" .
    fallthrough_statement: _ => 'fallthrough',

    // DeferStmt = "defer" Expression .
    defer_statement: $ => seq('defer', $._expression),

    // UnsafeStmt = "unsafe" Block .
    // unsafe is a keyword where a statement starts and a "{" follows it; the precedence
    // says so, against the composite literal of a type named unsafe. Everywhere else in
    // a statement it is a name, as in unsafe.Write(p, v) or unsafe := 3.
    unsafe_statement: $ => prec(1, seq('unsafe', field('body', $.block))),

    // GoStmt = "go" Expression .
    go_statement: $ => seq('go', $._expression),

    // Go's GotoStmt = "goto" Label .
    goto_statement: $ => seq('goto', field('label', $._label_name)),

    // SelectStmt = "select" "{" { CommClause } "}" .
    select_statement: $ => seq(
      'select',
      '{',
      repeat(choice($.communication_case, $.default_case)),
      '}',
    ),

    // CommClause = CommCase ":" StatementList .
    // CommCase = "case" ( SendStmt | RecvStmt ) | "default" .
    communication_case: $ => seq(
      'case',
      field('communication', choice($.send_statement, $.receive_statement)),
      ':',
      optional($._statement_list),
    ),

    // RecvStmt = [ ExpressionList "=" | IdentifierList ":=" ] Expression .
    receive_statement: $ => seq(
      optional(seq(field('left', $.expression_list), choice('=', ':='))),
      field('right', $._expression),
    ),

    // IfStmt = "if" [ SimpleStmt ";" ] ( Expression | ShortVarDecl ) Block
    //          [ "else" ( IfStmt | Block ) ] .
    if_statement: $ => seq(
      'if',
      optional(seq(field('initializer', $._simple_statement), ';')),
      field('condition', choice($._expression, $.short_var_declaration)),
      field('consequence', $.block),
      optional(seq('else', field('alternative', choice($.block, $.if_statement)))),
    ),

    // ExprSwitchStmt = "switch" [ SimpleStmt ";" ] [ Expression ] "{" { CaseClause } "}" .
    expression_switch_statement: $ => seq(
      'switch',
      optional(seq(field('initializer', $._simple_statement), ';')),
      optional(field('value', $._expression)),
      '{',
      repeat(choice($.expression_case, $.default_case)),
      '}',
    ),

    // CaseClause = SwitchCase ":" StatementList .
    // SwitchCase = "case" ExpressionList | "default" .
    expression_case: $ => seq(
      'case',
      field('value', $.expression_list),
      ':',
      optional($._statement_list),
    ),
    default_case: $ => seq('default', ':', optional($._statement_list)),

    // TypeSwitchStmt = "switch" [ SimpleStmt ";" ] TypeSwitchGuard "{" { TypeCaseClause } "}" .
    type_switch_statement: $ => seq(
      'switch',
      optional(seq(field('initializer', $._simple_statement), ';')),
      field('guard', $.type_switch_guard),
      '{',
      repeat(choice($.type_case, $.default_case)),
      '}',
    ),

    // TypeSwitchGuard = [ identifier ":=" ] [ "&" ] PrimaryExpr "." "(" "type" ")" .
    type_switch_guard: $ => seq(
      optional(seq(field('name', $.expression_list), ':=')),
      optional(field('borrow', '&')),
      field('value', $._primary_expression),
      '.',
      '(',
      'type',
      ')',
    ),

    // TypeCaseClause = TypeSwitchCase ":" StatementList .
    // TypeSwitchCase = "case" TypeList | "default" .
    // TypeList = PlainType { "," PlainType } .
    type_case: $ => seq(
      'case',
      commaSep1(field('type', $._plain_type)),
      ':',
      optional($._statement_list),
    ),

    // ForStmt = "for" [ Condition | ShortVarDecl | ForClause | RangeClause ] Block .
    // Condition = Expression .
    for_statement: $ => seq(
      'for',
      optional(choice(
        field('condition', choice($._expression, $.short_var_declaration)),
        $.for_clause,
        $.range_clause,
      )),
      field('body', $.block),
    ),

    // ForClause = [ SimpleStmt ] ";" [ Condition ] ";" [ SimpleStmt ] .
    for_clause: $ => seq(
      optional(field('initializer', $._simple_statement)),
      ';',
      optional(field('condition', $._expression)),
      ';',
      optional(field('update', $._simple_statement)),
    ),

    // RangeClause = [ ExpressionList "=" | IdentifierList ":=" ] "range" Expression .
    range_clause: $ => seq(
      optional(seq(field('left', $.expression_list), choice('=', ':='))),
      'range',
      field('right', $._expression),
    ),

    // ---- Expressions

    // Expression = UnaryExpr | Expression binary_op Expression .
    // UnaryExpr = OrExpr | unary_op UnaryExpr .
    // An optional type in place of a value, as in n := int?, is read too, so that it is
    // colored while the compiler explains that a conversion needs a value.
    _expression: $ => choice(
      $.unary_expression,
      $.receive_expression,
      $.go_expression,
      $.binary_expression,
      $.or_expression,
      $._primary_expression,
      $.optional_type,
    ),

    // unary_op = "+" | "-" | "!" | "^" | "&" | "*" .
    unary_expression: $ => prec(PREC.unary, seq(
      field('operator', choice(...unaryOperators)),
      field('operand', $._expression),
    )),

    // ReceiveExpr = "<-" ChannelOperand .
    // ChannelOperand = PrimaryExpr | ReceiveExpr | GoExpr | unary_op ChannelOperand .
    // An "or" after it handles what is received, so the operand is no OrExpr: <-ch or return
    // is (<-ch) or return, while -f() or return is -(f() or return).
    receive_expression: $ => prec(PREC.unary, seq('<-', field('operand', $._channel_operand))),
    _channel_operand: $ => choice(
      $._primary_expression,
      $.receive_expression,
      $.go_expression,
      alias($.unary_channel_operand, $.unary_expression),
    ),
    unary_channel_operand: $ => prec(PREC.unary, seq(
      field('operator', choice(...unaryOperators)),
      field('operand', $._channel_operand),
    )),

    // binary_op = "||" | "&&" | rel_op | add_op | mul_op .
    binary_expression: $ => {
      const table = [
        [PREC.multiply, choice(...multiplyOperators)],
        [PREC.add, choice(...addOperators)],
        [PREC.compare, choice(...compareOperators)],
        [PREC.and, '&&'],
        [PREC.or, '||'],
      ];
      return choice(...table.map(([precedence, operator]) => prec.left(precedence, seq(
        field('left', $._expression),
        field('operator', operator),
        field('right', $._expression),
      ))));
    },

    // GoExpr = "go" PrimaryExpr .
    // A statement that begins with "go" is a go_statement: the lower precedence says so.
    go_expression: $ => prec(-1, seq('go', field('call', $._primary_expression))),

    // OrExpr = ( PrimaryExpr | ReceiveExpr | GoExpr ) { "or" OrHandler } .
    // OrHandler = "return" | BreakStmt | ContinueStmt | [ identifier ] OrBlock .
    or_expression: $ => seq(
      field('operand', choice($._primary_expression, $.receive_expression, $.go_expression, $.or_expression)),
      'or',
      choice(
        'return',
        seq('break', optional(field('label', $._label_name))),
        seq('continue', optional(field('label', $._label_name))),
        seq(optional(field('name', name($))), field('handler', alias($.or_block, $.block))),
      ),
    ),

    // OrBlock = "{" StatementList [ OrValues [ ";" ] ] "}" .
    // OrValues = Expression "," ExpressionList .
    // It is written with the statements of a list in front, as StatementList is, so that a list of
    // values is told from a statement only where it begins.
    or_block: $ => seq('{', optional(choice(
      $._statement_list,
      seq(
        optional(seq($._statement, repeat(seq(terminator($), $._statement)), terminator($))),
        $.expression_list,
        optional(terminator($)),
      ),
    )), '}'),

    // PrimaryExpr = Operand | Conversion | PrimaryExpr Selector | PrimaryExpr Index |
    //               PrimaryExpr Instance | PrimaryExpr Slice | PrimaryExpr Arguments |
    //               PrimaryExpr TypeAssertion .
    // Operand = Literal | OperandName | "(" Expression ")" .
    // Literal = BasicLit | CompositeLit | FunctionLit .
    // BasicLit = int_lit | float_lit | rune_lit | string_lit .
    _primary_expression: $ => choice(
      name($),
      $.int_literal,
      $.float_literal,
      $.imaginary_literal,
      $.rune_literal,
      $._string_literal,
      $.composite_literal,
      $.func_literal,
      $.parenthesized_expression,
      $.selector_expression,
      $.index_expression,
      $.instance_expression,
      $.slice_expression,
      $.call_expression,
      $.type_assertion_expression,
      $.type_conversion_expression,
    ),

    parenthesized_expression: $ => seq('(', $._expression, ')'),

    // Selector = "." identifier .
    selector_expression: $ => prec(PREC.primary, seq(
      field('operand', $._primary_expression),
      '.',
      field('field', $._field_identifier),
    )),

    // Index = "[" TypeArg "]" .
    // TypeArg = Expression | Type .
    // A type may stand as the index, as in argument_list: in an expression, a type with
    // its type arguments reads as an index, and unsafe.Ptr[[]byte](p) as a call of one.
    index_expression: $ => prec(PREC.primary, seq(
      field('operand', $._primary_expression),
      '[',
      field('index', $._type_argument),
      ']',
    )),

    // Instance = "[" TypeArg "," { TypeArg "," } [ TypeArg ] "]" .
    // A name with a list of type arguments, as in Pair[string, int]. The arguments are
    // read as expressions where they can be, as the compiler reads them.
    instance_expression: $ => prec(PREC.primary, seq(
      field('operand', $._primary_expression),
      field('type_arguments', alias($.instance_arguments, $.type_arguments)),
    )),
    instance_arguments: $ => seq(
      '[',
      $._type_argument,
      ',',
      optional(seq(commaSep1($._type_argument), optional(','))),
      ']',
    ),
    _type_argument: $ => choice(
      $._expression,
      $._argument_type,
      $.function_type,
      // Where an expression goes on behind the word shared, it wins: f[shared * x].
      prec.dynamic(-1, $.shared_type),
      alias($.argument_result_type, $.result_type),
      // A result in parentheses, as in Keep[(int ! error)]: where an expression in
      // parentheses stands too, as for F[(T)], the expression wins.
      prec.dynamic(-1, $.parenthesized_type),
    ),
    // A result type as a type argument: what stands before the "!" was read as an
    // expression, and is the type of the value.
    argument_result_type: $ => seq(
      field('value', choice($._expression, $._argument_type, $.function_type)),
      '!',
      field('error', $._plain_type),
    ),

    // Slice = "[" [ Expression ] ":" [ Expression ] "]" .
    slice_expression: $ => prec(PREC.primary, seq(
      field('operand', $._primary_expression),
      '[',
      optional(field('start', $._expression)),
      ':',
      optional(field('end', $._expression)),
      ']',
    )),

    // Arguments = "(" [ ExpressionList [ "..." ] [ "," ] ] ")" .
    call_expression: $ => prec(PREC.primary, seq(
      field('function', $._primary_expression),
      field('arguments', $.argument_list),
    )),

    // A type may stand as an argument, as in make([]int, 3). A type that is only a name
    // is read as an operand, and an optional type is read as an expression.
    argument_list: $ => seq(
      '(',
      optional(seq(
        // make(shared Point): where an expression goes on behind the word, it wins.
        commaSep1(choice($._expression, $._argument_type, prec.dynamic(-1, $.shared_type))),
        optional('...'),
        optional(','),
      )),
      ')',
    ),
    _argument_type: $ => choice(
      $.array_type,
      $.slice_type,
      $.map_type,
      $.struct_type,
      $.interface_type,
      $.channel_type,
    ),

    // TypeAssertion = "." "(" PlainType ")" .
    // x.(type) outside a switch is read too, so that it is colored while the compiler
    // explains that it belongs in one; in a switch, the guard of a type switch wins.
    type_assertion_expression: $ => choice(
      prec(PREC.primary, seq(
        field('operand', $._primary_expression),
        '.',
        '(',
        field('type', $._plain_type),
        ')',
      )),
      prec(-1, seq(field('operand', $._primary_expression), '.', '(', 'type', ')')),
    ),

    // Conversion = PlainType "(" Expression [ "," ] ")" .
    // A conversion to a type that is a name, or a parenthesized type, reads as a call.
    // A function type in parentheses is no operand, so (func() int)(f) is read here;
    // where both readings stand, as for (T)(x), the call wins by its dynamic precedence.
    // So does shared (v), which is the builtin. x[0]?(v) is written as a conversion to an
    // optional type is, and the compiler explains what it is. A conversion to a type that
    // starts with <-chan has parentheses, since the arrow would receive.
    type_conversion_expression: $ => prec(PREC.primary, seq(
      field('type', choice(
        $.array_type,
        $.slice_type,
        $.map_type,
        alias($._chan_type, $.channel_type),
        $.optional_type,
        prec.dynamic(-1, alias($.optional_index, $.optional_type)),
        $.interface_type,
        prec.dynamic(-1, $.shared_type),
        prec.dynamic(-1, $.parenthesized_type),
      )),
      '(',
      field('operand', $._expression),
      optional(','),
      ')',
    )),

    optional_index: $ => seq($.index_expression, '?'),

    // FunctionLit = "func" Signature Block .
    func_literal: $ => seq('func', ...signature($), field('body', $.block)),

    // CompositeLit = LiteralType LiteralValue .
    // LiteralType = TypeName [ TypeArgs ] | ArrayType | SliceType | MapType | StructType .
    // In the header of an if, for or switch statement, a "{" after a name opens the
    // block of the statement: the low precedence says so.
    composite_literal: $ => prec(PREC.composite_literal, seq(
      field('type', choice(
        $._type_name,
        $.generic_type,
        $.array_type,
        $.slice_type,
        $.map_type,
        $.struct_type,
      )),
      field('body', $.literal_value),
    )),

    // LiteralValue = "{" [ ElementList [ "," ] ] "}" .
    // ElementList = KeyedElement { "," KeyedElement } .
    literal_value: $ => seq(
      '{',
      optional(seq(commaSep1(choice($.literal_element, $.keyed_element)), optional(','))),
      '}',
    ),

    // KeyedElement = [ Key ":" ] Element .
    // Key = Expression | LiteralValue .
    // Element = Expression | LiteralValue .
    keyed_element: $ => seq(field('key', $.literal_element), ':', field('value', $.literal_element)),
    literal_element: $ => choice($._expression, $.literal_value),

    // ---- Names

    // identifier = letter { letter | unicode_digit } .
    // The word unsafe is a name in each of these too (see name).
    identifier: _ => /[_\p{L}][_\p{L}\p{Nd}]*/,
    _type_identifier: $ => alias(choice($.identifier, 'unsafe', 'mutating', 'once', 'shared'), $.type_identifier),
    _field_identifier: $ => alias(choice($.identifier, 'unsafe', 'mutating', 'once', 'shared'), $.field_identifier),
    _package_identifier: $ => alias(choice($.identifier, 'unsafe', 'mutating', 'once', 'shared'), $.package_identifier),
    _label_name: $ => alias(choice($.identifier, 'unsafe', 'mutating', 'once', 'shared'), $.label_name),

    // ---- Literals

    int_literal: _ => token(new RegExp(intLiteral)),
    float_literal: _ => token(new RegExp(floatLiteral)),

    // imaginary_lit = ( decimal_digits | int_lit | float_lit ) "i" .
    imaginary_literal: _ => token(new RegExp(`(${decimalDigits}|${intLiteral}|${floatLiteral})i`)),

    // rune_lit = "'" ( unicode_value | byte_value ) "'" .
    rune_literal: _ => token(seq(
      '\'',
      choice(
        /[^'\\\n]/,
        /\\[abfnrtv\\'"]/,
        /\\[0-7]{3}/,
        /\\x[0-9a-fA-F]{2}/,
        /\\u[0-9a-fA-F]{4}/,
        /\\U[0-9a-fA-F]{8}/,
      ),
      '\'',
    )),

    // string_lit = raw_string_lit | interpreted_string_lit .
    _string_literal: $ => choice($.raw_string_literal, $.interpreted_string_literal),

    // raw_string_lit = "`" { unicode_char | newline } "`" .
    raw_string_literal: _ => token(seq('`', /[^`]*/, '`')),

    // interpreted_string_lit = `"` { unicode_value | byte_value } `"` .
    interpreted_string_literal: $ => seq(
      '"',
      repeat(choice(
        alias(token.immediate(prec(1, /[^"\\\n]+/)), $.string_content),
        $.escape_sequence,
      )),
      token.immediate('"'),
    ),
    escape_sequence: _ => token.immediate(seq('\\', choice(
      /[abfnrtv\\'"]/,
      /[0-7]{3}/,
      /x[0-9a-fA-F]{2}/,
      /u[0-9a-fA-F]{4}/,
      /U[0-9a-fA-F]{8}/,
    ))),

    // A general comment that spans lines, where a statement or a declaration may end.
    // It comes before comment, so that it wins where both may stand; it has no higher
    // precedence, which would make the lexer take a line break before a comment into
    // the comment.
    _comment_with_newline: _ => token(/\/\*([^*\n]|\*+[^*\/\n])*\**\n([^*]|\*+[^*\/])*\*+\//),

    // A line comment runs from // to the end of the line, a general comment from /* to
    // the next */.
    comment: _ => token(choice(
      seq('//', /[^\r\n]*/),
      seq('/*', /[^*]*\*+([^/*][^*]*\*+)*/, '/'),
    )),
  },
});

// fromClause returns the rule of FromClause = "from" ( Source | "(" Source { "," Source } [ "," ] ")" ),
// with Source = [ "&" ] identifier { "." identifier }. It names the parameters that a result borrows from:
// every result, where it stands behind them, and in the list the one in front of it.
function fromClause($) {
  const from = field('from', seq(optional('&'), name($), repeat(seq('.', name($)))));
  return seq('from', choice(from, seq('(', commaSep1(from), optional(','), ')')));
}

// signature returns the rules of Signature = Parameters [ Result ] [ "!" PlainType ] [ FromClause ],
// with Result = "(" [ ResultList [ "," ] ] ")" | PlainType, to be spread into the rule that has it.
// The lists of the type of a function and of a method that an interface lists are read
// with a rule of their own: see parameter_list.
function signature($, list) {
  const parameters = list ? alias(list, $.parameter_list) : $.parameter_list;
  const results = alias($._result_list, $.parameter_list);
  return [
    field('parameters', parameters),
    optional(field('result', choice(results, $._plain_type))),
    optional(seq('!', field('error', $._plain_type))),
    optional(fromClause($)),
  ];
}

// group returns "(" { item ";" } ")", where the last ";" may be left out.
function group($, item) {
  return seq('(', optional(seq(item, repeat(seq(terminator($), item)), optional(terminator($)))), ')');
}

// block returns "{" { item ";" } "}", where the last ";" may be left out.
function block($, item) {
  return seq('{', optional(seq(item, repeat(seq(terminator($), item)), optional(terminator($)))), '}');
}

// modeWord returns the words inout and sink read as a name, where a mode and a name
// may both stand: in an interface, inout() is a method named inout.
function modeWord($, name) {
  return alias(choice('inout', 'sink'), name);
}

// parameterNames returns what stands before the type of a parameter that has a name.
function parameterNames($) {
  const one = choice($.identifier, alias('unsafe', $.identifier), alias('mutating', $.identifier), alias('once', $.identifier), $._shared_name);
  return [commaSep1(field('name', one)), optional(field('mode', $.mode))];
}

// name returns an identifier, the words unsafe, mutating, once and shared included. unsafe is a
// keyword only before the block of an UnsafeStmt and before the func of a declaration;
// tree-sitter reads the word as that keyword wherever a name may stand as well, so
// each such place reads it as a name here: func unsafe(), unsafe := 3, x.unsafe, and
// the package unsafe. mutating and once are keywords only before the func of a function
// type, and shared only before a type, which may stand nearly everywhere a name may.
function name($) {
  return choice(
    $.identifier,
    alias('unsafe', $.identifier),
    alias('mutating', $.identifier),
    alias('once', $.identifier),
    alias('shared', $.identifier),
  );
}

// commaSep1 returns one or more of a rule, separated by commas.
function commaSep1(rule) {
  return seq(rule, repeat(seq(',', rule)));
}
