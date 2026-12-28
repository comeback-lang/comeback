typedef struct { float red, green, blue; } colour;
static inline float brightest(colour c) {
	float most = c.red > c.green ? c.red : c.green;
	return most > c.blue ? most : c.blue;
}
