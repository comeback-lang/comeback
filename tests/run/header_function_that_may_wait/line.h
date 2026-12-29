#ifndef LINE_H
#define LINE_H

struct line { int number; double sum; };

/* Waits until somebody says something. */
int line_wait(struct line *l, int most);

#endif
