#ifndef WIRE_H
#define WIRE_H

#include <stdbool.h>
#include <stdint.h>

typedef union { void *ptr; int fd; uint32_t u32; uint64_t u64; } data_t;

// The way of `struct epoll_event` on x86-64.
struct __attribute__((packed)) event { uint32_t events; data_t data; };

enum mode { MODE_OFF, MODE_ON = 7 };
struct inner { int64_t at; char name[3]; };

struct __attribute__((packed)) record {
	char kind;
	short code;
	int count;
	double weight;
	const char *name;
	int rows[2][2];
	enum mode mode;
	int (*twice)(int);
	struct inner inner;
	bool set;
	uint64_t last;
};

// Its place in a struct is a multiple of 2, and that of its number is not one of 8.
#pragma pack(push, 2)
struct half { char kind; long long number; };
#pragma pack(pop)

struct record *record_new(void);
int record_right(const struct record *r);
struct event event_of(uint32_t events, int fd);
long long half_of(struct half h);
struct half half_with(long long number);
long record_size(void);

#endif
