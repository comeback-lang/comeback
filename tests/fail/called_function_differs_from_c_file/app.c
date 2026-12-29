typedef struct {
	float x, y;
} point;

int app_level(int level);
point app_turn(point p);

int app_run(void) {
	point p = {1, 2};
	return app_level(3) + (int)app_turn(p).x;
}
