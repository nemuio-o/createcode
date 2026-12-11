package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	browser := flag.Bool("browser-dev", false, "serve browser verification UI on loopback")
	webviewGPU := flag.String("webview-gpu", "", "Linux WebKitGTK hardware acceleration: never, on-demand, always or auto")
	flag.Parse()
	files, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	if *browser {
		files = os.DirFS("frontend/dist")
	}
	b := newBridgeWithPipe(os.Getenv("CREATECODE_URL"), os.Getenv("CREATECODE_TOKEN"), os.Getenv("CREATECODE_PIPE"))
	configureRecoveryStorage(b)
	handler := b.handler(http.FileServer(http.FS(files)))
	if *browser {
		addr, localhostHost, err := browserDevAddress(os.Getenv("CREATECODE_BROWSER_ADDR"))
		if err != nil {
			log.Fatal(err)
		}
		inner := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != addr && r.Host != localhostHost {
				http.Error(w, "host rejected", http.StatusForbidden)
				return
			}
			inner.ServeHTTP(w, r)
		})
		log.Printf("CreateCode browser UI: http://%s", addr)
		log.Fatal(http.ListenAndServe(addr, handler))
	}
	appOptions := application.Options{Name: "CreateCode", Assets: application.AssetOptions{Handler: handler}}
	if dataPath := os.Getenv("CREATECODE_WEBVIEW_USER_DATA"); dataPath != "" {
		appOptions.Windows.WebviewUserDataPath = dataPath
	}
	app := application.New(appOptions)

	var gpu *gpuToggle
	choice := gpuChoice{Policy: application.WebviewGpuPolicyOnDemand, Source: "auto"}
	if runtime.GOOS == "linux" {
		prefsPath, _ := desktopPrefsPath()
		saved := ""
		if prefsPath != "" {
			saved = loadDesktopPrefs(prefsPath).WebviewGPU
		}
		choice, err = resolveGPUPolicy(*webviewGPU, os.Getenv("CREATECODE_WEBVIEW_GPU"), saved, nvidiaDriverLoaded(os.Stat))
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("CreateCode: WebKitGTK hardware acceleration %s (%s) %s", gpuPolicyName(choice.Policy), choice.Source, choice.Reason)
		gpu = &gpuToggle{choice: choice, prefsPath: prefsPath, save: saveDesktopPrefs, invoke: application.InvokeSync}
	}

	// The window is created after the menu so Linux can put the menu into the
	// header bar; the quit/close handlers resolve the window lazily.
	var window *application.WebviewWindow
	var requestQuit func()
	menu := buildAppMenu(runtime.GOOS, menuHandlers{
		emit: func(action string) {
			app.Event.Emit("createcode:menu", map[string]string{"action": action})
		},
		quit: func() {
			if requestQuit != nil {
				requestQuit()
			}
		},
		closeWindow: func() {
			if window != nil {
				window.Close()
			}
		},
		gpu: gpu,
	})
	if runtime.GOOS == "darwin" && menu != nil {
		app.Menu.Set(menu)
	}
	window = app.Window.NewWithOptions(windowOptionsFor(runtime.GOOS, choice.Policy, menu))
	requestQuit = setupCloseBehavior(app, window)
	eventContext, cancelEvents := context.WithCancel(context.Background())
	var startEvents sync.Once
	app.Event.On("createcode:events-ready", func(_ *application.CustomEvent) {
		startEvents.Do(func() {
			go b.relayNativeEvents(eventContext, func(kind string, fields map[string]string) {
				if kind == "event" {
					app.Event.Emit("createcode:api-event", fields)
					return
				}
				app.Event.Emit("createcode:api-stream", fields)
			})
		})
	})
	if err := app.Run(); err != nil {
		cancelEvents()
		log.Fatal(err)
	}
	cancelEvents()
}

func configureRecoveryStorage(b *bridge) {
	b.enableRecoveryStorage()
}

func browserDevAddress(configured string) (string, string, error) {
	if configured == "" {
		configured = "127.0.0.1:9147"
	}
	host, port, err := net.SplitHostPort(configured)
	if err != nil || host != "127.0.0.1" {
		return "", "", fmt.Errorf("browser address must bind to 127.0.0.1")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", "", fmt.Errorf("browser address port must be between 1 and 65535")
	}
	return configured, "localhost:" + port, nil
}

// setupCloseBehavior applies the "When you close the window" setting. The tray
// icon exists only while the setting is "Keep running in the tray". With
// "Quit", closing while a Run is active asks the frontend to confirm first.
func setupCloseBehavior(app *application.App, window *application.WebviewWindow) (requestQuit func()) {
	state := newWindowState()
	tray := app.SystemTray.New()
	tray.SetIcon(icons.SystrayLight)
	tray.SetDarkModeIcon(icons.SystrayDark)
	tray.SetTooltip("CreateCode")
	menu := application.NewMenu()
	menu.Add("Open CreateCode").OnClick(func(*application.Context) {
		window.Show()
		window.Focus()
	})
	menu.AddSeparator()
	requestQuit = func() {
		window.Show()
		window.Focus()
		if state.decideQuit() == closeAsk {
			app.Event.Emit("createcode:confirm-quit", map[string]string{"reason": "active-runs"})
			return
		}
		app.Quit()
	}
	menu.Add("Quit CreateCode").OnClick(func(*application.Context) { requestQuit() })
	tray.SetMenu(menu)
	tray.OnClick(func() {
		window.Show()
		window.Focus()
	})
	tray.Hide()

	app.Event.On("createcode:window-state", func(event *application.CustomEvent) {
		if fields := eventFields(event.Data); fields != nil {
			state.update(fields)
		}
		if state.trayMode() {
			tray.Show()
		} else {
			tray.Hide()
		}
	})
	app.Event.On("createcode:quit-confirmed", func(*application.CustomEvent) {
		state.confirmQuit()
		app.Quit()
	})
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		switch state.decide() {
		case closeHide:
			e.Cancel()
			window.Hide()
		case closeAsk:
			e.Cancel()
			app.Event.Emit("createcode:confirm-quit", map[string]string{"reason": "active-runs"})
		}
	})
	return requestQuit
}

// eventFields reads an event payload sent from the frontend as an object, or
// as a one-element array holding the object.
func eventFields(data any) map[string]any {
	switch v := data.(type) {
	case map[string]any:
		return v
	case []any:
		if len(v) == 1 {
			if m, ok := v[0].(map[string]any); ok {
				return m
			}
		}
	}
	return nil
}
