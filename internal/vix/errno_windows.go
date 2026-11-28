// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package vix

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// posixErrno returns the Linux counterpart of a Windows system error, so a failure gets the code it gets on Linux
// (D-A007). An error without a counterpart is returned as it is and maps to VIX_E_FAIL.
func posixErrno(e syscall.Errno) syscall.Errno {
	switch e {
	case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND, windows.ERROR_BAD_NETPATH:
		return syscall.ENOENT
	case windows.ERROR_ACCESS_DENIED:
		return syscall.EACCES
	case windows.ERROR_WRITE_PROTECT:
		return syscall.EROFS
	case windows.ERROR_NOT_ENOUGH_MEMORY, windows.ERROR_OUTOFMEMORY:
		return syscall.ENOMEM
	case windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION, windows.ERROR_BUSY:
		return syscall.EBUSY
	case windows.ERROR_INVALID_PARAMETER:
		return syscall.EINVAL
	case windows.ERROR_DISK_FULL, windows.ERROR_HANDLE_DISK_FULL:
		return syscall.ENOSPC
	case windows.WSAECONNREFUSED, windows.ERROR_CONNECTION_REFUSED:
		return syscall.ECONNREFUSED
	// A connection reset under overlapped I/O often completes as ERROR_NETNAME_DELETED.
	case windows.WSAECONNRESET, windows.WSAECONNABORTED, windows.ERROR_CONNECTION_ABORTED, windows.ERROR_NETNAME_DELETED:
		return syscall.ECONNRESET
	case windows.ERROR_BROKEN_PIPE, windows.ERROR_NO_DATA:
		return syscall.EPIPE
	case windows.WSAETIMEDOUT, windows.ERROR_SEM_TIMEOUT:
		return syscall.ETIMEDOUT
	case windows.ERROR_CRC, windows.ERROR_IO_DEVICE:
		return syscall.EIO
	case windows.ERROR_DEV_NOT_EXIST:
		return syscall.ENODEV
	}
	return e
}
