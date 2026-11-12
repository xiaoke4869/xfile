package main

import (
	"embed"
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	os.Exit(run())
}

func run() (exitCode int) {
	logs := newSystemLog()
	defer debug.SetCrashOutput(nil, debug.CrashOptions{})
	logger := slog.New(slog.NewTextHandler(logOutput{logs}, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)
	defer func() {
		if failure := recover(); failure != nil {
			logger.Error("application panic", "error", failure, "stack", string(debug.Stack()))
			exitCode = 1
		}
	}()
	if logs != nil {
		stop := make(chan struct{})
		defer close(stop)
		go logs.maintain(stop)
	}
	service := newFileService()
	service.systemLog, service.logger = logs, logger
	app := application.New(application.Options{
		Name: "XFile", Description: "本地文件浏览与批量归并", Services: []application.Service{application.NewService(service)},
		Assets:       application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Mac:          application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Logger:       logger,
		LogLevel:     slog.LevelWarn,
		MarshalError: func(err error) []byte { logger.Error("service error", "error", err); return nil },
		ErrorHandler: func(err error) { logger.Error("runtime error", "error", err) },
		PanicHandler: func(details *application.PanicDetails) {
			logger.Error("runtime panic", "error", details.Error, "stack", details.FullStackTrace)
		},
	})
	service.app = app
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "XFile", Width: 1360, Height: 880, MinWidth: 1000, MinHeight: 680, URL: "/",
		Mac: application.MacWindow{
			TitleBar:   application.MacTitleBarHiddenInset,
			Backdrop:   application.MacBackdropLiquidGlass,
			Appearance: application.NSAppearanceNameAqua,
			LiquidGlass: application.MacLiquidGlass{
				Style:    application.LiquidGlassStyleAutomatic,
				Material: application.NSVisualEffectMaterialSidebar,
			},
		},
	})
	configureWindowRendering(window)
	if e := app.Run(); e != nil {
		logger.Error("application stopped", "error", e)
		return 1
	}
	return 0
}
