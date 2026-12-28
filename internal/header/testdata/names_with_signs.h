// use use2 use3 use4 use5 use6 use7 useb struct_blank same_blank
// Without the sign that comeback cannot write, a name may be the one of another type.
typedef __INT64_TYPE__ int64_t; typedef __UINT8_TYPE__ uint8_t;
typedef struct { int x; } $int64; void use($int64 *p, int64_t v);
typedef struct { int x; } $type; void use2($type *p);
typedef struct { int x; } _; void use3(_ *p);
typedef struct { int x; } bool$; void use4(bool$ *p, _Bool b);
typedef struct { int x; } c$; void use5(c$ *p, int b);
typedef enum { QA } uint8$; void use6(uint8$ p, uint8_t b);
typedef struct { int x; } $main; void use7($main *p);
typedef struct { int x[4]; } uint8$b; void useb(uint8$b *p);
struct blank { int _; int n; }; void same_blank(struct blank *_);
