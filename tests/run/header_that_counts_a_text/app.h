#pragma once

#include <string.h>

// C wants a constant in each of these places, and takes the length of a text for one.
#define APP_NAME "comeback"

static const size_t app_length = strlen(APP_NAME);

static inline size_t app_count(void) {
	return app_length;
}

typedef struct {
	char name[strlen(APP_NAME) + 1];
	int more;
} app_entry;

static inline int app_kind(size_t n) {
	switch (n) {
	case strlen(APP_NAME):
		return 1;
	}
	return 0;
}
