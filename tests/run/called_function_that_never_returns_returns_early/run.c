_Noreturn void app_fail(int);

int run(int n) {
	if (n > 1) {
		app_fail(n);
	}
	return n;
}
