// ROOM_SIGN LENGTH_SIGN SIGNS POISON_ROOM DEFERRED LINE_NAME FILE_TEXT LIST ENDS_IN_COMMA GROUPED API
// What clang reads in another way than a look at the text shows.
#define STR_(x) #x
#define STR(x) STR_(x)
#define CAT_(a, b) a##b
#define CAT(a, b) CAT_(a, b)
#define SECOND_(a, b, ...) b
#define SECOND(...) SECOND_(__VA_ARGS__)
#define IGNORE(...)
struct big { char b[64]; }; struct small { char b[4]; };
#define ROOM_SIGN __typeof__(char[sizeof(STR( __FILE__))])
#define LENGTH_SIGN sizeof(STR( __LINE__))
#define SIGNS sizeof("éè")
#define poisoned_0 , struct big
#define POISON_ROOM SECOND(CAT(poisoned_, __INCLUDE_LEVEL__), struct small, 0)
#define OPEN (
int length(const char *of);
#define length(x) ((int)8)
#define DEFERRED __typeof__(char[sizeof(length OPEN STR(__FILE__) ))])
#define LINE_NAME IGNORE(__FILE__) sizeof(struct CAT(x_, __LINE__))
#define FILE_TEXT IGNORE(__LINE__) CAT(L, __FILE__)
#define LIST 1, 2
#define ENDS_IN_COMMA struct small *it,
#define GROUPED (1, 2)
#define API extern int
