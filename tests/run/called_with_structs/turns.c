#include <stdint.h>
struct point { double x, y; };
struct small { signed char a; short b; };
struct mixed { float f; int n; double d; };
struct big { long v[7]; };
struct flags { _Bool on; int n; };
struct point turn(struct point p, int n);
struct big grown(struct big b, struct small s, int by);
int scaled(int a, struct mixed m, float f, struct point p, struct small s, struct big b, char c) ;
struct point walk(struct point (*step)(struct point, int), int times) {
	struct point p = {1, 2};
	for (int i = 0; i < times; i++) p = step(p, i);
	return p;
}
struct point turns(int times) {
	struct point p = {1, 2};
	for (int i = 0; i < times; i++) p = turn(p, i);
	return p;
}
long sum(int by) {
	struct big b = {{1, 2, 3, 4, 5, 6, 7}};
	struct small s = {3, 4};
	b = grown(b, s, by);
	long n = 0;
	for (int i = 0; i < 7; i++) n += b.v[i];
	return n + s.a + s.b;
}
int all(void) {
	struct mixed m = {1.5f, 2, 3.5};
	struct point p = {10, 20};
	struct small s = {-1, -2};
	struct big b = {{7, 6, 5, 4, 3, 2, 1}};
	return scaled(100, m, 0.5f, p, s, b, 'c');
}
struct flags flip(struct flags (*f)(struct flags)) {
	struct flags x = {1, 41};
	return f(x);
}
