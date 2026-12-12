package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	defaultWindowWidth  = 1440
	defaultWindowHeight = 940
	minWindowWidth      = 780
	minWindowHeight     = 560
)

func windowOptionsFor(goos string, gpu application.WebviewGpuPolicy, linuxMenu *application.Menu) application.WebviewWindowOptions {
	opts := application.WebviewWindowOptions{
		Title:     "CreateCode",
		Width:     defaultWindowWidth,
		Height:    defaultWindowHeight,
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
	}
	switch goos {
	case "windows":
		opts.Frameless = true

		opts.BackgroundType = application.BackgroundTypeTranslucent
		opts.Windows = application.WindowsWindow{BackdropType: application.Mica}
	case "darwin":
		opts.Mac = application.MacWindow{
			TitleBar: application.MacTitleBar{
				AppearsTransparent:   true,
				HideTitle:            true,
				FullSizeContent:      true,
				UseToolbar:           true,
				HideToolbarSeparator: true,
				ToolbarStyle:         application.MacToolbarStyleUnifiedCompact,
			},
		}
	case "linux":
		opts.Linux = application.LinuxWindow{
			WebviewGpuPolicy: gpu,
			Menu:             linuxMenu,
			MenuStyle:        application.LinuxMenuStylePrimaryMenu,
		}
	default:
		opts.Frameless = true
	}
	return opts
}
