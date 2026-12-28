#include "names.h"
int select(struct map *m) { return m->type + 10 * m->func + 100 * m->range + 1000 * m->chan + 10000 * m->type_; }
int print(int32 n) { return n; }
int sum(c value[], int go) { return value[go].c; }
int same(int a, int a_, int _a) { return a * 100 + a_ * 10 + _a; }
static int next(int n) { return n + 1; }
int (*defer(void))(int) { return next; }
uint8$ one_of(uint8$ *all, int at) { return all[at]; }
$type *of_four($type *p) { static $type own = {{1, 2, 3, 4}}; return p ? p : &own; }
