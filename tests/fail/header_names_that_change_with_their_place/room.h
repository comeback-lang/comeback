#define TEXT_OF(x) #x
#define TEXT(x) TEXT_OF(x)
#define FIRST_OF(a, b, name, ...) name
#define APPLY(macro, x) macro(x)
#define JOINED_(a, b) a##b
#define JOINED(a, b) JOINED_(a, b)

#define ROOM sizeof(FIRST_OF(1, 2, TEXT, 3)(__LINE__))
#define FILE_ROOM (sizeof(APPLY(TEXT, __FILE__)) + 1)
#define PLACE struct JOINED(at_, __LINE__) *
#define FIXED sizeof(TEXT(eight))
#define DEEP (sizeof(TEXT(__LINE__)) > 8 ? "deep" : "flat")
#define FIELD struct { char path[sizeof(TEXT(__FILE__))]; int n; }
#define CHECK(is) (sizeof(struct { char JOINED(line_, __LINE__)[(is) ? 1 : -1]; }) * 0)
#define PAGE (4096 + CHECK(sizeof(int) >= 2))
#define SIZES 4, 8
#define LINKED extern int

#define SPARE 40
#pragma push_macro("SPARE")
#undef SPARE
#define SPARE 80
#define LEAST _Pragma("pop_macro(\"SPARE\")") 20

enum status : int;
enum status status_of(int number);
