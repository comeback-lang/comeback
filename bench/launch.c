// launch runs a program with all that it prints written to a file, for at most 300 seconds, and prints on
// one line: its exit status, its wall time and its processor time in seconds, its peak resident
// memory in KB, and the instructions and the cycles of the program itself, without the kernel's. A
// count that this system does not give is -1. It is a program of C because the peak of a child is
// never below that of the process that started it, and this one is small.
//
//	launch OUTPUT PROGRAM [ARGUMENTS]
#include <fcntl.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/resource.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#ifdef __linux__
#include <linux/perf_event.h>
#include <sys/syscall.h>

// counts begins when the child runs the program, and holds all of its threads.
static int counts(pid_t child, uint64_t what) {
	struct perf_event_attr asked;
	memset(&asked, 0, sizeof asked);
	asked.type = PERF_TYPE_HARDWARE;
	asked.size = sizeof asked;
	asked.config = what;
	asked.disabled = 1;
	asked.inherit = 1;
	asked.enable_on_exec = 1;
	asked.exclude_kernel = 1;
	asked.exclude_hv = 1;
	asked.read_format = PERF_FORMAT_TOTAL_TIME_ENABLED | PERF_FORMAT_TOTAL_TIME_RUNNING;
	return (int)syscall(SYS_perf_event_open, &asked, child, -1, -1, PERF_FLAG_FD_CLOEXEC);
}

// counted returns the count, or -1 where the processor did not count all of the time.
static long long counted(int fd) {
	uint64_t got[3];
	if (fd < 0 || read(fd, got, sizeof got) != sizeof got || got[1] == 0 || got[1] != got[2]) return -1;
	return (long long)got[0];
}
#else
#define PERF_COUNT_HW_INSTRUCTIONS 0
#define PERF_COUNT_HW_CPU_CYCLES 0
static int counts(pid_t child, uint64_t what) { return (void)child, (void)what, -1; }
static long long counted(int fd) { return (void)fd, -1; }
#endif

int main(int argc, char **argv) {
	if (argc < 3) return 2;
	int go[2];
	if (pipe(go) != 0) return 2;
	struct timespec from, to;
	pid_t child = fork();
	if (child < 0) return 2;
	if (child == 0) {
		char ready;
		close(go[1]);
		if (read(go[0], &ready, 1) != 1) _exit(127);
		close(go[0]);
		alarm(300);
		int out = open(argv[1], O_WRONLY | O_CREAT | O_TRUNC, 0644);
		if (out < 0 || dup2(out, 1) < 0 || dup2(out, 2) < 0) _exit(127);
		close(out);
		execv(argv[2], argv + 2);
		_exit(127);
	}
	int instructions = counts(child, PERF_COUNT_HW_INSTRUCTIONS), cycles = counts(child, PERF_COUNT_HW_CPU_CYCLES);
	close(go[0]);
	clock_gettime(CLOCK_MONOTONIC, &from);
	if (write(go[1], "x", 1) != 1) return 2;
	int status;
	struct rusage used;
	if (wait4(child, &status, 0, &used) != child) return 2;
	clock_gettime(CLOCK_MONOTONIC, &to);
	long peak = used.ru_maxrss;
#ifdef __APPLE__
	peak /= 1024;
#endif
	double wall = (double)(to.tv_sec - from.tv_sec) + (double)(to.tv_nsec - from.tv_nsec) / 1e9;
	double cpu = (double)(used.ru_utime.tv_sec + used.ru_stime.tv_sec) + (double)(used.ru_utime.tv_usec + used.ru_stime.tv_usec) / 1e6;
	int code = WIFEXITED(status) ? WEXITSTATUS(status) : 128 + WTERMSIG(status);
	printf("%d %.6f %.6f %ld %lld %lld\n", code, wall, cpu, peak, counted(instructions), counted(cycles));
	return 0;
}
