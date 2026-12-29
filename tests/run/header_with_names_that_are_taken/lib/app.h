#ifndef APP_H
#define APP_H

struct page { int lines; int width; };

int range(int n);
int app_needed(int n);

static inline int app_near(int n) { return app_needed(n); }
static int app_kept(int *n) { return app_needed(*n); }

#endif
