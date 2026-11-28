// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package vix

import "syscall"

// posixErrno returns the error number the code table knows; on Linux that is the number itself.
func posixErrno(e syscall.Errno) syscall.Errno { return e }
