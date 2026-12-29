#include "multi.h"

#include <stdlib.h>

struct easy {
    int number;
};

Easy *easy_new(int number) {
    struct easy *e = malloc(sizeof *e);
    e->number = number;
    return e;
}

int easy_number(const Easy *e) { return ((const struct easy *)e)->number; }

int simple_number(Simple *s) { return easy_number(s) + 1000; }

int easy_open(Easy **into, int number) {
    *into = easy_new(number);
    return 0;
}

GLvoid easy_free(Easy *e) { free(e); }

int easy_each(int (*what)(Easy *e, void *data), void *data) {
    int sum = 0;
    for (int i = 1; i <= 3; i++) {
        struct easy e = {i};
        sum += what(&e, data);
    }
    return sum;
}

const GLvoid *easy_bytes(const GLvoid *from, long skipped) { return (const char *)from + skipped; }

struct job easy_job(Easy *e) {
    struct job j = {e, e};
    return j;
}

int easy_signs(sys$easy *a, _ *b) { return a == b; }

Multi *multi_new(void) { return calloc(1, sizeof(int)); }

int multi_add(Multi *m, Easy *e) { return *(int *)m += easy_number(e); }

void multi_free(Multi *m) { free(m); }
