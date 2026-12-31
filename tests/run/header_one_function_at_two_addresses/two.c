#include "two.h"
#include <stdint.h>

#undef two_hand

static void (*plain)(int);
static two_end slots[4];

void two_plain(void (*f)(int)) { plain = f; }
int two_other(void (*f)(int)) { return f != plain; }

two_end *two_slot(int n) { return &slots[n]; }
int two_slots(void) { return two_other(slots[0]) * 1000 + two_other(slots[1]) * 100 + two_other(slots[2]) * 10 + two_other(slots[3]); }
int two_listed(const struct two_ops *o) { return two_other(o->fail) * 1000 + two_other(o->list[0]) * 100 + two_other(o->list[1]) * 10 + two_other(o->list[2]); }
int two_long(two_end f) { return two_other(f); }
int two_odd(void (*fail)(int, long double) __attribute__((noreturn))) { return two_other((void (*)(int))fail); }
static two_far far_slot;
two_far *two_far_slot(void) { return &far_slot; }
int two_far_listed(const struct two_far_ops *o) { return two_other((void (*)(int))o->step) * 100 + two_other((void (*)(int))o->fail) * 10 + two_other((void (*)(int))far_slot); }

two_end two_now(void) { return slots[0]; }
void (*two_now_long(void))(long) { return (void (*)(long))slots[0]; }
void *two_now_raw(void) { return (void *)slots[0]; }
int *two_now_int(void) { return (int *)(void *)slots[0]; }
static two_entry table[1];
two_entry two_look(void) { return (two_entry)(void *)two_other; }
two_entry *two_table(void) { table[0] = two_look(); return table; }
int *two_window(int n) { return (int *)(intptr_t)n; }

int two_hand(two_end f) { return two_other(f); }
int two_newer(void (*f)(int)) { return two_other(f); }
