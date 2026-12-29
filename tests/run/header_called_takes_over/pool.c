#include "pool.h"

#include <stdlib.h>

static int out, last;

void pages(int n, int (*take)(struct page *, void *), void *data) {
    for (int i = 0; i < n; i++) {
        struct page *p = malloc(sizeof *p);
        p->number = i;
        out++;
        if (take(p, data) != 0) {
            return;
        }
    }
}

void page_free(struct page *p) {
    out--;
    free(p);
}

int pages_out(void) { return out; }

void opened(void (*take)(int)) {
    take(40);
    take(41);
}

int closed_last(void) { return last; }

void shut(int number) { last = number; }
