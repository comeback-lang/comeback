#include "line.h"

int line_wait(struct line *l, int most) {
	l->number++;
	l->sum += most;
	return l->number;
}
