#pragma once

typedef int app_visit(int n);

app_visit app_first __attribute__((unavailable));
int app_run(void), app_second(int n) __attribute__((unavailable));

static inline int app_twice(int n) {
	extern int app_work(double x);
	return app_work(n) + app_work(n);
}
