// A macro of this header changes what the other header says, where that one is read behind it.
#define WITH_ID
#define SCALE 100
#define limit 7
struct small { long a; };
static inline int taken(struct small s) { return s.a; }
