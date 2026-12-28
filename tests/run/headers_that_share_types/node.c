#include "more.h"
#include <stdlib.h>
struct node { pt p; };
node *node_new(const pt *p) {
	node *n = malloc(sizeof *n);
	n->p = *p;
	return n;
}
void node_free(node *n) { free(n); }
int node_use(const pt *p, node *n) { return p->x * 10 + n->p.y; }
int wide_sum(const struct wide *w) { return w->a.x + w->b.y; }
