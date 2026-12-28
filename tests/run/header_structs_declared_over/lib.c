#include "lib.h"

struct both { struct entry e; struct gaps g; };

struct entry entry_of(char kind, int number, double weight) { return (struct entry){ kind, number, weight }; }
int number_of(struct entry e) { return e.number * 10 + (int)e.weight; }
struct gaps gaps_of(int first, float last) { return (struct gaps){ first, last }; }
struct tail tail_of(short a, short b) { return (struct tail){ a, b }; }
int sum_of(struct gaps g, struct tail t) { return g.first * 100 + (int)g.last * 10 + t.b - t.a; }

struct entry next_entry(struct entry e) {
	e.number++;
	e.weight *= 2;
	return e;
}
struct gaps turned(struct gaps g) { return (struct gaps){ (int)g.last, (float)g.first }; }
struct tail exchanged(struct tail t) { return (struct tail){ t.b, t.a }; }
struct entry marked(int k, struct entry e) { return (struct entry){ e.kind + k, e.number + k, e.weight + k }; }
struct both of_both(struct both b) {
	b.e.number += b.g.first;
	b.g.last++;
	return b;
}
