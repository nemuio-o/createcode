//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type userDraftProtector struct{}

var draftEntropy = []byte("CreateCode Desktop recovery v1")

func (userDraftProtector) Protect(value []byte) ([]byte, error) {
	return protectDraft(value)
}

func (userDraftProtector) Unprotect(value []byte) ([]byte, error) {
	return unprotectDraft(value)
}

func protectDraft(value []byte) ([]byte, error) {
	if len(value) == 0 {
		return nil, errors.New("empty draft")
	}
	input := windows.DataBlob{Size: uint32(len(value)), Data: &value[0]}
	entropy := windows.DataBlob{Size: uint32(len(draftEntropy)), Data: &draftEntropy[0]}
	var output windows.DataBlob
	if err := windows.CryptProtectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func unprotectDraft(value []byte) ([]byte, error) {
	if len(value) == 0 {
		return nil, errors.New("empty protected draft")
	}
	input := windows.DataBlob{Size: uint32(len(value)), Data: &value[0]}
	entropy := windows.DataBlob{Size: uint32(len(draftEntropy)), Data: &draftEntropy[0]}
	var output windows.DataBlob
	if err := windows.CryptUnprotectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func newNativeDraftStore() (*draftStore, error) {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" || !filepath.IsAbs(root) {
		return nil, errors.New("current user's local application data directory is unavailable")
	}
	root = filepath.Join(root, "CreateCode", "Recovery")
	if err := secureDraftDirectory(root); err != nil {
		return nil, err
	}
	return newDraftStore(root, userDraftProtector{}), nil
}

func secureDraftDirectory(root string) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("secure recovery path is not a regular directory")
	}
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(root, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, user.User.Sid, nil, dacl, nil); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(root, entry.Name())
		if strings.HasPrefix(entry.Name(), ".draft-") && strings.HasSuffix(entry.Name(), ".tmp") {
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".draft") {
			continue
		}
		fileInfo, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !fileInfo.Mode().IsRegular() {
			return errors.New("secure recovery record is not a regular file")
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
			return err
		}
	}
	return nil
}
