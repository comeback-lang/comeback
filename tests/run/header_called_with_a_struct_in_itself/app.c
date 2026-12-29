#include "app.h"

static int visit(struct visitor v, int n) {
	return v.count + n;
}

static int next(struct second s) {
	return s.number * 10;
}

int app_run(void) {
	struct visitor v = {visit, 4};
	struct first f = {next, 6};
	return app_each(v) + app_pass(f) + (app_even(8) ? 1000 : 0);
}
