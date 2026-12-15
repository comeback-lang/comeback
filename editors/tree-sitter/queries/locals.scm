; The scopes of comeback and the names declared in them, for editors that tell the
; local names of a function apart.

; ---- Scopes

; A function type, a method of an interface and an extern declaration are scopes of
; their own, so that the names of their parameters stay inside. So is an "or" with a
; name, which gives the name to its block.
[
  (function_declaration)
  (method_declaration)
  (extern_declaration)
  (func_literal)
  (function_type)
  (method_elem)
  (block)
  (if_statement)
  (for_statement)
  (expression_switch_statement)
  (type_switch_statement)
  (select_statement)
  (expression_case)
  (type_case)
  (communication_case)
  (default_case)
  (or_expression)
] @local.scope

; ---- Definitions

(parameter_declaration
  name: (identifier) @local.definition)

(variadic_parameter_declaration
  name: (identifier) @local.definition)

(receiver
  name: (identifier) @local.definition)

(short_var_declaration
  left: (expression_list
    (identifier) @local.definition))

; A range clause declares its names with ":=" and assigns them with "=".
(range_clause
  left: (expression_list
    (identifier) @local.definition)
  ":=")

(receive_statement
  left: (expression_list
    (identifier) @local.definition)
  ":=")

(type_parameter_declaration
  name: (type_identifier) @local.definition)

(type_switch_guard
  name: (expression_list
    (identifier) @local.definition))

(var_spec
  name: (identifier) @local.definition)

(const_spec
  name: (identifier) @local.definition)

(enum_member
  name: (identifier) @local.definition)

(type_spec
  name: (type_identifier) @local.definition)

(type_alias
  name: (type_identifier) @local.definition)

; The name an "or" gives the error, for its block.
(or_expression
  name: (identifier) @local.definition)

(labeled_statement
  label: (label_name) @local.definition)

; ---- References

(identifier) @local.reference

(type_identifier) @local.reference

(label_name) @local.reference
