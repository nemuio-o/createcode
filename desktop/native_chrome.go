package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The window shell follows each OS's own conventions; the workflow inside the
// window is the same everywhere.
//
//   - Windows 11: frameless window, a 32px in-app title bar drawn by the
//     frontend (caption buttons on the right) and the Mica backdrop behind it.
//   - macOS: the system title bar is kept but made transparent, so the real
//     traffic lights sit inside the in-app bar (never drawn by us), plus a
//     global menu bar.
//   - Linux: a native GTK4 header bar with the primary (hamburger) menu, and a
//     WebKitGTK GPU policy the user can switch off for drivers that render a
//     white window.
//
// windowOptionsFor is a pure function of the target OS so the choices can be
// unit-tested for every OS from any OS.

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
		// Mica only shows through where the page is transparent; the frontend
		// keeps everything opaque except the title bar.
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
