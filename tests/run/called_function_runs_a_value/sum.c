int app_step(void *data, int n);

int sum(int n, void *data) {
	int all = 0;
	for (int i = 0; i < n; i++) all += app_step(data, i);
	return all;
}
