#include "shapes.h"
#include <stdlib.h>

struct book {
	int count;
	shape all[8];
};

extern inline double half(double n);

double shape_area(const shape *s) { return s->size * s->size; }

int shape_move(shape *restrict s, int dx, int dy) {
	s->at.x += dx;
	s->at.y += dy;
	return s->at.x + s->at.y;
}

bool shape_named(const shape *s) { return s->name != NULL; }
enum color shape_color(int n) { return n == 1 ? GREEN : BLUE; }
size shape_size(double of) { return of < 1 ? SMALL : LARGE; }
const char *shape_name(const shape *s) { return s->name; }
int(shape_code)(const shape *s, size_t i) { return s->code[i]; }

book *book_open(void) { return calloc(1, sizeof(book)); }

int book_add(book *b, const shape *s) {
	b->all[b->count] = *s;
	b->all[b->count].flags = 7;
	return ++b->count;
}

int book_count(const book *b) { return b->count; }

int book_each(book *b, visit f, void *with) {
	int sum = 0;
	for (int i = 0; i < b->count; i++) sum += f(with, &b->all[i]);
	return sum;
}

void book_close(book *b) { free(b); }

int visit_code(void *with, const shape *s) { return *(int *)with * s->code[0]; }
visit visitor(void) { return visit_code; }
