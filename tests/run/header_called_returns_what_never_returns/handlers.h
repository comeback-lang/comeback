#ifndef HANDLERS_H
#define HANDLERS_H

typedef void (*handlers_end)(int) __attribute__((noreturn));

/* The program has this function. */
handlers_end handlers_for(int kind);

/* Asks for the function of a kind, and calls it. */
void handlers_end_with(int kind, int code);

#endif
