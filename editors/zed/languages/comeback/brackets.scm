("(" @open
  ")" @close)

("[" @open
  "]" @close)

("{" @open
  "}" @close)

((interpreted_string_literal) @open @close
  (#set! rainbow.exclude))

((raw_string_literal) @open @close
  (#set! rainbow.exclude))

((rune_literal) @open @close
  (#set! rainbow.exclude))
