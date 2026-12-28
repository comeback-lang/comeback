// ONE NEG BIG HUGE MASK CHAR TEXT PI THIRD INF NAN_ LD WIDE ADDR SIZE COND GREEN OTHER LOOP EMPTY CALL UNFINISHED ALIAS VARIABLE STRINGY FLOATY NUL CONSTVAR SELF NOWHERE DESTRUCTOR DEFAULT TEXTP ODD OF ENDOF STAMP LINE BASE NEXT TWICE INNER WHERE NAMED PASTED BUILTIN AFTER QUOTED KEY ZERO_BYTES CAST WIDEST WIDE_ENOUGH NEGATIVE_WIDE NO YES ALL CHECKED DROPPED LENGTH AT NEWS HERE ACTS ROOM FILE_ROOM LATER WIDE_ROOM DIGRAPH_ROOM SIZED AT_LINE HOLDS THIRD_SIGN FIRST_SIGN READ_AS_INT ALL_OF_TEXT FIELD_OF_VALUE BEHIND_ONE ORIGIN ONE_OF_TWO TURNED TURNED_WHOLE
// What a macro stands for.
#define ONE 1
#define NEG (-7)
#define BIG 0x7fffffffffffffffLL
#define HUGE 0xffffffffffffffffULL
#define MASK (1u << 31)
#define CHAR 'A'
#define TEXT "a \"text\"\n\x01"
#define PI 3.141592653589793
#define THIRD (1.0f / 3)
#define INF __builtin_inff()
#define NAN_ __builtin_nan("")
#define LD 1.5L
#define WIDE L"wide"
#define ADDR ((void *)-1)
#define SIZE sizeof(long)
#define COND (ONE ? 3 : 4)
enum color { RED, GREEN = 5 };
enum { OTHER = 9 };
#define LOOP for (;;)
#define EMPTY
#define CALL(x) x
#define UNFINISHED (1
int variable;
#define ALIAS variable
#define VARIABLE (variable)
#define STRINGY "a" "b"
#define FLOATY 1e300
#define NUL "a\0b"
static const int CONSTVAR = 4;
#define SELF SELF
typedef void (*done)(void *);
struct place { int n; };
#define NOWHERE ((void *)0)
#define DESTRUCTOR ((done)-1)
#define DEFAULT ((struct place *)16)
#define TEXTP ((const char *)-2)
#define ODD ((long double *)4)
#define OF (&variable)
#define ENDOF (&variable + 1)
#define STAMP "made " __DATE__
#define LINE (__LINE__ + 0)
#define BASE __BASE_FILE__
#define NEXT __COUNTER__
#define TWICE NEXT + 1
#define INNER ONCE(4)
#define ONCE(x) x + __INCLUDE_LEVEL__
#define WHERE __func__
#define NAMED "__LINE__ is a name in this text"
#define JOIN(a, b) a##b
#define PASTE(a, b) JOIN(a, b)
#define PASTED PASTE(__FI, LE__)
#define BUILTIN __builtin_LINE()
enum { LINE_OF_ENUM = __LINE__ };
#define AFTER LINE_OF_ENUM
#define QUOTE(a) #a
#define QUOTES(a) QUOTE(a)
#define QUOTED QUOTES(PASTE(__LI, NE__))
#define KEY ((const unsigned char[]){0x0f, 0x18, 0x00, 0x00})
#define ZERO_BYTES ((char[4]){0})
#define CAST ((const unsigned char *)"text")
#define WIDEST ((__int128)1 << 70)
#define WIDE_ENOUGH ((unsigned __int128)0xffffffffffffffff)
#define NEGATIVE_WIDE (-(__int128)5)
enum yes : _Bool { NO, YES };
enum big : unsigned long long { ALL = 0xFFFFFFFFFFFFFFFFull };
#define CHECK(c) (sizeof(struct { int PASTE(bits_, __LINE__) : (c) ? 1 : -1; }) * 0)
#define CHECKED (4096 + CHECK(4096 > 10))
#define DROP(a) 5
#define DROPPED DROP(__LINE__)
#define LENGTH sizeof(QUOTES(__LINE__))
#define AT (*(int (*)(int))0x200)
static const char news[] = R"x(
#define NEWS "of the text )"
#undef ONE
)x";
#define NEWS 6
#define HERE struct PASTE(at_, __LINE__)
#define ACTS_AT(n, line) ((n) + (line))
#define ACTS(n) ACTS_AT(n, __LINE__)
#define PICK(a, b, NAME, ...) NAME
#define TAGGED(a, b) #a
#define LOCATION(...) PICK(__VA_ARGS__, TAGGED, QUOTE, 0)(__VA_ARGS__)
#define ROOM (sizeof(LOCATION(__LINE__)) + 0)
#define APPLY(m, x) m(x)
#define FILE_ROOM (sizeof(APPLY(QUOTE, __FILE__)) + 0)
#define EMPTY
#define DEFER(m) m EMPTY
#define EVAL(x) x
#define LATER (sizeof(EVAL(DEFER(QUOTE)(__LINE__))) + 0)
#define WIDEN(a) L## #a
#define WIDENED(a) WIDEN(a)
#define WIDE_ROOM (sizeof(WIDENED(__LINE__)) + 0)
#define DIGRAPH(a) %:a
#define DIGRAPHS(a) DIGRAPH(a)
#define DIGRAPH_ROOM sizeof(DIGRAPHS(__LINE__))
#define SIZED ((int)(sizeof(APPLY(QUOTE, __LINE__)) * 0 + 7))
#define AT_LINE struct PASTE(at_, __LINE__) *
#define HOLDS struct { int PASTE(f_, __LINE__); int b; }
/* An element of a text is a number, and what else is read where a text lies is no constant. */
#define THIRD_SIGN "xyz"[2]
#define FIRST_SIGN (*"xyz")
#define READ_AS_INT (*(int *)"abcd")
#define ALL_OF_TEXT (*(char (*)[5])"abcd")
#define FIELD_OF_VALUE ((struct { int a, b; }){1, 2}).b
#define BEHIND_ONE (&"abc"[1])
/* A struct is no constant, and no address either. */
#define ORIGIN ((struct place){4})
#define ONE_OF_TWO ((union { int n; float f; }){.f = 1})
#define TURNED (1.0 + 2.0i)
#define TURNED_WHOLE 2i
