void *own(unsigned long n, unsigned long size) __asm__("calloc@@V2");
void *own(unsigned long n, unsigned long size) { return 0; }

int twice(int n) { return 2 * n; }
