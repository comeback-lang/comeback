__attribute__((weak)) int extra(void) { return 1; }

__attribute__((weak)) int fallback(void) { return 7; }

int größe(int n) { return 2 * n + extra(); }
