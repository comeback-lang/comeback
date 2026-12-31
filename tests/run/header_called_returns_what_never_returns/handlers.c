#include "handlers.h"

void handlers_end_with(int kind, int code) {
	handlers_for(kind)(code);
}
