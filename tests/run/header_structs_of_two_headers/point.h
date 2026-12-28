struct point { int x, y; };
struct pair { int first, second; };
static inline struct point flipped(struct point p) { return (struct point){ p.y, p.x }; }

// Two functions of the header are one function of the library.
#define NAME_OF(prefix, name) TEXT_OF(prefix) name
#define TEXT_OF(prefix) #prefix
int of_point(struct point p) __asm__(NAME_OF(__USER_LABEL_PREFIX__, "sum_of_two"));
int of_pair(struct pair p) __asm__(NAME_OF(__USER_LABEL_PREFIX__, "sum_of_two"));

// What a header leaves open at its end changes nothing for the declarations of a program.
#define double float
#define cb_v 1
#pragma pack(1)
