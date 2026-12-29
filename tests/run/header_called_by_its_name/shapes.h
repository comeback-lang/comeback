#pragma once

#include <stdbool.h>

typedef struct {
	double width, height;
} shape;

typedef enum { LOW = 1, HIGH } level;

// What the program defines.
double app_area(shape s);
bool app_wants(level at, unsigned char part);
void app_note(const char *text, int n);

int shapes_run(void);
