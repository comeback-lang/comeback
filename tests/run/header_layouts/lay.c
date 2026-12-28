#include "lay.h"
#include <stdlib.h>
struct flexible *make_flexible(int n) {
	struct flexible *f = malloc(sizeof *f + 8);
	f->n = n;
	f->data[0] = 65;
	return f;
}
char *data_of(struct flexible *f) { return f->data; }
void free_flexible(struct flexible *f) { free(f); }

int check_plain(plain *v) { return v->a == 1 && v->b == 2.5 && v->c == 3; }
int check_packed(struct packed *v) { return v->a == 1 && v->c == 3 && sizeof *v == 15; }
int check_aligned8(struct aligned8 *v) { return v->a == 1 && v->b == 2 && (size_t)v % 8 == 0; }
int check_field_aligned(struct field_aligned *v) { return v->a == 1 && v->b == 2 && v->c == 3; }
int check_bits(struct bits *v) { v->a = 1; v->b = 2; return v->c == 3 && v->d == 4; }
int check_union(struct holds_union *v) { v->u.i = 7; return v->tag == 1 && v->end == 2; }
int check_anon(struct holds_anon *v) { v->i = 7; return v->tag == 1 && v->x == 2 && v->y == 3 && v->end == 4; }
int check_nested(struct nested *v) { return v->p.a == 1 && v->b.c == 2 && v->q[2].b == 3.5 && v->in.n == 4; }
int check_grid(struct grid *v) { return v->g[1][2] == 5 && v->on && !v->call && !v->r; }
int check_pack2(struct pack2 *v) { return v->a == 1 && v->b == 0; }
int check_tail(struct in_tail *v) { return v->t.a == 1 && v->t.b == 2 && v->c == 3; }
int check_arrays(uses_arr *v) { return v->a[3] == 4 && !v->pa; }
int check_holds_packal(struct holds_packal *v) { return v->x == 1 && v->p.a == 2 && v->p.c == 3; }
int check_atomic(struct has_atomic *v) { return v->k == 3 && v->plain == 4; }
int check_frame(struct frame *v) {
	v->at[0] = v->at[1] = 0;
	return v->port == 1 && v->m.b[5] == 2 && v->m.kind == 0x0303 && (size_t)v % _Alignof(struct frame) == 0;
}
int check_rows(struct rows *v) {
	return v->first == 1 && v->number[0] == 0 && v->number[2] == 0x01010101 && v->grid[1][0] == 0 && ((char *)&v->grid[1][1])[7] == 2;
}
far_int *odd_int(int n) {
	static char room[8];
	far_int *p = (far_int *)(room + 1);
	*p = n;
	return p;
}
int read_odd(const far_int *n) { return *n; }
int check_number(union u8 *v) { return v->s == 0x4142 || v->s == 0x4241; }
