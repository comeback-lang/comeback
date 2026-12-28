// A function that a macro of its name gives the place of each call.
static inline int measured(int n) { return n * 2; }
int measured_at(int n, const char *file, int line);
#define measured(n) measured_at(n, __FILE__, __LINE__)

// A constant that checks something where it is used.
#define CHECK(is) (sizeof(struct { char holds[(is) ? 1 : -1]; }) * 0)
#define PAGE (4096 + CHECK(sizeof(int) >= 2))

// A name for the struct of the system in use, and one that stands for nothing.
struct item { int number; };
struct old_item { char no; };
#define item old_item
struct mark { short a, b; };
#define mark
int number_of(const void *of);

// Types that C places where nothing else of their size stands.
typedef struct { unsigned char byte[6]; } address __attribute__((aligned(4)));
address *home(void);
int last_of(const address *of);

// An enum whose members only the C file knows.
enum level : unsigned char;
enum level *current(void);
int as_number(const enum level *of);

int cb_open(int n);

// What stands here belongs to the function that a program writes behind the header.
__attribute__((noreturn))
