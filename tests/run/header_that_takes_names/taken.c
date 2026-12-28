#include "taken.h"
#include <stdlib.h>
bool turned(bool now) { return now == ON ? OFF : ON; }
int joined(const int32 *of) { return of->hi * 100 + of->lo; }
int8 letter(int8 n) { return n + 1; }
c *counted(void) { static c one = {4}; return &one; }
int count_of(const c *of) { return of->n; }
int struct_one_part(int n) { return n + 5; }
int one_of(const struct one *o) { return o->struct_one_part * 10 + o->part.s; }
void entry_foo(struct entry *e) { e->foo.b = 6; }
struct entry *entry_of(int n) {
	struct entry *e = calloc(1, sizeof *e);
	e->foo.a = n;
	return e;
}
int entry_sum(const struct entry *e) { return e->struct_entry_foo + e->foo.a + e->foo.b; }
int price_of(const struct price *p) { return p->in$ + p->whole; }
int older(volatile int n, const int m) { return n * m; }
