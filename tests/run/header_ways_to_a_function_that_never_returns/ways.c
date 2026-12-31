#include "ways.h"

#undef fail

static void (*plain)(int);
static way_end slot;

void way_plain(void (*f)(int)) { plain = f; }
int way_other(void (*f)(int)) { return f != plain; }

int way_param(way_end f, void (*g)(int)) { return way_other(f) * 10 + way_other(g); }
int way_both(__typeof__(way_stop) *f, __typeof__(way_stop) *g) { return way_other(f) * 10 + way_other(g); }
way_end *way_slot(void) { return &slot; }

int way_filled(void (*fill)(struct way_ops *o)) {
	struct way_ops o = {0};
	fill(&o);
	return way_mixed(&o);
}

int way_picked(int n) { return way_other(way_pick(n)); }

int way_mixed(const struct way_ops *o) {
	return way_other(o->step) * 10000 + way_other(o->fail) * 1000 + way_other(o->list[0]) * 100 + way_other(o->list[1]) * 10 + way_other(o->in.last);
}

int way_far(const struct way_packed *p) { return way_other(p->fail); }

void way_stop(int n) {
	for (;;) {
	}
}
