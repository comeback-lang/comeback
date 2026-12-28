#include "ops.h"

#include <stddef.h>
#include <stdio.h>

static int add(int a, int b) { return a + b; }
static int sub(int a, int b) { return a - b; }

static void note(const char *what, int n) {
	printf("%s %d\n", what, n);
	fflush(stdout);
}

static const struct ops plain = {"plain", add, sub, note};
static const struct ops crossed = {"crossed", sub, add, NULL};

const struct ops *ops_of(int which) { return which == 0 ? &plain : which == 1 ? &crossed : NULL; }

binary op_named(char name) { return name == '+' ? add : name == '-' ? sub : NULL; }

int fold(binary f, const int *values, int count, int start) {
	for (int i = 0; i < count; i++)
		start = f(start, values[i]);
	return start;
}

/* Every width that a processor may pass in its own way. */
static signed char narrow(signed char a, unsigned char b, short c, unsigned short d) { return (signed char)(a + b + c + d); }
static unsigned short widened(signed char a, short b) { return (unsigned short)(a + b); }
static float single(float a, double b, long long c, uint8_t d) { return a + (float)b + (float)c + (float)d; }
static bool more(int a, int b, int c, int d, int e, int f, int g, int h, int i, int j) { return a + b + c + d + e < f + g + h + i + j; }

typedef signed char (*narrow_t)(signed char, unsigned char, short, unsigned short);
typedef unsigned short (*widened_t)(signed char, short);
typedef float (*single_t)(float, double, long long, uint8_t);
typedef bool (*more_t)(int, int, int, int, int, int, int, int, int, int);

narrow_t get_narrow(void) { return narrow; }
widened_t get_widened(void) { return widened; }
single_t get_single(void) { return single; }
more_t get_more(void) { return more; }
