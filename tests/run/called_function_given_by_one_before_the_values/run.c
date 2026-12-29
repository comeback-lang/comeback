typedef int each(int);

each *app_step(void);

int run(int n) {
	return app_step()(n);
}
