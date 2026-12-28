// use_own word flag small size_t ssize_t intptr_t uintptr_t c struct_letters struct_part_of struct_part held use_held PATTERN EMPTY ZEROS SIZE NEGATIVE get_c kept old_c two two_of inlined pointer struct_odd struct_holds_odd odd_of labelled plain_label größe längste a_macro IN_DOLLAR IN_DOT digits struct_digits struct_item enum_kind struct_whole BEHIND_RAW
// A header has names of its own for what comeback calls otherwise, and takes names that cb would give.
typedef struct { int hi, lo; } int32;
typedef enum { OFF, ON = 200 } bool;
typedef unsigned short word;
int use_own(const int32 *n, bool on);
bool flag(void);
typedef enum : signed char { LEAST = -1, MOST = 1 } small;
typedef unsigned int size_t;
typedef short ssize_t;
typedef signed char intptr_t;
typedef unsigned long long uintptr_t;
typedef struct { int n; } c;
c *get_c(void);
struct letters { int type, type_; long in$; union { int func; float func_; }; };
struct part { int n; struct { int m; } of; };
struct part_of { long l; };
typedef struct held held;
struct held { struct { int a; } struct_held_x; struct { short b; } x; };
int use_held(struct held *h);
#define PATTERN "\\d+\\.\\41 \41"
#define EMPTY ""
#define ZEROS "\0\0"
#define SIZE sizeof(struct { char c; int n; })
#define NEGATIVE (-0.0)
int kept(volatile int n, const int m, int *volatile p);
int old_c();
struct one { int n; }; 
typedef struct one two;
two *two_of(struct one *o);
inline int inlined(int n) { enum { ON = 3 }; struct two { long l; } t = { n }; return t.l + ON; }
void *pointer(const volatile int *p, void (*f)(volatile int n));
struct odd { int l·l; int n$; int n; };
struct holds_odd { struct o·d { int x; } in; struct $d { int y; } other; };
int odd_of(struct odd *l·l, int n$, int n);
int labelled(int n) __asm__("abs\nextern func more(n int32) int32\n\n//cb:symbol abs");
int plain_label(int n) __asm__("of the system");
int größe(int n);
static inline int längste(int cb_p1) { return cb_p1; }
#define p1 (&regs[1])
static inline int a_macro(int n) { return n; }
enum a$b { IN_DOLLAR = 3 };
typedef enum { IN_DOT = 4 } l·l;
int digits(int _٣, int a٣);
struct digits { int ٣; int n; };
struct item { int real; }; struct thing { char no; };
#define item thing
enum kind : unsigned char { LOW }; enum other_kind { HIGH };
#define kind other_kind
struct whole { int n; };
#define whole
static const char raw[] = R"(")";
enum behind { BEHIND_RAW = 8 };
