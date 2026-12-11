//go:build windows

package config

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func dpapiProtect(data []byte) ([]byte, error) {
	return dpapiCall(data, true)
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	return dpapiCall(data, false)
}

func dpapiCall(data []byte, protect bool) ([]byte, error) {
	var in windows.DataBlob
	if len(data) > 0 {
		in.Size = uint32(len(data))
		in.Data = &data[0]
	}
	var out windows.DataBlob
	if protect {
		if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
			return nil, err
		}
	} else {
		if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
			return nil, err
		}
	}
	if out.Data == nil {
		return nil, nil
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	result := make([]byte, out.Size)
	copy(result, unsafe.Slice(out.Data, out.Size))
	return result, nil
}
