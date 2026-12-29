_Noreturn void app_stop(int status);
static inline _Noreturn void app_leave(int status) { app_stop(status); }
