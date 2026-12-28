struct small { long a; };
static inline double both(struct small s) { return -s.a; }
static inline double alone(int n) { return -n; }
static inline long taken(struct small s) { return s.a; }

extern int started;
static __attribute__((constructor)) void starts(void) { started++; }

__attribute__((weak)) int number = 9;
static inline int shared_number(void) { return number; }
