//go:build windows

package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// secureSecretsFile replaces the file's DACL with a single protected
// (non-inherited) entry granting the current user full control. It uses the
// native security API instead of spawning icacls, so it cannot be redirected
// through PATH and works without a console.
func secureSecretsFile(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("could not determine the current Windows user: %w", err)
	}
	access := []windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.SET_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
		},
	}}
	acl, err := windows.ACLFromEntries(access, nil)
	if err != nil {
		return fmt.Errorf("could not build the secrets file ACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil); err != nil {
		return fmt.Errorf("could not restrict the secrets file ACL: %w", err)
	}
	return nil
}

// syncDir is a no-op on Windows: MoveFileEx metadata is journaled by NTFS.
func syncDir(string) {}

// replaceFile renames src over dst. Go opens files without FILE_SHARE_DELETE,
// so a concurrent reader (another CreateCode process, an antivirus scan) makes
// MoveFileEx fail with a sharing or access error for a moment; retry briefly
// instead of failing the user's save.
func replaceFile(src, dst string) error {
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
	return err
}
