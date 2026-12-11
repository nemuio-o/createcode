//go:build windows

package tool

// Windows driver for the desktop tool: top-level windows through User32, and
// clicks, typing and key combos through SendInput. Screenshots use GDI. No
// input is sent until the shared allow-list checks in desktop.go have passed.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procEnumWindows           = user32.NewProc("EnumWindows")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procGetWindowTextW        = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW  = user32.NewProc("GetWindowTextLengthW")
	procGetWindowThreadProcID = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procGetDC                 = user32.NewProc("GetDC")
	procReleaseDC             = user32.NewProc("ReleaseDC")
	procSendInput             = user32.NewProc("SendInput")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procWindowFromPoint       = user32.NewProc("WindowFromPoint")
	procGetAncestor           = user32.NewProc("GetAncestor")
	procGetForegroundWindow   = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procShowWindow            = user32.NewProc("ShowWindow")
	procSetCursorPos          = user32.NewProc("SetCursorPos")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
)

const (
	smCXScreen = 0
	smCYScreen = 1
	srcCopy    = 0x00CC0020

	swRestore = 9

	inputMouse    = 0
	inputKeyboard = 1

	mouseLeftDown = 0x0002
	mouseLeftUp   = 0x0004

	keyEventKeyUp   = 0x0002
	keyEventUnicode = 0x0004

	processQueryLimitedInformation = 0x1000
	gaRoot                         = 2
)

type inputStruct struct {
	Type uint32
	_    uint32
	Data [24]byte
}

type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type keyInput struct {
	Vk    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	Extra uintptr
}

type winRect struct{ Left, Top, Right, Bottom int32 }

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type windowsDesktop struct{ allowed []string }

func platformDesktopBackend(allowed []string) (desktopBackend, error) {
	return &windowsDesktop{allowed: allowed}, nil
}

func processName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	full := windows.UTF16ToString(buf[:n])
	if i := strings.LastIndexAny(full, `\/`); i >= 0 {
		return full[i+1:]
	}
	return full
}

func windowTitle(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

func windowInfo(hwnd uintptr) desktopWindow {
	var pid uint32
	procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return desktopWindow{Title: windowTitle(hwnd), Process: processName(pid)}
}

func enumWindows(fn func(hwnd uintptr) bool) {
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if visible, _, _ := procIsWindowVisible.Call(hwnd); visible != 0 {
			if !fn(hwnd) {
				return 0
			}
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
}

func findWindow(want string, allowed []string) (uintptr, error) {
	needle := strings.ToLower(strings.TrimSpace(want))
	var found []uintptr
	enumWindows(func(hwnd uintptr) bool {
		info := windowInfo(hwnd)
		if desktopWindowGate(allowed, info.Process) != nil {
			return true
		}
		if strings.Contains(strings.ToLower(info.Title), needle) {
			found = append(found, hwnd)
		}
		return true
	})
	switch len(found) {
	case 0:
		return 0, fmt.Errorf("no allowed window matches %q", want)
	case 1:
		return found[0], nil
	default:
		return 0, fmt.Errorf("%q matches %d windows; make the title more specific", want, len(found))
	}
}

func (d *windowsDesktop) Windows(ctx context.Context) ([]desktopWindow, error) {
	var out []desktopWindow
	enumWindows(func(hwnd uintptr) bool {
		info := windowInfo(hwnd)
		if info.Title == "" && info.Process == "" {
			return true
		}
		out = append(out, info)
		return true
	})
	return out, nil
}

func (d *windowsDesktop) Foreground(ctx context.Context) (desktopWindow, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return desktopWindow{}, errors.New("nothing has focus")
	}
	return windowInfo(hwnd), nil
}

func (d *windowsDesktop) WindowAt(ctx context.Context, x, y int) (desktopWindow, error) {
	pt := struct{ X, Y int32 }{int32(x), int32(y)}
	hwnd, _, _ := procWindowFromPoint.Call(uintptr(unsafe.Pointer(&pt)))
	if hwnd == 0 {
		return desktopWindow{}, fmt.Errorf("no window under %d,%d", x, y)
	}
	root, _, _ := procGetAncestor.Call(hwnd, gaRoot)
	if root == 0 {
		root = hwnd
	}
	return windowInfo(root), nil
}

func (d *windowsDesktop) Focus(ctx context.Context, title string) (desktopWindow, error) {
	hwnd, err := findWindow(title, d.allowed)
	if err != nil {
		return desktopWindow{}, err
	}
	procShowWindow.Call(hwnd, swRestore)
	if ok, _, _ := procSetForegroundWindow.Call(hwnd); ok == 0 {
		return desktopWindow{}, fmt.Errorf("could not bring %q to the front", title)
	}
	return windowInfo(hwnd), nil
}

// sendInputs sends a batch of INPUT structures.
func sendInputs(items []inputStruct) error {
	if len(items) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(uintptr(len(items)), uintptr(unsafe.Pointer(&items[0])), unsafe.Sizeof(items[0]))
	if int(n) != len(items) {
		return fmt.Errorf("SendInput sent %d of %d events: %v", n, len(items), err)
	}
	return nil
}

func mouseInputStruct(flags uint32) inputStruct {
	var in inputStruct
	in.Type = inputMouse
	mi := (*mouseInput)(unsafe.Pointer(&in.Data[0]))
	mi.Flags = flags
	return in
}

func keyInputStruct(vk uint16, up bool) inputStruct {
	var in inputStruct
	in.Type = inputKeyboard
	ki := (*keyInput)(unsafe.Pointer(&in.Data[0]))
	ki.Vk = vk
	if up {
		ki.Flags = keyEventKeyUp
	}
	return in
}

func unicodeInputStruct(unit uint16, up bool) inputStruct {
	var in inputStruct
	in.Type = inputKeyboard
	ki := (*keyInput)(unsafe.Pointer(&in.Data[0]))
	ki.Scan = unit
	ki.Flags = keyEventUnicode
	if up {
		ki.Flags |= keyEventKeyUp
	}
	return in
}

func (d *windowsDesktop) Click(ctx context.Context, x, y int) error {
	if r, _, _ := procSetCursorPos.Call(uintptr(x), uintptr(y)); r == 0 {
		return fmt.Errorf("could not move the cursor to %d,%d", x, y)
	}
	return sendInputs([]inputStruct{mouseInputStruct(mouseLeftDown), mouseInputStruct(mouseLeftUp)})
}

func (d *windowsDesktop) TypeText(ctx context.Context, text string) error {
	var items []inputStruct
	for _, u := range utf16Units(text) {
		items = append(items, unicodeInputStruct(u, false), unicodeInputStruct(u, true))
	}
	return sendInputs(items)
}

func (d *windowsDesktop) Key(ctx context.Context, combo string) error {
	parsed, err := parseDesktopCombo(combo)
	if err != nil {
		return err
	}
	var items []inputStruct
	for _, m := range parsed.Modifiers {
		items = append(items, keyInputStruct(m, false))
	}
	items = append(items, keyInputStruct(parsed.Key, false), keyInputStruct(parsed.Key, true))
	for i := len(parsed.Modifiers) - 1; i >= 0; i-- {
		items = append(items, keyInputStruct(parsed.Modifiers[i], true))
	}
	return sendInputs(items)
}

func utf16Units(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for _, r := range s {
		if r > 0xFFFF {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
			continue
		}
		out = append(out, uint16(r))
	}
	return out
}

func (d *windowsDesktop) Screenshot(ctx context.Context, path, window string) (string, error) {
	if strings.TrimSpace(window) != "" {
		hwnd, err := findWindow(window, d.allowed)
		if err != nil {
			return "", err
		}
		if err := captureWindow(hwnd, path); err != nil {
			return "", err
		}
		return windowTitle(hwnd), nil
	}
	w, _, _ := procGetSystemMetrics.Call(smCXScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYScreen)
	if w == 0 || h == 0 {
		return "", errors.New("could not read the screen size")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return "", errors.New("could not get the screen device context")
	}
	defer procReleaseDC.Call(0, screen)
	if err := captureFromDC(screen, 0, 0, int(w), int(h), path); err != nil {
		return "", err
	}
	return "", nil
}

func captureWindow(hwnd uintptr, path string) error {
	var r winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return errors.New("could not read the window's position")
	}
	width, height := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if width <= 0 || height <= 0 {
		return errors.New("the window has no visible area")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return errors.New("could not get the screen device context")
	}
	defer procReleaseDC.Call(0, screen)
	return captureFromDC(screen, int(r.Left), int(r.Top), width, height, path)
}

func captureFromDC(src uintptr, x, y, width, height int, path string) error {
	memDC, _, _ := procCreateCompatibleDC.Call(src)
	if memDC == 0 {
		return errors.New("could not create a memory device context")
	}
	defer procDeleteDC.Call(memDC)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(src, uintptr(width), uintptr(height))
	if bitmap == 0 {
		return errors.New("could not create a bitmap")
	}
	defer procDeleteObject.Call(bitmap)
	old, _, _ := procSelectObject.Call(memDC, bitmap)
	if old != 0 {
		defer procSelectObject.Call(memDC, old)
	}
	if ok, _, _ := procBitBlt.Call(memDC, 0, 0, uintptr(width), uintptr(height), src, uintptr(x), uintptr(y), srcCopy); ok == 0 {
		return errors.New("could not copy the screen pixels")
	}
	return writeBitmapPNG(memDC, bitmap, width, height, path)
}

func writeBitmapPNG(memDC, bitmap uintptr, width, height int, path string) error {
	header := bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:       int32(width),
		Height:      -int32(height),
		Planes:      1,
		BitCount:    32,
		Compression: 0,
	}
	buf := make([]byte, width*height*4)
	got, _, _ := procGetDIBits.Call(memDC, bitmap, 0, uintptr(height), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&header)), 0)
	if got == 0 {
		return errors.New("could not read the bitmap pixels")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < width*height; i++ {
		b, g, r := buf[i*4], buf[i*4+1], buf[i*4+2]
		img.Pix[i*4] = r
		img.Pix[i*4+1] = g
		img.Pix[i*4+2] = b
		img.Pix[i*4+3] = 0xFF
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
