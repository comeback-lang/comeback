#include <stdbool.h>
#include <stdint.h>

typedef int (*binary)(int, int);

struct ops {
	const char *name;
	binary add;
	binary sub;
	void (*note)(const char *, int);
};

const struct ops *ops_of(int which);
binary op_named(char name);
int fold(binary f, const int *values, int count, int start);
