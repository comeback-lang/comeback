/* This header has its own meaning of `kind`, and none of `third`, which it knows nothing of. */
#undef kind
struct inner { short kind, third; };
struct item {
	int first;
	int third;
	int level;
	int malloc;
	int old __attribute__((unavailable("nobody is to use it")));
	int last;
	struct inner in;
};

/* Whoever reads the struct behind this gets something else for its last field, and may not say `malloc`. */
#define last first
#pragma GCC poison malloc free
