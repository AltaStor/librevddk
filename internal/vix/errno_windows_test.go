// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package vix

import (
	"net"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// A Windows system error gets the code its Linux counterpart gets (D-A007).
func TestWindowsErrorsAsOnLinux(t *testing.T) {
	cases := []struct {
		err  syscall.Errno
		want Code
	}{
		{windows.WSAECONNREFUSED, EHostConnRefused},
		{windows.WSAECONNRESET, EHostTCPConnLost},
		{windows.ERROR_NETNAME_DELETED, EHostTCPConnLost},
		{windows.WSAETIMEDOUT, EFail}, // as ETIMEDOUT on Linux
		{windows.ERROR_ACCESS_DENIED, EFileAccessError},
		{windows.ERROR_FILE_NOT_FOUND, EFileNotFound},
		{windows.ERROR_DISK_FULL, EDiskFull},
		{windows.ERROR_HANDLE_DISK_FULL, EDiskFull},
		{windows.ERROR_IO_DEVICE, EFileError},
		{windows.ERROR_INVALID_FUNCTION, EFail}, // no counterpart
	}
	for _, c := range cases {
		wrapped := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("wsarecv", c.err)}
		if got := ToCode(wrapped); got != c.want {
			t.Errorf("%v: code %d, want %d", c.err, got, c.want)
		}
	}
}
