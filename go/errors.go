// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk

import (
	"errors"
	"fmt"

	"github.com/AltaStor/librevddk/internal/vix"
)

// Code is the VixDiskLib error code of a failure: the number a C program gets from the library for the same failure,
// the low 16 bits of a VixError.
// The user guide and the list of the library's messages name failures by it.
// A Code is an error, so errors.Is(err, librevddk.ErrFileNotFound) tells a failure by its code.
type Code uint16

// The codes the package returns.
// Every other code a C program can get is still a Code, with its own name.
const (
	ErrFail                       Code = 1
	ErrOutOfMemory                Code = 2
	ErrInvalidArg                 Code = 3
	ErrFileNotFound               Code = 4
	ErrObjectIsBusy               Code = 5
	ErrNotSupported               Code = 6
	ErrFileError                  Code = 7
	ErrDiskFull                   Code = 8
	ErrCancelled                  Code = 10
	ErrFileReadOnly               Code = 11
	ErrFileAccessError            Code = 13
	ErrNotSupportedOnRemoteObject Code = 20
	ErrBufferTooSmall             Code = 24
	ErrObjectNotFound             Code = 25
	ErrHostNotConnected           Code = 26
	ErrAuthenticationFail         Code = 35
	ErrHostConnectionLost         Code = 36
	ErrInvalidHandle              Code = 1000
	ErrTooManyHandles             Code = 1002
	ErrHostUserPermissions        Code = 3014
	ErrVMNotFound                 Code = 4000
	ErrSnapshotNotFound           Code = 13003
	ErrHostServerNotFound         Code = 14008
	ErrHostConnRefused            Code = 14009
	ErrHostTCPSocketError         Code = 14010
	ErrHostTCPConnLost            Code = 14011
	ErrDiskInval                  Code = 16000
	ErrDiskNoInit                 Code = 16001
	ErrDiskNoIO                   Code = 16002
	ErrDiskOutOfRange             Code = 16007
	ErrDiskKeyNotFound            Code = 16052
	ErrDiskSubsystemInit          Code = 16053
	ErrDiskInvalidConn            Code = 16054
	ErrDiskNoDevice               Code = 16065
	ErrDiskCapacityMismatch       Code = 16067
	ErrOperationDisabled          Code = 20005
	ErrNetHTTPSSLConnect          Code = 30035
	ErrNetHTTPSSLSecurity         Code = 30201
)

// Error returns the code's description and its name.
func (c Code) Error() string { return vix.Code(c).Text() + " (" + c.Name() + ")" }

// Name returns the code's symbolic name, such as VIX_E_FILE_NOT_FOUND; a code the VixDiskLib interface does not define
// has the name VIX_E_<number>.
func (c Code) Name() string {
	if n := vix.Code(c).Name(); n != "" {
		return n
	}
	return fmt.Sprintf("VIX_E_%d", uint16(c))
}

// Error is a failed call: the package function, the code and, when there is one, the cause.
type Error struct {
	Op   string // the function, such as "Open" or "ReadAt"
	Code Code
	Err  error // what made the call fail; nil when the code says it all
}

func (e *Error) Error() string {
	msg := "librevddk: " + e.Op + ": " + e.Code.Error()
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// Is reports whether target is the error's code.
func (e *Error) Is(target error) bool {
	c, ok := target.(Code)
	return ok && c == e.Code
}

// CodeOf returns the code of err: 0 for nil, the code of an *Error or a Code, and ErrFail for any other error.
func CodeOf(err error) Code {
	if err == nil {
		return 0
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	var c Code
	if errors.As(err, &c) {
		return c
	}
	return ErrFail
}

// wrap turns an error of the library's core into an *Error of op: the code the core gives it and, as the cause, what is
// inside the core's own error.
func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	e := &Error{Op: op, Code: Code(vix.ToCode(err)), Err: err}
	var ve *vix.Error
	if errors.As(err, &ve) && ve == err {
		e.Err = ve.Err
	}
	return e
}

// fail returns an *Error of op with code and a cause made of format and args.
func fail(op string, code Code, format string, args ...any) error {
	return &Error{Op: op, Code: code, Err: fmt.Errorf(format, args...)}
}
