//go:build windows

package sandbox

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	procThreadAttributeSecurityCapabilities = 0x00020009
	fileDeleteChild                         = 0x00000040
	appContainerReadMask                    = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE
	appContainerWriteMask                   = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE | windows.FILE_GENERIC_EXECUTE | windows.DELETE | fileDeleteChild
)

// appContainerPin is one existing PinPaths entry plus the directories from
// its write root down to its parent.
type appContainerPin struct {
	path      string
	ancestors []string
}

// appContainerPinPaths resolves PinPaths. Missing paths are skipped; a path
// outside every write root is an error.
func appContainerPinPaths(cwd string, values []string, writeRoots []string) ([]appContainerPin, error) {
	var out []appContainerPin
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(cwd, value)
		}
		if _, err := os.Lstat(value); errors.Is(err, os.ErrNotExist) {
			continue
		}
		p, err := appContainerPath(value, false)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", value, err)
		}
		root := ""
		for _, r := range writeRoots {
			if appContainerContains(r, p) && len(r) > len(root) {
				root = r
			}
		}
		if root == "" {
			return nil, fmt.Errorf("%q is outside allow_write_dirs", p)
		}
		entry := appContainerPin{path: p}
		for dir := filepath.Dir(p); appContainerContains(root, dir); dir = filepath.Dir(dir) {
			entry.ancestors = append(entry.ancestors, dir)
			if strings.EqualFold(filepath.Clean(dir), filepath.Clean(root)) || filepath.Dir(dir) == dir {
				break
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

type securityCapabilities struct {
	AppContainerSid *windows.SID
	Capabilities    *windows.SIDAndAttributes
	CapabilityCount uint32
	Reserved        uint32
}

type appContainerACL struct {
	path        string
	accessMask  windows.ACCESS_MASK
	accessMode  windows.ACCESS_MODE
	inheritance uint32
}

type appContainerRun struct {
	name          string
	sid           *windows.SID // Allocated by CreateAppContainerProfile.
	sidCopy       *windows.SID // Go-owned and pinned while passed to Windows.
	pinner        runtime.Pinner
	aclEntries    []appContainerACL
	tempDir       string
	profileDirs   map[string]string
	executable    string
	readPathDirs  []string
	attributes    *windows.ProcThreadAttributeListContainer
	pinnedPaths   []windows.Handle
	capabilities  securityCapabilities
	closeComplete bool
}

func prepareAppContainerRun(profile Profile, cwd string, argv0 string) (_ *appContainerRun, err error) {
	if !profile.RequireAppContainer {
		return nil, errors.New("sandbox: AppContainer was not required")
	}
	workingDir, err := appContainerPath(cwd, true)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer working directory: %w", err)
	}

	writeRoots, err := appContainerDirs(workingDir, profile.AllowWriteDirs)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer write roots: %w", err)
	}
	if len(writeRoots) == 0 {
		return nil, errors.New("sandbox: AppContainer requires at least one allow_write_dirs root")
	}
	inWriteRoot := false
	for _, root := range writeRoots {
		if appContainerContains(root, workingDir) {
			inWriteRoot = true
			break
		}
	}
	if !inWriteRoot {
		return nil, fmt.Errorf("sandbox: AppContainer working directory %q is outside allow_write_dirs", workingDir)
	}

	readRoots, err := appContainerDirs(workingDir, profile.AllowReadDirs)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer read roots: %w", err)
	}
	denyRoots, err := appContainerDirs(workingDir, profile.DenyReadDirs)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer deny roots: %w", err)
	}
	for _, deny := range denyRoots {
		for _, allow := range append(append([]string{}, writeRoots...), readRoots...) {
			if appContainerContains(deny, allow) || appContainerContains(allow, deny) {
				return nil, fmt.Errorf("sandbox: AppContainer deny_read_dirs root %q overlaps an allowed root %q", deny, allow)
			}
		}
	}

	pins, err := appContainerPinPaths(workingDir, profile.PinPaths, writeRoots)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer pinned paths: %w", err)
	}

	executable, err := resolveAppContainerExecutable(argv0, workingDir)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer executable: %w", err)
	}
	executableDir, err := appContainerPath(filepath.Dir(executable), true)
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer executable directory: %w", err)
	}
	if appContainerDenied(executable, denyRoots) || appContainerDenied(executableDir, denyRoots) {
		return nil, fmt.Errorf("sandbox: AppContainer executable %q is under deny_read_dirs", executable)
	}

	tempDir, err := os.MkdirTemp("", "createcode-appcontainer-")
	if err != nil {
		return nil, fmt.Errorf("sandbox: AppContainer temp directory: %w", err)
	}
	tempDir, err = appContainerPath(tempDir, true)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, fmt.Errorf("sandbox: AppContainer temp directory: %w", err)
	}
	if appContainerDenied(tempDir, denyRoots) {
		_ = os.RemoveAll(tempDir)
		return nil, fmt.Errorf("sandbox: AppContainer temp directory %q overlaps deny_read_dirs", tempDir)
	}
	profileDirs := map[string]string{
		"USERPROFILE":  filepath.Join(tempDir, "profile"),
		"APPDATA":      filepath.Join(tempDir, "roaming"),
		"LOCALAPPDATA": filepath.Join(tempDir, "local"),
		"TEMP":         filepath.Join(tempDir, "tmp"),
		"TMP":          filepath.Join(tempDir, "tmp"),
		"TMPDIR":       filepath.Join(tempDir, "tmp"),
		"HOME":         filepath.Join(tempDir, "home"),
	}
	for key, path := range profileDirs {
		if key == "TMP" || key == "TMPDIR" {
			continue
		}
		if err := os.MkdirAll(path, 0o700); err != nil {
			_ = os.RemoveAll(tempDir)
			return nil, fmt.Errorf("sandbox: AppContainer profile directory %s: %w", key, err)
		}
	}

	name, err := newAppContainerName()
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	s := &appContainerRun{
		name:         name,
		tempDir:      tempDir,
		profileDirs:  profileDirs,
		executable:   executable,
		readPathDirs: readRoots,
	}
	ok := false
	defer func() {
		if !ok {
			if closeErr := s.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}
	}()

	if err := s.createProfile(); err != nil {
		return nil, err
	}

	aclByPath := map[string]appContainerACL{}
	add := func(path string, mask windows.ACCESS_MASK, mode windows.ACCESS_MODE) {
		key := strings.ToLower(filepath.Clean(path))
		entry, exists := aclByPath[key]
		if !exists {
			aclByPath[key] = appContainerACL{path: path, accessMask: mask, accessMode: mode, inheritance: windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT}
			return
		}
		entry.accessMask |= mask
		aclByPath[key] = entry
	}
	for _, root := range readRoots {
		add(root, appContainerReadMask, windows.GRANT_ACCESS)
	}
	for _, root := range writeRoots {
		add(root, appContainerWriteMask, windows.GRANT_ACCESS)
	}
	add(tempDir, appContainerWriteMask, windows.GRANT_ACCESS)
	// Windows protects system executable directories such as System32 and
	// already grants read/execute access to ALL APPLICATION PACKAGES. Preserve
	// that OS ACL instead of trying to add a per-run SID to its protected DACL.
	// For other executable locations, keep the explicit per-run grant.
	if !hasAppContainerReadExecuteAccess(executable) {
		add(executableDir, appContainerReadMask, windows.GRANT_ACCESS)
	}
	for _, root := range denyRoots {
		add(root, appContainerReadMask, windows.DENY_ACCESS)
	}
	entries := make([]appContainerACL, 0, len(aclByPath))
	for _, entry := range aclByPath {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if len(entries[i].path) == len(entries[j].path) {
			return strings.ToLower(entries[i].path) < strings.ToLower(entries[j].path)
		}
		return len(entries[i].path) < len(entries[j].path)
	})
	for _, entry := range entries {
		if err := s.addACL(entry); err != nil {
			return nil, fmt.Errorf("sandbox: AppContainer ACL %q: %w", entry.path, err)
		}
	}
	// Hold each pinned path and the directories above it open without
	// FILE_SHARE_DELETE for the whole run: Windows then refuses any rename or
	// delete of them. (A deny ACE for the AppContainer SID is not enough: the
	// access check does not apply it on every host.)
	for _, p := range pins {
		for _, target := range append([]string{p.path}, p.ancestors...) {
			h, err := openWithoutDeleteShare(target)
			if err != nil {
				return nil, fmt.Errorf("sandbox: AppContainer hold %q: %w", target, err)
			}
			s.pinnedPaths = append(s.pinnedPaths, h)
		}
	}
	ok = true
	return s, nil
}

// openWithoutDeleteShare opens path (file or directory) for reading while
// sharing read and write but not delete, without following a final reparse
// point.
func openWithoutDeleteShare(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

func hasAppContainerReadExecuteAccess(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil || sd == nil {
		return false
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return false
	}
	allApplicationPackages, err := windows.StringToSid("S-1-15-2-1")
	if err != nil {
		return false
	}
	required := windows.ACCESS_MASK(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE)
	allowed := false
	denied := false
	for index := uint32(0); index < uint32(dacl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, index, &ace); err != nil || ace == nil {
			return false
		}
		header := (*windows.ACE_HEADER)(unsafe.Pointer(ace))
		if header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		if header.AceType == windows.ACCESS_DENIED_ACE_TYPE && header.AceSize >= 20 {
			aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if windows.EqualSid(aceSID, allApplicationPackages) && windows.ACCESS_MASK(ace.Mask)&required != 0 {
				denied = true
			}
			continue
		}
		if header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || header.AceSize < 20 {
			return false
		}
		aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if windows.EqualSid(aceSID, allApplicationPackages) && windows.ACCESS_MASK(ace.Mask)&required == required {
			allowed = true
		}
	}
	return allowed && !denied
}

func (s *appContainerRun) createProfile() error {
	create := windows.NewLazySystemDLL("userenv.dll").NewProc("CreateAppContainerProfile")
	name, err := windows.UTF16PtrFromString(s.name)
	if err != nil {
		return err
	}
	display, err := windows.UTF16PtrFromString("CreateCode isolated command")
	if err != nil {
		return err
	}
	description, err := windows.UTF16PtrFromString("Temporary per-run CreateCode AppContainer")
	if err != nil {
		return err
	}
	hresult, _, _ := create.Call(
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(display)),
		uintptr(unsafe.Pointer(description)),
		0, 0,
		uintptr(unsafe.Pointer(&s.sid)),
	)
	if hresult != 0 {
		return fmt.Errorf("CreateAppContainerProfile failed with HRESULT 0x%08X", uint32(hresult))
	}
	if s.sid == nil {
		return errors.New("CreateAppContainerProfile returned no SID")
	}
	s.sidCopy, err = s.sid.Copy()
	if err != nil {
		return fmt.Errorf("copy AppContainer SID: %w", err)
	}
	s.pinner.Pin(s.sidCopy)
	s.capabilities = securityCapabilities{AppContainerSid: s.sidCopy}
	s.pinner.Pin(&s.capabilities)
	return nil
}

func (s *appContainerRun) addACL(entry appContainerACL) error {
	if _, err := appContainerPath(entry.path, true); err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(entry.path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if sd == nil {
		return errors.New("path has no security descriptor")
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_PROTECTED != 0 {
		return errors.New("protected DACL cannot safely inherit the per-run AppContainer entry")
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read DACL: %w", err)
	}
	if dacl == nil {
		return errors.New("null DACL is fully permissive and cannot be used as an AppContainer boundary")
	}
	entryValue := windows.EXPLICIT_ACCESS{
		AccessPermissions: entry.accessMask,
		AccessMode:        entry.accessMode,
		Inheritance:       entry.inheritance,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
			TrusteeValue: windows.TrusteeValueFromSID(s.sidCopy),
		},
	}
	newACL, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{entryValue}, dacl)
	if err != nil {
		return fmt.Errorf("merge DACL: %w", err)
	}
	if _, err := appContainerPath(entry.path, true); err != nil {
		return fmt.Errorf("path changed before DACL update: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(entry.path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, newACL, nil); err != nil {
		return err
	}
	s.aclEntries = append(s.aclEntries, entry)
	return nil
}

func (s *appContainerRun) Close() error {
	if s == nil || s.closeComplete {
		return nil
	}
	s.closeComplete = true
	var closeErr error
	for i := len(s.aclEntries) - 1; i >= 0; i-- {
		entry := s.aclEntries[i]
		if err := s.removeACL(entry.path); err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("remove AppContainer ACL from %q: %w", entry.path, err))
		}
	}
	for _, h := range s.pinnedPaths {
		_ = windows.CloseHandle(h)
	}
	s.pinnedPaths = nil
	if s.attributes != nil {
		s.attributes.Delete()
		s.attributes = nil
	}
	s.pinner.Unpin()
	if s.sid != nil {
		if err := windows.FreeSid(s.sid); err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("free AppContainer SID: %w", err))
		}
		s.sid = nil
	}
	if s.name != "" {
		deleteProfile := windows.NewLazySystemDLL("userenv.dll").NewProc("DeleteAppContainerProfile")
		name := windows.StringToUTF16Ptr(s.name)
		hresult, _, _ := deleteProfile.Call(uintptr(unsafe.Pointer(name)))
		if hresult != 0 {
			closeErr = errors.Join(closeErr, fmt.Errorf("DeleteAppContainerProfile failed with HRESULT 0x%08X", uint32(hresult)))
		}
		s.name = ""
	}
	if s.tempDir != "" {
		if err := os.RemoveAll(s.tempDir); err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("remove AppContainer temp directory: %w", err))
		}
		s.tempDir = ""
	}
	return closeErr
}

func (s *appContainerRun) removeACL(path string) error {
	if _, err := appContainerPath(path, true); err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if sd == nil {
		return errors.New("path has no security descriptor")
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if dacl == nil {
		return errors.New("path has a null DACL")
	}
	newACL, aclBytes, removed, err := appContainerACLWithoutSID(dacl, s.sidCopy)
	if err != nil {
		return err
	}
	if !removed {
		return nil
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, newACL, nil)
	runtime.KeepAlive(aclBytes)
	return err
}

// appContainerACLWithoutSID removes only standard allow/deny ACEs for the
// unique per-run SID. REVOKE_ACCESS only removes allow ACEs, so it leaves the
// explicit DenyReadDirs entries behind.
func appContainerACLWithoutSID(acl *windows.ACL, sid *windows.SID) (*windows.ACL, []byte, bool, error) {
	if acl == nil || sid == nil {
		return nil, nil, false, errors.New("nil ACL or SID")
	}
	type aclHeader struct {
		Revision byte
		Sbz1     byte
		Size     uint16
		AceCount uint16
		Sbz2     uint16
	}
	const headerSize = int(unsafe.Sizeof(aclHeader{}))
	rawHeader := unsafe.Slice((*byte)(unsafe.Pointer(acl)), headerSize)
	header := *(*aclHeader)(unsafe.Pointer(&rawHeader[0]))
	if int(header.Size) < headerSize {
		return nil, nil, false, fmt.Errorf("invalid ACL size %d", header.Size)
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(acl)), int(header.Size))
	kept := make([][]byte, 0, header.AceCount)
	removed := false
	offset := headerSize
	for index := uint32(0); index < uint32(header.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, index, &ace); err != nil {
			return nil, nil, false, fmt.Errorf("read ACL entry %d: %w", index, err)
		}
		if ace == nil {
			return nil, nil, false, fmt.Errorf("ACL entry %d is nil", index)
		}
		aceHeader := (*windows.ACE_HEADER)(unsafe.Pointer(ace))
		aceSize := int(aceHeader.AceSize)
		if aceSize < 4 || offset+aceSize > len(raw) {
			return nil, nil, false, fmt.Errorf("ACL entry %d has invalid size %d", index, aceSize)
		}
		matches := false
		if (aceHeader.AceType == windows.ACCESS_ALLOWED_ACE_TYPE || aceHeader.AceType == windows.ACCESS_DENIED_ACE_TYPE) && aceSize >= 20 {
			aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			matches = windows.EqualSid(aceSID, sid)
		}
		if matches {
			removed = true
		} else {
			kept = append(kept, raw[offset:offset+aceSize])
		}
		offset += aceSize
	}
	if !removed {
		return acl, nil, false, nil
	}
	newSize := headerSize
	for _, ace := range kept {
		newSize += len(ace)
	}
	if newSize > int(^uint16(0)) {
		return nil, nil, false, fmt.Errorf("rebuilt ACL is too large: %d", newSize)
	}
	buf := make([]byte, newSize)
	copy(buf[:headerSize], raw[:headerSize])
	binary.LittleEndian.PutUint16(buf[2:4], uint16(newSize))
	binary.LittleEndian.PutUint16(buf[4:6], uint16(len(kept)))
	position := headerSize
	for _, ace := range kept {
		position += copy(buf[position:], ace)
	}
	return (*windows.ACL)(unsafe.Pointer(&buf[0])), buf, true, nil
}

func (s *appContainerRun) prepareAttributes(inheritedHandles []windows.Handle) error {
	if s.attributes != nil {
		return errors.New("AppContainer process attributes already prepared")
	}
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return fmt.Errorf("create process attribute list: %w", err)
	}
	s.attributes = attributes
	if err := attributes.Update(procThreadAttributeSecurityCapabilities, unsafe.Pointer(&s.capabilities), unsafe.Sizeof(s.capabilities)); err != nil {
		return fmt.Errorf("set AppContainer security capabilities: %w", err)
	}
	s.pinner.Pin(&inheritedHandles[0])
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&inheritedHandles[0]), uintptr(len(inheritedHandles))*unsafe.Sizeof(inheritedHandles[0])); err != nil {
		return fmt.Errorf("limit inherited process handles: %w", err)
	}
	return nil
}

func (s *appContainerRun) childEnvironment(profile Profile) ([]string, error) {
	base := BuildEnv(profile.EnvAllowlist)
	base = applyExtraEnv(base, profile.ExtraEnv)
	reserved := map[string]bool{
		"TEMP": true, "TMP": true, "TMPDIR": true, "HOME": true,
		"USERPROFILE": true, "APPDATA": true, "LOCALAPPDATA": true,
		"HOMEDRIVE": true, "HOMEPATH": true, "PATH": true, "COMSPEC": true,
		"USER": true, "LOGNAME": true,
	}
	values := make(map[string]string, len(base)+len(s.profileDirs)+8)
	for _, pair := range base {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || reserved[strings.ToUpper(key)] {
			continue
		}
		values[strings.ToUpper(key)] = key + "=" + value
	}
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = os.Getenv("SYSTEMROOT")
	}
	if systemRoot == "" {
		return nil, errors.New("SystemRoot is unavailable")
	}
	systemDir := filepath.Join(systemRoot, "System32")
	paths := append([]string{systemDir}, s.readPathDirs...)
	paths = append(paths, filepath.Dir(s.executable))
	paths = append(paths, readablePathDirs(profile.ExtraPathDirs)...)
	values["PATH"] = "PATH=" + strings.Join(uniqueAppContainerPaths(paths), string(os.PathListSeparator))
	values["COMSPEC"] = "COMSPEC=" + filepath.Join(systemDir, "cmd.exe")
	values["SYSTEMROOT"] = "SystemRoot=" + systemRoot
	values["WINDIR"] = "WINDIR=" + systemRoot
	for key, path := range s.profileDirs {
		values[key] = key + "=" + path
	}
	volume := filepath.VolumeName(s.tempDir)
	values["HOMEDRIVE"] = "HOMEDRIVE=" + volume
	values["HOMEPATH"] = "HOMEPATH=" + strings.TrimPrefix(s.tempDir, volume)
	values["USER"] = "USER=AppContainer"
	values["LOGNAME"] = "LOGNAME=AppContainer"
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, values[key])
	}
	return out, nil
}

func newAppContainerName() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("generate AppContainer profile name: %w", err)
	}
	return "CreateCode-" + hex.EncodeToString(id[:]), nil
}

func resolveAppContainerExecutable(argv0, cwd string) (string, error) {
	if strings.TrimSpace(argv0) == "" {
		return "", errors.New("empty command")
	}
	path := argv0
	if !filepath.IsAbs(path) {
		if strings.ContainsAny(path, `/\`) {
			path = filepath.Join(cwd, path)
		} else {
			var err error
			path, err = exec.LookPath(path)
			if err != nil {
				return "", err
			}
		}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	path, err = appContainerPath(path, false)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular executable file: %s", path)
	}
	return path, nil
}

func appContainerDirs(cwd string, values []string) ([]string, error) {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(cwd, value)
		}
		path, err := appContainerPath(value, true)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", value, err)
		}
		key := strings.ToLower(filepath.Clean(path))
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) == len(out[j]) {
			return strings.ToLower(out[i]) < strings.ToLower(out[j])
		}
		return len(out[i]) < len(out[j])
	})
	return out, nil
}

func appContainerPath(path string, requireDirectory bool) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("empty path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	volume := filepath.VolumeName(abs)
	if volume == "" || strings.HasPrefix(volume, `\\`) {
		return "", fmt.Errorf("only local drive paths are allowed: %s", abs)
	}
	current := volume + string(os.PathSeparator)
	attrs, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(current))
	if err != nil {
		return "", err
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return "", fmt.Errorf("reparse-point path component: %s", current)
	}
	rest := strings.TrimLeft(strings.TrimPrefix(abs, volume), `/\`)
	for _, part := range strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		current = filepath.Join(current, part)
		attrs, err = windows.GetFileAttributes(windows.StringToUTF16Ptr(current))
		if err != nil {
			return "", err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return "", fmt.Errorf("reparse-point path component: %s", current)
		}
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if requireDirectory && !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", abs)
	}
	return abs, nil
}

func appContainerContains(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	if rel == "." || rel == "" {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func appContainerDenied(path string, denyRoots []string) bool {
	for _, root := range denyRoots {
		if appContainerContains(root, path) {
			return true
		}
	}
	return false
}

func uniqueAppContainerPaths(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, path := range values {
		if strings.TrimSpace(path) == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(path))
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
	}
	return out
}

// readablePathDirs keeps the absolute, existing directories that ALL
// APPLICATION PACKAGES may already read and execute, so tools installed under
// Program Files resolve without changing any ACL.
func readablePathDirs(dirs []string) []string {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		if hasAppContainerReadExecuteAccess(dir) {
			out = append(out, filepath.Clean(dir))
		}
	}
	return out
}
