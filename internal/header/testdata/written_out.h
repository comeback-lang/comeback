// PAD FITS DEEP DIGIT PICKED FN NOBODY SOMEWHERE ROOM_T FIELD_T NAMED_SIZE UNREAD MOST struct_limit LOCK LOCKS HANDLE WIDE_PATH SPLIT OPENS EVEN_SO fits_in OUT_OF_A_CALL ONE_OF_A_CALL TAKEN_APART IN_BRACKETS LINE_IS_JOINED
// What stands for something else wherever it is read, and what only looks so: clang writes these out.
#define STR_(x) #x
#define STR(x) STR_(x)
#define APPLY(m, x) m(x)
#define IGNORE(...)
#define PASTE_(a, b) a##b
#define PASTE(a, b) PASTE_(a, b)
#define HERE(x) STR(__FILE__)
#define PAD ((4 - sizeof(STR(__LINE__)) % 4) % 4)
#define FITS (sizeof(STR(__LINE__)) < 8)
#define DEEP (sizeof(STR(__LINE__)) > 8 ? "wide" : "narrow")
#define DIGIT (STR(__LINE__)[0] - '0')
#define PICKED __builtin_choose_expr(sizeof(STR(__LINE__)) < 8, "short", "long")
int one(void); int two(void); int fits_in(void);
#define FN (__builtin_choose_expr(sizeof(STR(__LINE__)) < 8, one, two))
#define NOBODY ((struct PASTE(at_, __LINE__) *)-1)
#define SOMEWHERE ((char (*)[sizeof(STR(__LINE__))])0)
#define ROOM_T __typeof__(char[sizeof(APPLY(HERE, 0))])
#define FIELD_T struct { char b[sizeof(APPLY(HERE, 0))]; int c; }
#define NAMED_SIZE sizeof(struct PASTE(at_, __LINE__) { char b[3]; })
#define UNREAD "__FILE__" STR_(__LINE__)
struct limit { int n; };
#define limit 10
#define MOST (limit IGNORE(__FILE__, __LINE__))
struct lock { int n; };
#define LOCK struct lock IGNORE(__FILE__, __LINE__)
#define LOCKS LOCK *
struct handle;
#define HANDLE struct handle IGNORE(__LINE__) *
#define WIDE_PATH PASTE(L, __FILE__)
#define SPLIT PASTE(1, __COUNTER__)
#define OPEN(x) (x
#define OPENS OPEN(__LINE__)
#define EVEN_SO (PASTE(1, 2) + 0)
#define ALL_OF(...) __VA_ARGS__
#define OUT_OF_A_CALL ALL_OF(4, 8)
#define FIRST_OF(a, ...) a
#define ONE_OF_A_CALL FIRST_OF(4, 8)
#define WITHOUT_BRACKETS(x) ALL_OF x
#define TAKEN_APART WITHOUT_BRACKETS(("ab", "cde"))
#define IN_BRACKETS sizeof(ALL_OF(4, 8LL))
#define JOIN_BOTH(a, b) a##b
#define JOINED(a, b) JOIN_BOTH(a, b)
#define SECOND_OF(a, b) b
#define LINE_IS_JOINED SECOND_OF(__builtin_FILE(), JOINED(5, __LINE__))
