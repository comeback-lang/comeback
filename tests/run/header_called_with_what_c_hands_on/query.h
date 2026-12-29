#pragma once

#include <stddef.h>

typedef int (*query_row)(void *data, int count, char **values, char **names);

int query(const char *text, query_row each, void *data, char **problem);
void query_forget(void *p);

struct query_session;
struct query_session *query_open(void (*closed)(void *), void *data);
void query_close(struct query_session *s);
