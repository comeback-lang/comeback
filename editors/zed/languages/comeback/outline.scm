(comment) @annotation

(type_declaration
  "type" @context
  [
    (type_spec
      name: (_) @name) @item
    (type_alias
      name: (_) @name) @item
  ])

(function_declaration
  "func" @context
  name: (identifier) @name
  parameters: (parameter_list
    "(" @context
    ")" @context)) @item

(extern_declaration
  "extern" @context
  "func" @context
  name: (identifier) @name
  parameters: (parameter_list
    "(" @context
    ")" @context)) @item

(method_declaration
  "func" @context
  receiver: (receiver
    "(" @context
    name: (_)? @context
    type: (_) @context
    ")" @context)
  name: (field_identifier) @name
  parameters: (parameter_list
    "(" @context
    ")" @context)) @item

(source_file
  (const_declaration
    "const" @context
    (const_spec
      name: (identifier) @name @item)))

(source_file
  (var_declaration
    "var" @context
    (var_spec
      name: (identifier) @name @item)))

(method_elem
  name: (_) @name
  parameters: (parameter_list
    "(" @context
    ")" @context)) @item

(field_declaration
  name: (_) @name @item)

(enum_member
  name: (_) @name) @item
