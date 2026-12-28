#include "shared.h"

/* What others mean by `count` is kept out of this struct, and comes back behind it. */
#pragma push_macro("count")
#undef count
struct kept {
	int count;
	struct { int a, b; } in;
	struct point at;
	int third;
};
#pragma pop_macro("count")

/* Whoever writes `third` behind this means something else by it. */
#undef third
#define third at.y
