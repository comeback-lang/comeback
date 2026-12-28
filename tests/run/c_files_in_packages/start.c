#include "calc/calc.h"

/* Another file has a function of this name as well, and neither is seen outside of its own. */
static int hidden(void) { return LIMIT; }

int start(void) { return hidden(); }

double mixed(signed char a, unsigned char b, short s, unsigned short u, long l, long long x, float f, double d) {
	return a + b + s + u + l + x + (double)f + d;
}
