#include "narrow.h"
#include "two.h"
struct small { long a; };

double both(struct item i, struct small s) { return i.weight * 100 + i.size + s.a; }
double only_two(struct item i) { return i.weight * 100 + i.size; }
long only_one(struct small s) { return s.a; }
int of_bound(struct bound b, struct small s) { return b.limit * 10 + s.a; }
double of_values(double k, union value v, union value w) { return k * 100 + v.real * 10 + w.real; }
