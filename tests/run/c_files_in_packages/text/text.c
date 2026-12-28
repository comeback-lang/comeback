#include <string.h>

const char *text_file(void) { return __FILE__; }

const char *text_date(void) { return __DATE__; }

size_t text_length(const char *text, size_t length) { return strnlen(text, length); }
