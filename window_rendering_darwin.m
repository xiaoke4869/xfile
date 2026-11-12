//go:build darwin && !ios && !server

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <QuartzCore/QuartzCore.h>

static void disableWebviewRasterization(NSView *view) {
    if ([view isKindOfClass:[WKWebView class]]) {
        // Keep the glass background and WebKit's automatic Retina scaling.
        // Do not flatten WebKit's composited layers into a screen-sized bitmap.
        view.layer.shouldRasterize = NO;
        return;
    }
    for (NSView *child in view.subviews) {
        disableWebviewRasterization(child);
    }
}

void xfile_disable_webview_rasterization(void *nativeWindow) {
    NSWindow *window = (__bridge NSWindow *)nativeWindow;
    disableWebviewRasterization(window.contentView);
}
