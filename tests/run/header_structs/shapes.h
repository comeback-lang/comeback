#include <stdarg.h>
#include <stdbool.h>
#include <stdlib.h>

typedef struct { double x, y; } vec;
// Of the first two fields and the last comeback sees nothing, and C keeps them where a value crosses.
struct odd { unsigned a : 3, b : 5; char c; const int d; union { float f; int i; }; };
union any { double d; long long n; char text[8]; };
struct node { int value; struct node (*next)(struct node); };
struct __attribute__((packed)) tight { char kind; int length; short ends[2]; };
enum side { LEFT = 1, RIGHT };

vec turned(vec v, int by);
struct odd make_odd(int a, int b, char c, int d, float f);
int read_odd(struct odd o, union any u);
union any make_any(double d);
struct node step(struct node n);
struct tight tight_of(int length, enum side s);
int length_of(struct tight t);
int joined(char *to, size_t room, const char *form, ...);

static inline vec doubled(vec v) { v.x *= 2; v.y *= 2; return v; }
static inline int total(int count, ...) {
	va_list rest;
	int sum = 0;
	va_start(rest, count);
	for (int i = 0; i < count; i++)
		sum += va_arg(rest, int);
	va_end(rest);
	return sum;
}
static inline vec farthest(int count, ...) {
	va_list rest;
	vec most = {0, 0};
	va_start(rest, count);
	for (int i = 0; i < count; i++) {
		vec *v = va_arg(rest, vec *);
		if (v->x > most.x)
			most = *v;
	}
	va_end(rest);
	return most;
}
// Macros with the names of what cb calls and of its types take nothing away.
#define step step
#define vec vec
#define doubled(v) doubled(v)
