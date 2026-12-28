#include <stdarg.h>
#include <stdint.h>

struct pair { int a, b; };
typedef struct {
	unsigned level : 3;
	long double exact;
	_Atomic int turns;
	volatile int ready;
	union { int i; float f; };
	struct pair *const next;
	__int128 widest;
} state;
union number { int i; double d; };

#define SQUARE(n) ((n) * (n))
#define LOOP for (;;)
#define EMPTY
#define COUNT (count)
#define WIDE L"wide"
#define ENDLESS __builtin_inf()
#define NOTHING (-0.0)
#define FIRST {1, 2}

extern int count;
extern struct pair pairs[];
int print(const char *form, ...);
int print_list(const char *form, va_list rest);
int older();
struct pair pair_of(int a, int b);
int pair_sum(struct pair p);
long double exactly(double n);
__int128 widest(void);
_Complex double turned(double n);
typedef long double exact;
typedef int four __attribute__((vector_size(16)));
typedef void handle;
typedef volatile int waits;
