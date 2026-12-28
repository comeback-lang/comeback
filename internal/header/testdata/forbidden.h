// WHEN works SIZE
// A header may forbid every use of a word behind it.
#define WHEN "at " __DATE__
int works(int a);
#define SIZE 4
#pragma GCC poison __DATE__ __COUNTER__
