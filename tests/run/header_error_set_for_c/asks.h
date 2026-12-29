#ifndef ASKS_H
#define ASKS_H

// Has the number 7 as that of the last error, calls the function, and returns the number that stands there afterwards.
int asks(int (*what)(int), int n);

// The same with a function that returns nothing.
int asks_plainly(void (*what)(void));

#endif
