#include "steps.h"

void steps_each(int n, steps_step step) {
	for (int i = 0; i < n; i++)
		step(i);
}

void steps_most(int n, int most, steps_step step, steps_fail fail) {
	for (int i = 0; i < n; i++) {
		if (i > most)
			fail(i);
		step(i);
	}
}
