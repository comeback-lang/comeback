#include <stdarg.h>
#include <stdbool.h>

typedef struct { double x, y; } vec;
struct big { vec at; char name[5]; bool tag; struct big *next; vec (*call)(vec, int); };
struct small { unsigned char b[3]; };
struct shape { vec center; float size; };
struct pair { short first, second; };

vec turned(vec v, int by) { return (vec){ -v.y * by, v.x * by }; }

struct big grown(struct big b, struct small s, float half) {
	b.at.x += half;
	b.at.y += s.b[2];
	b.name[4] = s.b[0] + b.name[1];
	b.tag = !b.tag;
	return b;
}

int small(struct small s) { return s.b[0] * 100 + s.b[1] * 10 + s.b[2]; }

double mixed(vec v, int count, ...) {
	va_list rest;
	va_start(rest, count);
	double sum = v.x * 1000 + v.y;
	sum += va_arg(rest, int);
	sum += va_arg(rest, double);
	sum += va_arg(rest, long long);
	va_end(rest);
	return sum;
}

struct shape larger(struct shape s, void *by) {
	s.center.x += *(double *)by;
	s.size *= 2;
	return s;
}

struct shape each(int n, struct shape (*call)(struct shape, void *), void *with, struct shape from) {
	for (int i = 0; i < n; i++)
		from = call(from, with);
	return from;
}

struct pair swapped(struct pair p) { return (struct pair){ p.second, p.first }; }
