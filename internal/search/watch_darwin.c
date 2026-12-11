//go:build darwin && cgo

#include "watch_darwin.h"
#include <CoreServices/CoreServices.h>
#include <dispatch/dispatch.h>
#include <sys/stat.h>
#include <sys/mount.h>
#include <stdlib.h>
#include <string.h>

extern void xf_go_event(uintptr_t handle, char *path, uint64_t id, uint32_t flags);
typedef struct { FSEventStreamRef stream; dispatch_queue_t queue; } xf_watch;

static void xf_callback(ConstFSEventStreamRef stream, void *info, size_t count, void *paths,
                        const FSEventStreamEventFlags flags[], const FSEventStreamEventId ids[]) {
    char **names = paths;
    for (size_t i = 0; i < count; ++i) xf_go_event((uintptr_t)info, names[i], ids[i], flags[i]);
}

void *xf_watch_start(const char *path, uint64_t since, uintptr_t handle) {
    struct stat st; struct statfs fs;
    if (stat(path, &st) || statfs(path, &fs)) return NULL;
    const char *relative = path;
    size_t mountlen = strlen(fs.f_mntonname);
    if (!strncmp(path, fs.f_mntonname, mountlen) && (path[mountlen] == '/' || !path[mountlen])) relative = path + mountlen;
    while (*relative == '/') relative++;
    CFStringRef name = CFStringCreateWithCString(NULL, relative, kCFStringEncodingUTF8);
    if (!name) return NULL;
    CFArrayRef paths = CFArrayCreate(NULL, (const void **)&name, 1, &kCFTypeArrayCallBacks);
    FSEventStreamContext context = {0, (void *)handle, NULL, NULL, NULL};
    xf_watch *watch = calloc(1, sizeof(xf_watch));
    if (!watch) { CFRelease(paths); CFRelease(name); return NULL; }
    watch->stream = FSEventStreamCreateRelativeToDevice(NULL, xf_callback, &context, st.st_dev, paths,
        since ? since : kFSEventStreamEventIdSinceNow, 0.25,
        kFSEventStreamCreateFlagWatchRoot | kFSEventStreamCreateFlagNoDefer | kFSEventStreamCreateFlagFileEvents);
    CFRelease(paths); CFRelease(name);
    if (!watch->stream) { free(watch); return NULL; }
    watch->queue = dispatch_queue_create("io.xfile.search.events", DISPATCH_QUEUE_SERIAL);
    FSEventStreamSetDispatchQueue(watch->stream, watch->queue);
    if (!FSEventStreamStart(watch->stream)) { xf_watch_stop(watch); return NULL; }
    return watch;
}
static void xf_noop(void *context) { (void)context; }
void xf_watch_stop(void *opaque) {
    xf_watch *watch = opaque;
    FSEventStreamStop(watch->stream);
    FSEventStreamInvalidate(watch->stream);
    dispatch_sync_f(watch->queue, NULL, xf_noop);
    FSEventStreamRelease(watch->stream);
    dispatch_release(watch->queue);
    free(watch);
}

int xf_watch_identity(const char *path, char *uuid, uint64_t *checkpoint) {
    struct stat st;
    if (stat(path, &st)) return 0;
    CFUUIDRef id = FSEventsCopyUUIDForDevice(st.st_dev);
    if (!id) return 0;
    CFStringRef text = CFUUIDCreateString(NULL, id);
    int ok = text && CFStringGetCString(text, uuid, 37, kCFStringEncodingUTF8);
    if (text) CFRelease(text);
    CFRelease(id);
    *checkpoint = FSEventsGetLastEventIdForDeviceBeforeTime(st.st_dev, CFAbsoluteTimeGetCurrent() + kCFAbsoluteTimeIntervalSince1970);
    return ok;
}
