#ifndef TWO_H
#define TWO_H

typedef void (*two_end)(int) __attribute__((noreturn));

struct two_ops {
	void (*step)(int);
	two_end fail;
	two_end list[3];
	void (*after)(int);
};

void two_plain(void (*f)(int));
int two_other(void (*f)(int));

two_end *two_slot(int n);
int two_slots(void);
int two_listed(const struct two_ops *o);
int two_long(two_end f);

// comeback has no such type of a function, so the pointer is a raw one there.
int two_odd(void (*fail)(int, long double) __attribute__((noreturn)));

typedef int (*two_far)(int, long double) __attribute__((noreturn));

struct two_far_ops {
	int (*step)(int, long double);
	two_far fail;
};

two_far *two_far_slot(void);
int two_far_listed(const struct two_far_ops *o);

// What C has, under the type of each.
two_end two_now(void);
void (*two_now_long(void))(long);
void *two_now_raw(void);
int *two_now_int(void);

// Any function of the library, which the caller converts to its own type.
typedef void (*two_entry)(two_end);
two_entry two_look(void);
two_entry *two_table(void);

// A window of the library, by its number.
int *two_window(int n);

// The program declares these by hand. The macro has the name of the first one, and leads to the second.
int two_hand(two_end f);
int two_newer(void (*f)(int));
#define two_hand two_newer

#endif
