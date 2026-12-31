#ifndef STEPS_H
#define STEPS_H

typedef void (*steps_step)(int);
typedef void (*steps_fail)(int) __attribute__((noreturn));

/* Calls step for each number below n. */
void steps_each(int n, steps_step step);

/* Does the same, and calls fail for the first number that is more than most. */
void steps_most(int n, int most, steps_step step, steps_fail fail);

#endif
