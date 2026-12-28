#include "calc.h"

static int hidden(int n) { return n; }

int calc_area(int width, int height) {
	calc_count++;
	return hidden(width) * height;
}
