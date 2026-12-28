#include <stddef.h>

static _Alignas(16) char pool[1 << 16];

/* Every allocation of the program would get the same memory. */
void *malloc(size_t size) {
	return pool;
}

void _Unwind_Resume(void *exception) {
}

void _start(void) {
}

double floor(double x) {
	return x;
}

int twice(int n) {
	return 2 * n;
}
