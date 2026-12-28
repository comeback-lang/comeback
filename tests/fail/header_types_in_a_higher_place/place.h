typedef struct { double x, y; } v2 __attribute__((aligned(16)));
typedef struct { int a, b; } int64 __attribute__((aligned(16)));
typedef struct { char c; } main __attribute__((aligned(2)));
v2 *v2_of(int number);
int64 *int64_of(int number);
