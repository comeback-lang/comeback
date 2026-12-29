#pragma once

#define SECOND 2

int app_set(_Bool on);
_Bool app_on(int n);
int app_each(int (*visit)(double x));
_Bool app_kind(int n);

typedef struct {
	unsigned char on[4];
	int n;
} state;
state app_state(int n);
int app_put(state s);

struct first {
	int (*visit)(double x);
};
struct second {
	struct first a[2];
	int n;
};
struct third {
	int n;
	struct second a;
};
struct fourth {
	struct third a;
};
int app_deep(struct fourth f);

struct wide {
	struct first a;
	struct second b;
	unsigned char c;
};
int app_wide(struct wide (*made)(struct fourth f));

struct point {
	double x, y;
};
struct line {
	int n;
	struct point from;
};
int app_line(struct line l);
int app_point(struct point p);
