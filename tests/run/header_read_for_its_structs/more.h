struct more { long n, m; };

/* What a program needs a word of its own for, where it is compiled. */
static inline void rests(void) { __asm__("nop"); }

static inline int jumps(int n) {
	static void *const to[] = { &&first, &&second };
	goto *to[n];
first:
	return 1;
second:
	return 2;
}
