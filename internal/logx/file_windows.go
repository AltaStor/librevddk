// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package logx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows forms of the log file's checks (D-A007): the owner and the access list take the place of the user ID
// and the mode bits, and a link in place of the file is refused as O_NOFOLLOW refuses it on Linux.

// privateDir makes dir, if it is missing, with an access list for this user, SYSTEM and the Administrators only.
// It then checks that dir is a real directory owned by this user and that its access list admits no one else.
func privateDir(dir string) error {
	me, owner, err := tokenSIDs()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + me.String() + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err := windows.CreateDirectory(name, &sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return &fs.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	notPrivate := fmt.Errorf("%s is not a private directory of this user", dir)
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return notPrivate
	}
	got, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return &fs.PathError{Op: "read access list", Path: dir, Err: err}
	}
	if o, _, err := got.Owner(); err != nil || o == nil || !(o.Equals(me) || o.Equals(owner)) {
		return notPrivate
	}
	if !closedToOthers(got, me, owner) {
		return notPrivate
	}
	return nil
}

// closedToOthers reports whether every access the list grants goes to this user, the default owner of what it
// creates, SYSTEM or the Administrators. A missing list grants everyone everything; an entry of a kind other than
// a plain grant or denial counts as a grant to someone else.
func closedToOthers(sd *windows.SECURITY_DESCRIPTOR, me, owner *windows.SID) bool {
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return false
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return false
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE:
		default:
			return false
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !(sid.Equals(me) || sid.Equals(owner) ||
			sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
			sid.IsWellKnown(windows.WinCreatorOwnerSid) || sid.IsWellKnown(windows.WinCreatorOwnerRightsSid)) {
			return false
		}
	}
	return true
}

// tokenSIDs returns the user of this process and the owner its new files get; for an elevated administrator the
// owner is the Administrators group.
func tokenSIDs() (user, owner *windows.SID, err error) {
	t := windows.GetCurrentProcessToken()
	u, err := t.GetTokenUser()
	if err != nil {
		return nil, nil, err
	}
	var n uint32
	windows.GetTokenInformation(t, windows.TokenOwner, nil, 0, &n)
	if n < uint32(unsafe.Sizeof(uintptr(0))) {
		return nil, nil, errors.New("the process token names no owner")
	}
	b := make([]byte, n)
	if err := windows.GetTokenInformation(t, windows.TokenOwner, &b[0], n, &n); err != nil {
		return nil, nil, err
	}
	// TOKEN_OWNER holds one pointer, to the owner's SID in the same buffer. The SID is copied out: the compiler may
	// keep a buffer this small on the stack, and nothing tells it that the result points into it.
	owner, err = (*(**windows.SID)(unsafe.Pointer(&b[0]))).Copy()
	runtime.KeepAlive(b)
	if err != nil {
		return nil, nil, err
	}
	return u.User.Sid, owner, nil
}

// openLog opens a log file for appending. The open does not follow a link, and a link in place of the file is refused.
func openLog(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|windows.O_FILE_FLAG_OPEN_REPARSE_POINT, 0o600)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		err = &fs.PathError{Op: "open", Path: path, Err: errors.New("a link in place of the log file")}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// userName is the account name of the process's user, from the token; os/user may ask a domain controller.
func userName() string {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "unknown"
	}
	if name, _, _, err := u.User.Sid.LookupAccount(""); err == nil && name != "" {
		return name
	}
	return u.User.Sid.String()
}
