#include "shapes.h"

int shapes_run(void) {
	shape s = {3, 4};
	app_note("area", (int)app_area(s));
	int n = 0;
	for (int i = 0; i < 300; i += 100) {
		n += app_wants(i == 0 ? LOW : HIGH, (unsigned char)i) ? 1 : 10;
	}
	return n;
}
