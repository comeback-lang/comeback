// abs_of open_db nothing named keyword_args any_args old inner select_ sum by_value func_ptr way defined of_volatile traced also_traced cb_open
// Functions, with names that comeback has as keywords, and one that only the header holds.
int abs_of(int);
struct db; struct db *open_db(const char *path, struct db **out);
void nothing(void);
void named(int type, int, unsigned long len, int len2, int a[4], void (*done)(int));
int keyword_args(int inout, int sink, int func, char *string);
int any_args(const char *f, ...);
int old();
static inline int inner(int n, struct db *d) { return n + 1; }
int select(int n);
extern int sum(int a, int b) __asm__("real_sum");
struct pair { int a, b; }; struct pair by_value(int a);
int (*func_ptr(int which))(int);
#define way abs_of
int defined(int a) { return a; }
static inline int of_volatile(volatile int n, int *volatile p) { return n; }
static inline int traced(int a) { return a; }
int traced_at(int a, const char *file, int line);
#define traced(a) traced_at(a, __FILE__, __LINE__)
#define also_traced traced
int cb_open(int a);
