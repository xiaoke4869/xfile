#include <stdint.h>
void *xf_watch_start(const char *path, uint64_t since, uintptr_t handle);
void xf_watch_stop(void *watch);

int xf_watch_identity(const char *path, char *uuid, uint64_t *checkpoint);
