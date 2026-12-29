#ifndef EASY_H
#define EASY_H

// The way of libcurl: each of the two is a name of its own, and only the library knows what lies there.
typedef void Easy;
typedef Easy Simple;

// The way of OpenGL: this one is void itself.
typedef void GLvoid;

Easy *easy_new(int number);
int easy_number(const Easy *e);
int simple_number(Simple *s);
int easy_open(Easy **into, int number);
GLvoid easy_free(Easy *e);

// What the function is given has the type that the library gives it.
int easy_each(int (*what)(Easy *e, void *data), void *data);

const GLvoid *easy_bytes(const GLvoid *from, long skipped);

struct job {
    Easy *easy;
    const Simple *again;
};

struct job easy_job(Easy *e);

// Names with a sign that comeback does not have, and one that is nothing but a sign.
typedef void sys$easy;
typedef void _;
int easy_signs(sys$easy *a, _ *b);

#endif
