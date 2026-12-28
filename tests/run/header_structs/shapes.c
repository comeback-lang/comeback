#include "shapes.h"
#include <stdio.h>

vec turned(vec v, int by) { return (vec){ -v.y * by, v.x * by }; }
struct odd make_odd(int a, int b, char c, int d, float f) {
	struct odd o = { .a = a, .b = b, .c = c, .d = d, .f = f };
	return o;
}
int read_odd(struct odd o, union any u) {
	return o.a == 5 && o.b == 21 && o.c == 'q' && o.d == -9 && o.f == 1.25f && u.d == 2.5;
}
union any make_any(double d) { return (union any){ .d = d }; }
struct node step(struct node n) {
	n.value++;
	n.next = step;
	return n;
}
struct tight tight_of(int length, enum side s) { return (struct tight){ s, length, { 1, 2 } }; }
int length_of(struct tight t) { return t.length * 10 + t.ends[1] + t.kind; }
int joined(char *to, size_t room, const char *form, ...) {
	va_list rest;
	va_start(rest, form);
	int n = vsnprintf(to, room, form, rest);
	va_end(rest);
	return n;
}
