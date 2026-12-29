#include "query.h"

#include <errno.h>
#include <stdlib.h>
#include <string.h>

int query(const char *text, query_row each, void *data, char **problem) {
	char *names[] = {"name", "years"};
	char *rows[][2] = {{"Ada", "36"}, {"Grace", NULL}, {"Barbara", "28"}};
	for (int i = 0; i < 3; i++) {
		errno = 100 + i;
		int refused = each(data, 2, rows[i], names);
		if (errno != 100 + i) abort();
		if (refused != 0) {
			*problem = malloc(strlen(text) + 10);
			strcpy(*problem, "refused: ");
			strcat(*problem, text);
			errno = refused;
			return 4;
		}
	}
	return 0;
}

void query_forget(void *p) {
	free(p);
}

struct query_session {
	void (*closed)(void *);
	void *data;
};

struct query_session *query_open(void (*closed)(void *), void *data) {
	struct query_session *s = malloc(sizeof *s);
	s->closed = closed;
	s->data = data;
	return s;
}

void query_close(struct query_session *s) {
	s->closed(s->data);
	free(s);
}
