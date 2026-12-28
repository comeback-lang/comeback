#include <stdarg.h>

double sum_of(int count, ...) {
	va_list rest;
	double sum = 0;
	va_start(rest, count);
	for (int i = 0; i < count; i++)
		sum += va_arg(rest, double);
	va_end(rest);
	return sum;
}

double passed_on(double (*to)(int, ...), int count, ...) {
	va_list rest;
	double each[2] = { 0, 0 };
	va_start(rest, count);
	for (int i = 0; i < count && i < 2; i++)
		each[i] = va_arg(rest, double);
	va_end(rest);
	return to(2, each[0], each[1]);
}

long long widest(int count, ...) {
	va_list rest;
	long long most = 0;
	va_start(rest, count);
	for (int i = 0; i < count; i++) {
		long long n = va_arg(rest, long long);
		most = n > most ? n : most;
	}
	va_end(rest);
	return most;
}
