package main

import (
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Native menus. Every command item sends "createcode:menu" {action} to the
// frontend, which runs the same handler as the keyboard shortcut (and ignores a
// second delivery of the same action within a short window, because a key can
// reach both the menu and the page).
//
//   - macOS: a global menu bar. The Edit menu is required there: without it
//     Cmd+C / Cmd+V / Cmd+A do nothing inside WKWebView.
//   - Linux: the GTK4 header bar's primary menu (a flat list).
//   - Windows: no menu; the frameless window has its own title bar and every
//     command has a Ctrl shortcut.

const (
	menuActionNewSession = "new-session"
	menuActionQuickOpen  = "quick-open"
	menuActionFind       = "find"
	menuActionSettings   = "settings"
	menuActionZoomIn     = "zoom-in"
	menuActionZoomOut    = "zoom-out"
	menuActionZoomReset  = "zoom-reset"
)

type menuHandlers struct {
	emit        func(action string)
	quit        func()
	closeWindow func()
	gpu         *gpuToggle // Linux only; nil elsewhere
}

func (h menuHandlers) action(name string) func(*application.Context) {
	return func(*application.Context) {
		if h.emit != nil {
			h.emit(name)
		}
	}
}

// buildAppMenu returns the menu for goos, or nil when the OS has none.
func buildAppMenu(goos string, h menuHandlers) *application.Menu {
	switch goos {
	case "darwin":
		return buildMacMenu(h, true)
	case "linux":
		return buildLinuxMenu(h)
	}
	return nil
}

// buildMacMenu builds the menu bar. withSystemRoles adds the items macOS
// provides itself (Services, Hide, Edit, Window, Full Screen); they need a
// running application, so unit tests build the menu without them.
func buildMacMenu(h menuHandlers, withSystemRoles bool) *application.Menu {
	menu := application.NewMenu()

	// The first submenu becomes the application menu (titled with the app name).
	appMenu := menu.AddSubmenu("CreateCode")
	appMenu.Add("Settings…").SetAccelerator("CmdOrCtrl+,").OnClick(h.action(menuActionSettings))
	appMenu.AddSeparator()
	if withSystemRoles {
		appMenu.AddRole(application.ServicesMenu)
		appMenu.AddSeparator()
		appMenu.AddRole(application.Hide)
		appMenu.AddRole(application.HideOthers)
		appMenu.AddRole(application.UnHide)
		appMenu.AddSeparator()
	}
	// Not the Quit role: quitting must go through the same active-Run check as
	// the window close button and the tray.
	appMenu.Add("Quit CreateCode").SetAccelerator("CmdOrCtrl+Q").OnClick(func(*application.Context) {
		if h.quit != nil {
			h.quit()
		}
	})

	file := menu.AddSubmenu("File")
	file.Add("New Session").SetAccelerator("CmdOrCtrl+N").OnClick(h.action(menuActionNewSession))
	file.Add("Open Quickly…").SetAccelerator("CmdOrCtrl+K").OnClick(h.action(menuActionQuickOpen))
	file.AddSeparator()
	file.Add("Close Window").SetAccelerator("CmdOrCtrl+W").OnClick(func(*application.Context) {
		if h.closeWindow != nil {
			h.closeWindow()
		}
	})

	if withSystemRoles {
		menu.AddRole(application.EditMenu)
	}

	view := menu.AddSubmenu("View")
	view.Add("Find in Session").SetAccelerator("CmdOrCtrl+F").OnClick(h.action(menuActionFind))
	view.AddSeparator()
	view.Add("Actual Size").SetAccelerator("CmdOrCtrl+0").OnClick(h.action(menuActionZoomReset))
	view.Add("Zoom In").SetAccelerator("CmdOrCtrl+=").OnClick(h.action(menuActionZoomIn))
	view.Add("Zoom Out").SetAccelerator("CmdOrCtrl+-").OnClick(h.action(menuActionZoomOut))
	if withSystemRoles {
		view.AddSeparator()
		view.AddRole(application.ToggleFullscreen)
		menu.AddRole(application.WindowMenu)
	}
	return menu
}

func buildLinuxMenu(h menuHandlers) *application.Menu {
	menu := application.NewMenu()
	menu.Add("New Session").SetAccelerator("CmdOrCtrl+N").OnClick(h.action(menuActionNewSession))
	menu.Add("Open Quickly…").SetAccelerator("CmdOrCtrl+K").OnClick(h.action(menuActionQuickOpen))
	menu.Add("Find in Session").SetAccelerator("CmdOrCtrl+F").OnClick(h.action(menuActionFind))
	menu.AddSeparator()
	menu.Add("Zoom In").SetAccelerator("CmdOrCtrl+=").OnClick(h.action(menuActionZoomIn))
	menu.Add("Zoom Out").SetAccelerator("CmdOrCtrl+-").OnClick(h.action(menuActionZoomOut))
	menu.Add("Actual Size").SetAccelerator("CmdOrCtrl+0").OnClick(h.action(menuActionZoomReset))
	menu.AddSeparator()
	if h.gpu != nil {
		h.gpu.attach(menu)
		menu.AddSeparator()
	}
	menu.Add("Settings").SetAccelerator("CmdOrCtrl+,").OnClick(h.action(menuActionSettings))
	menu.Add("Quit").SetAccelerator("CmdOrCtrl+Q").OnClick(func(*application.Context) {
		if h.quit != nil {
			h.quit()
		}
	})
	return menu
}

// gpuToggle is the Linux "Hardware acceleration" menu checkbox. The policy is
// fixed when the webview is created, so a change is saved and applies after a
// restart; the label says so.
type gpuToggle struct {
	choice    gpuChoice
	prefsPath string
	save      func(path string, prefs desktopPrefs) error
	// invoke runs fn on the GTK main thread and waits. It must be
	// application.InvokeSync in the app: GMenu is not thread-safe, and
	// (*Menu).Update from a menu callback goroutine crashes GTK4 (Wails #6649).
	// Menu callbacks run on their own goroutine, so waiting here cannot
	// deadlock the main thread.
	invoke func(fn func())
	item   *application.MenuItem
	menu   *application.Menu
}

const (
	gpuLabelOn       = "Hardware Acceleration"
	gpuLabelRestart  = "Hardware Acceleration (applies after restart)"
	gpuLabelOverride = "Hardware Acceleration (set at launch)"
)

func (g *gpuToggle) attach(menu *application.Menu) {
	g.menu = menu
	on := g.choice.Policy != application.WebviewGpuPolicyNever
	label := gpuLabelOn
	if g.choice.Source == "flag" || g.choice.Source == "env" {
		label = gpuLabelOverride
	}
	g.item = menu.AddCheckbox(label, on)
	if label == gpuLabelOverride {
		g.item.SetEnabled(false)
		return
	}
	g.item.OnClick(func(ctx *application.Context) { g.toggled(ctx.IsChecked()) })
}

// toggled saves the new choice and relabels the item on the UI thread.
func (g *gpuToggle) toggled(on bool) {
	value := gpuNever
	if on {
		value = gpuOnDemand
	}
	if g.save != nil {
		if err := g.save(g.prefsPath, desktopPrefs{WebviewGPU: value}); err != nil {
			log.Printf("CreateCode: could not save the hardware acceleration choice: %v", err)
		}
	}
	label := gpuLabelRestart
	if on == (g.choice.Policy != application.WebviewGpuPolicyNever) {
		label = gpuLabelOn // back to what is running now
	}
	update := func() {
		if g.item != nil {
			g.item.SetLabel(label)
		}
		if g.menu != nil {
			g.menu.Update()
		}
	}
	invoke := g.invoke
	if invoke == nil {
		invoke = application.InvokeSync
	}
	invoke(update)
}
