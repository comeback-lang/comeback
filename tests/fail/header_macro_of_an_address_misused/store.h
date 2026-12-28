typedef void (*destructor)(void *);
#define TRANSIENT ((destructor)-1)
#define MAP_FAILED ((void *)-1)
extern int count;
#define COUNT_AT (&count)
#define PLACE __FILE__
#define STAMP "made on " __DATE__
