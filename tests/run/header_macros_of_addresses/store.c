#include "store.h"

static int page;

static int kept;

int keep(void *what, destructor done) {
	if (done == STORE_STATIC) {
		return 1;
	}
	if (done == STORE_TRANSIENT) {
		return 2;
	}
	kept = 3;
	done(what);
	return kept;
}

void *map_page(int length) {
	return length > 0 ? (void *)&page : MAP_FAILED;
}

int is_default(struct page *p) {
	return p == DEFAULT_PAGE;
}
