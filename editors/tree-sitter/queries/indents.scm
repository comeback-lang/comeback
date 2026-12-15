; The indentation of comeback: what is inside braces, brackets and parentheses, and
; the statements of a case, stand one level in. A case stands at the level of its
; switch or select, as gofmt puts it.

[
  (block)
  (literal_value)
  (field_declaration_list)
  (enum_member_list)
  (interface_type)
  (import_spec_list)
  (parameter_list)
  (argument_list)
  (expression_case)
  (type_case)
  (communication_case)
  (default_case)
  (const_declaration)
  (var_declaration)
  (type_declaration)
] @indent.begin

; The token that closes a node that indents stands at the level of the line that
; opened it. The closing brace of a switch or a select is not one of them: it stands
; at the level of the switch, and its cases do too.
(block
  "}" @indent.branch)

(literal_value
  "}" @indent.branch)

(field_declaration_list
  "}" @indent.branch)

(enum_member_list
  "}" @indent.branch)

(interface_type
  "}" @indent.branch)

(import_spec_list
  ")" @indent.branch)

(parameter_list
  ")" @indent.branch)

(argument_list
  ")" @indent.branch)

(const_declaration
  ")" @indent.branch)

(var_declaration
  ")" @indent.branch)

(type_declaration
  ")" @indent.branch)

[
  "}"
  ")"
  "]"
] @indent.end

(comment) @indent.ignore

(raw_string_literal) @indent.ignore
