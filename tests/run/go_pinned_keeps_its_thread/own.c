/* A number that C keeps for each thread, as a library does that wants to be called from one. */
static _Thread_local int kept;

void keep(int n) { kept = n; }

int held(void) { return kept; }
