#ifndef SCALE
#define SCALE 1
#endif
struct item {
	float weight;
#ifdef WITH_ID
	int id;
#endif
	double size;
};
struct bound { int limit; };
static inline int scaled(int x) { return x * SCALE; }
static inline int scaled_bound(struct bound b) { return b.limit * SCALE; }
