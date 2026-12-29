int count_times(int n, int (*each)(int)) {
	int sum = 0;
	for (int i = 1; i <= n; i++) {
		sum += each(i);
	}
	return sum;
}
