static void stops(void);
#include "habits.h"
static void stops(void) { __builtin_trap(); }

#undef item
#undef mark

int measured_at(int n, const char *file, int line) { return -1; }
int number_of(const void *of) { return ((const struct item *)of)->number + ((const struct mark *)((const char *)of + sizeof(struct item)))->b; }
address *home(void) { static address one = {{1, 2, 3, 4, 5, 6}}; return &one; }
int last_of(const address *of) { return of->byte[5]; }
enum level : unsigned char { LOW = 3, HIGH = 200 };
enum level *current(void) { static enum level now[4] = {HIGH, LOW, LOW, LOW}; return now; }
int as_number(const enum level *of) { return of[0] + of[1]; }
int cb_open(int n) { return n < 0 ? (stops(), 0) : n + 1; }
