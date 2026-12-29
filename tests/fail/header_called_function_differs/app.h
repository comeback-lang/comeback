#pragma once

typedef struct {
	double x, y;
} point;

void app_note(int level, const char *text);
point app_turn(point p, int times);
int app_run(void);
int app_each(int (*visit)(double x, int n), int count);
void (*app_choose(int n))(int, void (*)(int));
