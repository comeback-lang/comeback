// ROOM FILE_ROOM NAMED_SIZE NAMED TWICE struct_held held_by
// A header may forbid a word of C behind it.
#define STR_(x) #x
#define STR(x) STR_(x)
#define APPLY(m, x) m(x)
#define IGNORE(...)
#define PASTE_(a, b) a##b
#define PASTE(a, b) PASTE_(a, b)
#define HERE(x) STR(__FILE__)
#define ROOM (sizeof(STR(__LINE__)) * 0 + sizeof(STR(__FILE__)))
#define FILE_ROOM (sizeof(STR(__FILE__)) * 0 + sizeof(STR(__LINE__)))
#define NAMED_SIZE sizeof(struct PASTE(at_, __LINE__) { char b[3]; })
#define NAMED ((struct PASTE(at_, __LINE__) *)-1)
#define TWICE (2 * 21)
#pragma GCC poison __FILE__
#pragma GCC poison __LINE__
struct held { int n; }; int held_by(struct held *h);
