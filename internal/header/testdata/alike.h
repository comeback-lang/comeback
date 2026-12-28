// int64 of_int64 uint8 of_uint8 main TB CB MA type_ of_digit of_sign at8 of_at8 pair8 v2 of_v2 wide_t of_wide struct_wide status describe
// Names that mean something in comeback, names that a program writes alike, and names that it cannot write.
typedef struct { int a, b; } int64 __attribute__((aligned(16)));
int64 *of_int64(void);
typedef enum : unsigned char { OFF, ON } uint8 __attribute__((aligned(4)));
void of_uint8(uint8 *p);
typedef struct { char c; } main __attribute__((aligned(2)));
typedef enum { TA = 1, TB } type; typedef struct { int n; } type_;
typedef enum { CA = 700 } enum_color; enum color : unsigned char { CB = 8 };
typedef enum { MA = 300, MB } mode; enum small : unsigned char { SA };
#define mode enum small
typedef struct { int x; } ٣t; void of_digit(٣t *p);
typedef struct { int x; } $; void of_sign($ *p);
typedef struct { int a, b; } pair8 __attribute__((aligned(8))), *at8;
void of_at8(at8 p, pair8 *q);
typedef struct { double x, y; } v2 __attribute__((aligned(16)));
v2 *of_v2(void);
struct wide { _Alignas(16) char b[16]; }; typedef struct wide wide_t __attribute__((aligned(32)));
void of_wide(struct wide *p, wide_t *q);
enum status : int; int describe(enum status s);
