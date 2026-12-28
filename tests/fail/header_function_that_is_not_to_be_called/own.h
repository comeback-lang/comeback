struct pair { int a, b; };
int sum(struct pair p);
int total(struct pair p) __attribute__((error("take `sum`, which counts both")));
static inline int twice(int n) { struct pair p = {n, n}; return total(p); }
