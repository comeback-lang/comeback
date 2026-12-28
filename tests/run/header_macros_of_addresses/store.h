// The macros of this header stand for addresses that are numbers, in the forms that SQLite and `mmap` have.
typedef void (*destructor)(void *);

#define STORE_STATIC ((destructor)0)
#define STORE_TRANSIENT ((destructor)-1)
#define MAP_FAILED ((void *)-1)
#define NOTHING ((void *)0)
#define LAST_TEXT ((const char *)-2)

struct page { int number; };
#define DEFAULT_PAGE ((struct page *)16)
#define FIRST_PAGE DEFAULT_PAGE

int keep(void *what, destructor done);
void *map_page(int length);
int is_default(struct page *p);
