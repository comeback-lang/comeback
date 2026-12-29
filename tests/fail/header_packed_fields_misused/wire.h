#include <stdint.h>

typedef union { void *ptr; int fd; } data_t;
struct __attribute__((packed)) event { uint32_t events; data_t data; };
struct __attribute__((packed)) record { char kind; int count; double weight; const char *name; int rows[2]; data_t data; };

int take(int n);
int look(int *n);
