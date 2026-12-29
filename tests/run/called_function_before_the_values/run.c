int app_plain(int);
int app_limit(int);

int run(int n) {
	int r = app_plain(n);
	return n > 100 ? r + app_limit(0) : r;
}
