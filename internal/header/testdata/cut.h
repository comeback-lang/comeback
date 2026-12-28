// HIDDEN LENGTH PLAIN WHOLE
// A text may go on behind the end of the line, and what stands there defines nothing.
#define STR_(x) #x
#define STR(x) STR_(x)
#define HIDDEN sizeof(STR(__LINE__))
#define TEXT R"(
#define HIDDEN 5
)"
#define LENGTH sizeof R"(a"b
)" STR(__LINE__)
#define PLAIN 5
#define WHOLE sizeof(TEXT)
