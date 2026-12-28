// make_pair pair_sum both_ways inner_of number_twice nameless_of hidden_struct_of near_of near_sum print_to fill_level level_struct wide_of flags_of shapes old_way kept_const
// Structs by value and functions that take any number of arguments, also those with a body in the header.
struct pair { int a, b; };
typedef struct pair pair_t;
typedef struct { double x, y; } point;
struct pair make_pair(int a, int b);
int pair_sum(pair_t p, point at);
point both_ways(struct pair p, int n, ...);
struct outer { struct inner { short s; } in; struct { int deep; } bare; };
struct inner inner_of(struct outer o);
union number { int i; float f; };
union number number_twice(union number n);
struct outer *nameless_of(void);
__typeof__(((struct outer *)0)->bare) hidden_struct_of(int n);
static inline struct pair near_of(int a) { struct pair p = {a, a}; return p; }
static inline int near_sum(int n, ...) { return n; }
int print_to(char *to, const char *form, ...);
struct level { int n; } __attribute__((aligned(32)));
struct level level_struct(void);
void fill_level(struct level l);
typedef struct { __int128 n; } wide;
wide wide_of(void);
struct flags { unsigned a : 3, b : 5; };
struct flags flags_of(struct flags f);
#define shapes make_pair
struct pair old_way();
const struct pair kept_const(const struct pair p, volatile int n);
