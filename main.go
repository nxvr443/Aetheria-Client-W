package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()
	title, width, height, minW, minH, maxW, maxH, disableResize := windowOptionsForEdition()

	err := wails.Run(&options.App{
		Title:             title,
		Width:             width,
		Height:            height,
		MinWidth:          minW,
		MinHeight:         minH,
		MaxWidth:          maxW,
		MaxHeight:         maxH,
		DisableResize:     disableResize,
		Frameless:         true,
		StartHidden:       false,
		HideWindowOnClose: true,
		AlwaysOnTop:       false,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 13, G: 15, B: 22, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent:              false,
			WindowIsTranslucent:               false,
			BackdropType:                      windows.None,
			DisableFramelessWindowDecorations: false,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
