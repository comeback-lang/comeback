#pragma once

// A struct whose function takes such a struct, and two that name each other.
struct visitor {
	int (*visit)(struct visitor v, int n);
	int count;
};

struct second;
struct first {
	int (*next)(struct second s);
	int number;
};
struct second {
	int (*back)(struct first f);
	int number;
};

int app_each(struct visitor v);
int app_pass(struct first f);
_Bool app_even(int n);
int app_run(void);
