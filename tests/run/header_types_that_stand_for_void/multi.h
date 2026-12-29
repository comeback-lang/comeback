#ifndef MULTI_H
#define MULTI_H

#include "easy.h"

typedef void Multi;

Multi *multi_new(void);
int multi_add(Multi *m, Easy *e);
void multi_free(Multi *m);

#endif
