#ifndef POOL_H
#define POOL_H

struct page {
    int number;
};

// Hands n pages over, one after another, and forgets them. The function gives each back with page_free.
void pages(int n, int (*take)(struct page *, void *), void *data);

void page_free(struct page *p);

// How many pages are out.
int pages_out(void);

// Hands a number over that was opened for the function, which closes it.
void opened(void (*take)(int));

int closed_last(void);

void shut(int number);

#endif
