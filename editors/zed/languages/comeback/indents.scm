; What is inside braces, brackets and parentheses stands one level in. A case stands at the
; level of its switch or select, as gofmt puts it, and its statements one level in.

(block
  "{"
  "}" @end) @indent

(literal_value
  "{"
  "}" @end) @indent

(field_declaration_list
  "{"
  "}" @end) @indent

(enum_member_list
  "{"
  "}" @end) @indent

(interface_type
  "{"
  "}" @end) @indent

(_
  "("
  ")" @end) @indent

(_
  "["
  "]" @end) @indent

(expression_switch_statement
  (expression_case
    ":" @start)
  "}" @end) @indent

(expression_switch_statement
  (default_case
    ":" @start)
  "}" @end) @indent

(expression_switch_statement
  [
    (expression_case)
    (default_case)
  ]
  [
    (expression_case)
    (default_case)
  ] @outdent)

(type_switch_statement
  (type_case
    ":" @start)
  "}" @end) @indent

(type_switch_statement
  (default_case
    ":" @start)
  "}" @end) @indent

(type_switch_statement
  [
    (type_case)
    (default_case)
  ]
  [
    (type_case)
    (default_case)
  ] @outdent)

(select_statement
  (communication_case
    ":" @start)
  "}" @end) @indent

(select_statement
  (default_case
    ":" @start)
  "}" @end) @indent

(select_statement
  [
    (communication_case)
    (default_case)
  ]
  [
    (communication_case)
    (default_case)
  ] @outdent)
