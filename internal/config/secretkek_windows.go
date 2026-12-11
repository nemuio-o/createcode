//go:build windows

package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// platformKEKBackends returns the Windows credential stores in preference
// order. The generic file backend is appended by the caller.
func platformKEKBackends(dir string) []kekBackend {
	return []kekBackend{
		&wincredKEKBackend{},
		&dpapiFileKEKBackend{dir: dir},
	}
}

const (
	credTypeGeneric         = 1 // CRED_TYPE_GENERIC
	credPersistLocalMachine = 2 // CRED_PERSIST_LOCAL_MACHINE: never roam the key
)

// credentialW mirrors Win32 CREDENTIALW. Field order, types and alignment must
// match the native ABI exactly: 80 bytes on amd64/arm64, 52 bytes on 386.
type credentialW struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

var (
	advapi32        = windows.NewLazySystemDLL("advapi32.dll")
	procCredWriteW  = advapi32.NewProc("CredWriteW")
	procCredReadW   = advapi32.NewProc("CredReadW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree    = advapi32.NewProc("CredFree")
)

// wincredKEKBackend stores the master key as a generic credential in the
// Windows Credential Manager.
type wincredKEKBackend struct{}

func (b *wincredKEKBackend) Name() string { return kekBackendWincred }

func (b *wincredKEKBackend) targetName(kid string) string {
	return keyringServiceName + "/" + keyringAccount(kid)
}

func (b *wincredKEKBackend) Available() error {
	probe, err := windows.UTF16PtrFromString(keyringServiceName + "/probe")
	if err != nil {
		return fmt.Errorf("%w: encode wincred probe name: %v", errKEKUnavailable, err)
	}
	var cred *credentialW
	ret, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(probe)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	runtime.KeepAlive(probe)
	if ret != 0 {
		if cred != nil {
			procCredFree.Call(uintptr(unsafe.Pointer(cred)))
		}
		return nil
	}
	if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
		return nil
	}
	return fmt.Errorf("%w: wincred probe failed: %v", errKEKUnavailable, callErr)
}

func (b *wincredKEKBackend) Store(kid string, key []byte) error {
	if !validKID(kid) || len(key) != kekSize {
		return errors.New("invalid master key")
	}
	target, err := windows.UTF16PtrFromString(b.targetName(kid))
	if err != nil {
		return fmt.Errorf("encode wincred target name: %w", err)
	}
	user, err := windows.UTF16PtrFromString(keyringAccount(kid))
	if err != nil {
		return fmt.Errorf("encode wincred account name: %w", err)
	}
	comment, err := windows.UTF16PtrFromString("CreateCode credential store master key")
	if err != nil {
		return fmt.Errorf("encode wincred comment: %w", err)
	}
	cred := credentialW{
		Type:               credTypeGeneric,
		TargetName:         target,
		Comment:            comment,
		CredentialBlobSize: uint32(len(key)),
		CredentialBlob:     &key[0],
		Persist:            credPersistLocalMachine,
		UserName:           user,
	}
	ret, _, callErr := procCredWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
	runtime.KeepAlive(target)
	runtime.KeepAlive(user)
	runtime.KeepAlive(comment)
	runtime.KeepAlive(key)
	if ret == 0 {
		return fmt.Errorf("wincred write: %v", callErr)
	}
	return nil
}

func (b *wincredKEKBackend) Load(kid string) ([]byte, error) {
	if !validKID(kid) {
		return nil, errKEKNotFound
	}
	target, err := windows.UTF16PtrFromString(b.targetName(kid))
	if err != nil {
		return nil, fmt.Errorf("encode wincred target name: %w", err)
	}
	var cred *credentialW
	ret, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	runtime.KeepAlive(target)
	if ret == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil, errKEKNotFound
		}
		return nil, fmt.Errorf("wincred read: %v", callErr)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(cred)))

	var key []byte
	if cred != nil && cred.CredentialBlobSize > 0 && cred.CredentialBlob != nil {
		blob := unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)
		key = make([]byte, len(blob))
		copy(key, blob)
	}
	runtime.KeepAlive(cred)
	if len(key) != kekSize {
		zero(key)
		return nil, fmt.Errorf("wincred key for %s has the wrong length", kid)
	}
	return key, nil
}

func (b *wincredKEKBackend) Delete(kid string) error {
	if !validKID(kid) {
		return nil
	}
	target, err := windows.UTF16PtrFromString(b.targetName(kid))
	if err != nil {
		return fmt.Errorf("encode wincred target name: %w", err)
	}
	ret, _, callErr := procCredDeleteW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
	)
	runtime.KeepAlive(target)
	if ret != 0 {
		return nil
	}
	if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
		return nil
	}
	return fmt.Errorf("wincred delete: %v", callErr)
}

// dpapiFileKEKBackend keeps the master key in a DPAPI-protected file next to
// secrets.json. It is the fallback when the Credential Manager is unavailable
// (for example a session without a logon credential).
type dpapiFileKEKBackend struct{ dir string }

const dpapiKEKFileName = "secrets.kek.dpapi"

// dpapiKEKEntropy is domain separation, not a secret: it stops this blob from
// being accepted by an unrelated DPAPI consumer, but any code running as the
// same user can still call CryptUnprotectData with it.
var dpapiKEKEntropy = []byte("CreateCode secrets KEK v3")

type dpapiKEKDocument struct {
	V     int    `json:"v"`
	KID   string `json:"kid"`
	DPAPI string `json:"dpapi"`
}

func (b *dpapiFileKEKBackend) Name() string { return kekBackendDPAPIFile }

func (b *dpapiFileKEKBackend) Available() error {
	if b.dir == "" {
		return fmt.Errorf("%w: no secrets directory", errKEKUnavailable)
	}
	return nil
}

func (b *dpapiFileKEKBackend) path() string { return filepath.Join(b.dir, dpapiKEKFileName) }

func (b *dpapiFileKEKBackend) Load(kid string) ([]byte, error) {
	data, err := os.ReadFile(b.path())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errKEKNotFound
		}
		return nil, fmt.Errorf("read DPAPI master key file: %w", err)
	}
	defer zero(data)
	var doc dpapiKEKDocument
	if err := json.Unmarshal(data, &doc); err != nil || doc.V != 1 {
		return nil, errors.New("DPAPI master key file is malformed")
	}
	if doc.KID != kid {
		return nil, errKEKNotFound
	}
	protected, err := base64.StdEncoding.DecodeString(doc.DPAPI)
	if err != nil {
		return nil, errors.New("DPAPI master key file is malformed")
	}
	defer zero(protected)
	key, err := dpapiUnprotectEntropy(protected, dpapiKEKEntropy)
	if err != nil {
		return nil, fmt.Errorf("decrypt DPAPI master key: %w", err)
	}
	if len(key) != kekSize {
		zero(key)
		return nil, errors.New("DPAPI master key has the wrong length")
	}
	return key, nil
}

func (b *dpapiFileKEKBackend) Store(kid string, key []byte) error {
	if !validKID(kid) || len(key) != kekSize {
		return errors.New("invalid master key")
	}
	protected, err := dpapiProtectEntropy(key, dpapiKEKEntropy)
	if err != nil {
		return fmt.Errorf("encrypt DPAPI master key: %w", err)
	}
	defer zero(protected)
	data, err := json.Marshal(dpapiKEKDocument{
		V:     1,
		KID:   kid,
		DPAPI: base64.StdEncoding.EncodeToString(protected),
	})
	if err != nil {
		return err
	}
	defer zero(data)
	return writeFileAtomic(b.path(), data)
}

func (b *dpapiFileKEKBackend) Delete(kid string) error {
	current, err := b.Load(kid)
	if errors.Is(err, errKEKNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	zero(current)
	if err := os.Remove(b.path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// dpapiProtectEntropy calls CryptProtectData with the optional entropy blob.
// dpapi_windows.go's helpers do not take entropy, so this stays local.
func dpapiProtectEntropy(data, entropy []byte) ([]byte, error) {
	return dpapiEntropyCall(data, entropy, true)
}

func dpapiUnprotectEntropy(data, entropy []byte) ([]byte, error) {
	return dpapiEntropyCall(data, entropy, false)
}

func dpapiEntropyCall(data, entropy []byte, protect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty DPAPI input")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var ent windows.DataBlob
	if len(entropy) > 0 {
		ent = windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	if out.Data == nil {
		return nil, errors.New("DPAPI returned no data")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	result := make([]byte, out.Size)
	copy(result, unsafe.Slice(out.Data, out.Size))
	runtime.KeepAlive(&in)
	runtime.KeepAlive(&ent)
	return result, nil
}
