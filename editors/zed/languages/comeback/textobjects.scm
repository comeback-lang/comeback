(function_declaration
  body: (block
    "{"
    (_)* @function.inside
    "}")) @function.around

(method_declaration
  body: (block
    "{"
    (_)* @function.inside
    "}")) @function.around

(extern_declaration) @function.around

(type_declaration
  (type_spec
    type: (struct_type
      (field_declaration_list
        "{"
        (_)* @class.inside
        "}")))) @class.around

(type_declaration) @class.around

(comment)+ @comment.around
