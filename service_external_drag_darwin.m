#import <AppKit/AppKit.h>

@interface XFileExternalDragSource : NSObject <NSDraggingSource>
@end

@implementation XFileExternalDragSource

- (NSDragOperation)draggingSession:(NSDraggingSession *)session
    sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
    // XFile only offers the source items. The receiving application decides
    // what to do with them, while the source remains unchanged.
    return NSDragOperationCopy;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    return YES;
}

@end

static NSImage *xfile_drag_image(NSArray<NSURL *> *urls) {
    if (urls.count == 0) {
        return nil;
    }
    NSImage *image = [NSWorkspace.sharedWorkspace iconForFile:urls[0].path];
    if (image != nil) {
        [image setSize:NSMakeSize(32, 32)];
    }
    return image;
}

int xfile_start_file_drag(void *native_window, const char *const *paths, int count) {
    @autoreleasepool {
        if (native_window == NULL || paths == NULL || count <= 0) {
            return 0;
        }
        NSWindow *window = (__bridge NSWindow *)native_window;
        NSView *view = window.contentView;
        if (view == nil) {
            return 0;
        }

        NSMutableArray<NSURL *> *urls = [NSMutableArray arrayWithCapacity:(NSUInteger)count];
        for (int i = 0; i < count; i++) {
            if (paths[i] == NULL) {
                return 0;
            }
            NSString *path = [NSString stringWithUTF8String:paths[i]];
            if (path.length == 0) {
                return 0;
            }
            BOOL isDirectory = NO;
            if (![NSFileManager.defaultManager fileExistsAtPath:path isDirectory:&isDirectory]) {
                return 0;
            }
            NSURL *url = [NSURL fileURLWithPath:path isDirectory:isDirectory];
            if (url == nil) {
                return 0;
            }
            [urls addObject:url];
        }

        NSMutableArray<NSDraggingItem *> *items = [NSMutableArray arrayWithCapacity:urls.count];
        NSImage *image = xfile_drag_image(urls);
        NSRect frame = NSMakeRect(0, 0, 32, 32);
        for (NSURL *url in urls) {
            NSPasteboardItem *pasteboardItem = [[NSPasteboardItem alloc] init];
            if (![pasteboardItem setString:url.absoluteString forType:NSPasteboardTypeFileURL]) {
                return 0;
            }
            NSDraggingItem *item = [[NSDraggingItem alloc] initWithPasteboardWriter:pasteboardItem];
            [item setDraggingFrame:frame contents:image];
            [items addObject:item];
        }

        NSPoint screenPoint = [NSEvent mouseLocation];
        NSPoint windowPoint = [window convertRectFromScreen:NSMakeRect(screenPoint.x, screenPoint.y, 0, 0)].origin;
        if (!NSPointInRect(windowPoint, view.bounds)) {
            windowPoint = NSMakePoint(NSMidX(view.bounds), NSMidY(view.bounds));
        }
        NSEvent *event = [NSEvent mouseEventWithType:NSEventTypeLeftMouseDragged
                                            location:windowPoint
                                       modifierFlags:0
                                            timestamp:NSProcessInfo.processInfo.systemUptime
                                        windowNumber:window.windowNumber
                                             context:nil
                                         eventNumber:0
                                          clickCount:1
                                            pressure:1.0];
        if (event == nil) {
            return 0;
        }

        XFileExternalDragSource *source = [XFileExternalDragSource new];
        NSDraggingSession *session = [view beginDraggingSessionWithItems:items event:event source:source];
        if (session == nil) {
            return 0;
        }
        session.animatesToStartingPositionsOnCancelOrFail = YES;
        return 1;
    }
}
