#ifndef WAYS_H
#define WAYS_H

typedef void (*way_end)(int) __attribute__((noreturn));

__attribute__((noreturn)) void way_stop(int n);

struct way_ops {
	int most;
	void (*step)(int);
	way_end fail;
	way_end list[2];
	struct {
		way_end last;
	} in;
};

struct __attribute__((packed)) way_packed {
	char n;
	way_end fail;
};

// This one is a function of the program.
way_end way_pick(int n);

void way_plain(void (*f)(int));
int way_other(void (*f)(int));

int way_param(way_end f, void (*g)(int));
int way_both(__typeof__(way_stop) *f, __typeof__(way_stop) *g);
way_end *way_slot(void);
int way_filled(void (*fill)(struct way_ops *o));
int way_picked(int n);
int way_mixed(const struct way_ops *o);
int way_far(const struct way_packed *p);

// This is a macro with the name of a field, which stands behind the struct.
#define fail(n) way_stop(n)

#endif
