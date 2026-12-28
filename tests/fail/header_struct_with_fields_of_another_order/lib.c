#include "two.h"
#include "three.h"
struct small { long a; };
struct outer { float x; struct mixed i[1]; };
int first(struct small s, struct fine f) { return s.a * 10 + f.x; }
int second(struct small s, struct pair p) { return s.a * 100 + p.a * 10 + p.b; }
double of_outer(struct small s, struct outer o) { return s.a * 1000 + o.x * 100 + o.i[0].a * 10 + o.i[0].b; }
