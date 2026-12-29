#pragma once

struct page {
	int number;
};

typedef struct {
	int (*visit)(double x, int n);
	int count;
} visits;

int struct_page(double number);
int app_level(double x);
#define app_level 3
int app_each(visits v);
_Bool app_even(int n);

struct tree {
	int (*first)(double x);
	int (*visit)(struct tree t);
};
int app_walk(struct tree t);

typedef struct {
	_Bool on[2];
	int n;
} state;
state app_state(int n);
_Bool (*app_test(int n))(int n);
static inline int app_inner(void) {
	extern int first(int n), app_work(double x);
	return first(1) + app_work(1);
}
int app_run(struct page *p, int level);
