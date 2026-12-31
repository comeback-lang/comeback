#include "ops.h"

void ops_run(const struct ops *o, int n) {
	for (int i = 0; i < n; i++) {
		if (i > o->most)
			o->fail(i);
		o->step(i);
	}
}
