#include "wire.h"

static struct record one;

static int twice(int n) { return n * 2; }

struct record *record_new(void) {
	one = (struct record){'r', -2, 1 << 20, 2.5, "named", {{1, 2}, {3, 4}}, MODE_ON, twice, {1LL << 40, "ab"}, true, 9};
	return &one;
}

int record_right(const struct record *r) {
	return r->kind == 's' && r->code == -3 && r->count == (1 << 20) + 1 && r->weight == 5 && r->name[0] == 'x' && r->rows[1][0] == 30 && r->mode == MODE_OFF &&
	       r->twice == 0 && r->inner.at == (1LL << 40) + 1 && r->inner.name[1] == 'z' && r->set && r->last == 10;
}

struct event event_of(uint32_t events, int fd) {
	struct event e = {events, {0}};
	e.data.fd = fd;
	return e;
}

long long half_of(struct half h) { return h.number + h.kind; }
struct half half_with(long long number) { return (struct half){1, number}; }
long record_size(void) { return sizeof(struct record); }
