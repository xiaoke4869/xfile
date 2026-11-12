//go:build darwin && !ios && !server

package main

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework QuartzCore
void xfile_disable_webview_rasterization(void *window);
*/
import "C"

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func configureWindowRendering(window *application.WebviewWindow) {
	// Wails v3.0.0's Liquid Glass path rasterizes the entire WebView at the
	// main screen's scale. Let WebKit composite at the window's current scale.
	update := func(*application.WindowEvent) {
		application.InvokeSync(func() {
			C.xfile_disable_webview_rasterization(window.NativeWindow())
		})
	}
	for _, event := range []events.WindowEventType{
		events.Mac.WindowShow,
		events.Mac.WindowDidChangeBackingProperties,
		events.Mac.WindowDidChangeScreen,
	} {
		window.OnWindowEvent(event, update)
	}
}
