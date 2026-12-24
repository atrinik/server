//go:build windows

package privatedir

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const fullAccess windows.ACCESS_MASK = 0x001f01ff

// create makes a directory that inherits no access and gives full access to the
// current user only. Files inside inherit exactly that.
func create(path string) error {
	user, err := currentUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.SecurityDescriptorFromString(
		fmt.Sprintf("O:%sD:P(A;OICI;FA;;;%s)", user.String(), user.String()))
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes := &windows.SecurityAttributes{SecurityDescriptor: descriptor}
	attributes.Length = uint32(unsafe.Sizeof(*attributes))
	err = windows.CreateDirectory(name, attributes)
	runtime.KeepAlive(descriptor)
	return err
}

func check(path string, _ os.FileInfo) error {
	user, err := currentUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := descriptor.Owner()
	if err != nil || owner == nil || !owner.Equals(user) {
		return ErrNotPrivate
	}
	control, _, err := descriptor.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return ErrNotPrivate
	}
	list, _, err := descriptor.DACL()
	if err != nil || list == nil || list.AceCount != 1 {
		return ErrNotPrivate
	}
	var entry *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(list, 0, &entry); err != nil || entry == nil ||
		entry.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || entry.Mask != fullAccess {
		return ErrNotPrivate
	}
	allowed := (*windows.SID)(unsafe.Pointer(&entry.SidStart))
	if !allowed.IsValid() || !allowed.Equals(user) {
		return ErrNotPrivate
	}
	return nil
}

func currentUser() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || user == nil || user.User.Sid == nil {
		return nil, errors.New("read current Windows user")
	}
	return user.User.Sid.Copy()
}
