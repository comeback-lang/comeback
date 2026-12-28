struct rgb { unsigned char r, g, b; };
struct bgr { unsigned char b, g, r; };
#ifdef BLUE_FIRST
typedef struct bgr pixel;
#else
typedef struct rgb pixel;
#endif
struct dot { short x, y; pixel of; };
