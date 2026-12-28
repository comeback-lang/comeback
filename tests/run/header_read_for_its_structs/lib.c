#include "two.h"

struct small { long a; };
struct more { long n, m; };
struct outer { float x; struct item i[2]; };

int started;
int times_started(void) { return started; }

double both(struct small s, struct item i) { return s.a * 100 + i.a * 10 + i.b; }
double turned(struct item i, struct small s) { return i.a * 100 + i.b * 10 + s.a; }
double alone(struct small s) { return s.a * 1000; }
double of_outer(struct small s, struct outer o) { return ((((s.a * 10 + o.x) * 10 + o.i[0].a) * 10 + o.i[0].b) * 10 + o.i[1].a) * 10 + o.i[1].b; }
long of_more(struct more m, struct small s) { return m.n * 100 + m.m * 10 + s.a; }
