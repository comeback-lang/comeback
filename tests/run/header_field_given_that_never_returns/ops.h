#ifndef OPS_H
#define OPS_H

struct ops {
	int most;
	void (*step)(int);
	void (*fail)(int) __attribute__((noreturn));
};

void ops_run(const struct ops *o, int n);

#endif
