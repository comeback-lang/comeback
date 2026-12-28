#include "shared.h"
struct small { long a; };

/* Each of these is a macro where the headers behind this one are read. */
#define third renamed
#define kind another_kind
#define level(n) (n)
#define count amount
#define x across
#define in inner_of
