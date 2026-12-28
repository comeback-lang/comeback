#include <stdbool.h>
#include <string.h>

bool both(bool a, bool b) { return a && b; }

// The compiler of C counts on 0 or 1 here.
int priced(bool a) {
	static const int prices[2] = {10, 20};
	return prices[a];
}

struct state { int n; bool on; bool off; };

// A byte that is neither 0 nor 1, as a file or another program may leave it.
void spoil(struct state *s) {
	unsigned char two = 2;
	memcpy(&s->on, &two, 1);
	s->off = false;
	s->n = 7;
}
