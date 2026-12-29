#pragma once

typedef struct {
	int kind;
	union {
		int key;
		float x;
	} u;
} app_event;

typedef struct {
	unsigned small : 3;
	unsigned large : 13;
	int rest;
} app_flags;

typedef struct {
	int count;
	int items[];
} app_list;

int app_visit(const app_event *e);
int app_rest(const app_flags *f, app_event **events);
app_list *app_sum(app_list *list, void (*with)(app_event e));
int app_run(void);
