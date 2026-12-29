int run(int (*f)(int), int n) {
	return f(n) + 1;
}
