struct small { long a; };
struct inner { short kind, third; };
struct item { int first, third, level, malloc, old, last; struct inner in; };

long digits(struct small s, struct item i) {
	return ((((((s.a * 10 + i.first) * 10 + i.third) * 10 + i.level) * 10 + i.malloc) * 10 + i.last) * 10 + i.in.kind) * 10 + i.in.third;
}

struct point { int x, y; };
struct kept { int count; struct { int a, b; } in; struct point at; int third; };

long digits_of(struct small s, struct kept k) {
	return (((((s.a * 10 + k.count) * 10 + k.in.a) * 10 + k.in.b) * 10 + k.at.x) * 10 + k.at.y) * 10 + k.third;
}

struct item made(struct small s) {
	struct item i = { s.a, s.a + 1, s.a + 2, s.a + 3, 0, s.a + 4, { s.a + 5, s.a + 6 } };
	return i;
}
