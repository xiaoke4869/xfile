// Run on macOS:
// xcrun clang -fobjc-arc -framework Cocoa -framework WebKit -framework QuartzCore \
//   scripts/retina-rendering.test.m window_rendering_darwin.m -o /tmp/xfile-retina-test
// /tmp/xfile-retina-test
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <QuartzCore/QuartzCore.h>
#include <assert.h>

void xfile_disable_webview_rasterization(void *window);

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        NSWindow *window = [[NSWindow alloc]
            initWithContentRect:NSMakeRect(0, 0, 640, 480)
            styleMask:NSWindowStyleMaskTitled
            backing:NSBackingStoreBuffered defer:NO];
        // Liquid Glass can nest the WebView in an effect view's content view.
        NSView *container = [[NSView alloc] initWithFrame:window.contentView.bounds];
        [window.contentView addSubview:container];
        container.wantsLayer = YES;
        container.layer.shouldRasterize = YES;
        WKWebViewConfiguration *configuration = [WKWebViewConfiguration new];
        configuration.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
        WKWebView *webview = [[WKWebView alloc] initWithFrame:container.bounds configuration:configuration];
        [container addSubview:webview];
        webview.wantsLayer = YES;
        webview.layer.shouldRasterize = YES;
        webview.layer.rasterizationScale = 1;
        CGFloat contentsScale = webview.layer.contentsScale;
        CGFloat pageZoom = webview.pageZoom;
        CGFloat magnification = webview.magnification;

        xfile_disable_webview_rasterization((__bridge void *)window);
        assert(!webview.layer.shouldRasterize);
        assert(container.layer.shouldRasterize); // Background effects stay intact.
        assert(webview.layer.contentsScale == contentsScale);
        assert(webview.pageZoom == pageZoom);
        assert(webview.magnification == magnification);

        // Repeat after changing size and a stale raster scale, as on a screen move.
        [window setContentSize:NSMakeSize(800, 600)];
        webview.layer.shouldRasterize = YES;
        webview.layer.rasterizationScale = 2;
        xfile_disable_webview_rasterization((__bridge void *)window);
        assert(!webview.layer.shouldRasterize);
        xfile_disable_webview_rasterization((__bridge void *)window);
        xfile_disable_webview_rasterization(NULL);
        puts("PASS: nested WKWebView rasterization, resize, repeat, nil, unchanged zoom and background");
    }
    return 0;
}
