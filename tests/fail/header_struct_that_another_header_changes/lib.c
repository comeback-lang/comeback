#include "two.h"
struct small { long a; };
double other_way(struct item i, struct small s) { return i.size + s.a; }
