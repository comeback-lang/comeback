#include "app.h"

#include <stdlib.h>

int app_run(void) {
	app_event e = {40, {2}}, *one = &e;
	app_flags f = {1, 2, 300};
	app_list *list = malloc(sizeof(app_list) + 2 * sizeof(int));
	list->count = 2;
	list->items[0] = 4000;
	list->items[1] = 1;
	int sum = app_visit(&e) + app_rest(&f, &one) + app_sum(list, 0)->items[0];
	free(list);
	return sum;
}
