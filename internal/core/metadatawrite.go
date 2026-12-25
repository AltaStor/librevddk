// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"strings"

	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/nfc"
	"github.com/AltaStor/librevddk/internal/vix"
)

// The calls that change an open disk other than by its sectors (D-A015).

// WriteMetadata implements VixDiskLib_WriteMetadata on a disk open for writing, as the reference answers it (NET-A005).
// The key and the value are taken as they are.
// Over NBDSSL and NBD the ESXi host sets the key in the descriptor of the disk's top file.
// Over HotAdd the worker sees the disk's sectors only: the key is set for the metadata calls of this handle and is gone
// once the disk is closed. The reference returns 0 for it as well; the log here says what becomes of the value.
func WriteMetadata(h uint64, key, value string) error {
	const fn = logx.WriteMetadata
	d, err := getDisk(h, string(fn))
	if err != nil {
		return err
	}
	if d.readOnly {
		return vix.New(vix.EFileReadOnly, string(fn), nil)
	}
	if d.nbd != nil {
		return d.setHostKey(fn, key, value)
	}
	m, err := d.metadata(fn)
	if err != nil {
		return err
	}
	m.set(key, value)
	fn.Warnf("%s: %q is set until the disk is closed and does not reach its descriptor: only NBDSSL and NBD store metadata", d.path, key)
	return nil
}

// setHostKey has the ESXi host set a descriptor key of a disk open for writing over NBDSSL or NBD, after every write
// accepted before it.
func (d *Disk) setHostKey(fn logx.Fn, key, value string) error {
	d.mu.RLock()
	defer d.mu.RUnlock()
	switch {
	case d.closed:
		return vix.New(vix.EInvalidHandle, string(fn), nil)
	case d.nbd.w == nil:
		return vix.New(vix.EFileReadOnly, string(fn), nil)
	}
	if strings.ContainsAny(value, "\r\n") || strings.ContainsAny(key, "\r\n") {
		fn.NFC().Warnf("%s: %q or its value has a line break, which can leave the disk's descriptor unreadable", d.path, key)
	}
	if err := d.nbd.w.setKey(key, value); err != nil {
		code := metadataWriteCode(err)
		verr := vix.New(code, string(fn), err)
		fn.NFC().Warnf("%s: %q was not set: error %d (%s): %v", d.path, key, int(code), code.Text(), err)
		d.conn.noteFailure(fn, verr)
		return verr
	}
	fn.NFC().Infof("%s: %q set in the disk's descriptor, %d bytes", d.path, key, len(value))
	return nil
}

// metadataWriteCode is the code of a key the host did not set: 8 and 7 for a refusal, as for a write; 1 once the host
// has ended the session, as the reference answers (NET-A005); 14009 for a lost session.
func metadataWriteCode(err error) vix.Code {
	if errors.Is(err, nfc.ErrSessionEnded) {
		return vix.EFail
	}
	return nbdWriteCode(err)
}

// Shrink implements VixDiskLib_Shrink.
func Shrink(h uint64) error { return hostedDisksOnly(h, logx.Shrink, "no space was reclaimed") }

// Defragment implements VixDiskLib_Defragment.
func Defragment(h uint64) error { return hostedDisksOnly(h, logx.Defragment, "nothing was moved") }

// hostedDisksOnly answers Shrink and Defragment on a disk open for writing. They work on the sparse files of hosted
// disks, so on a datastore's disk there is nothing to do: the reference returns 0, asks the host for nothing, changes
// nothing and never calls the progress function (NET-A005). The log says so at every call.
func hostedDisksOnly(h uint64, fn logx.Fn, result string) error {
	d, err := getDisk(h, string(fn))
	if err != nil {
		return err
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	switch {
	case d.closed:
		return vix.New(vix.EInvalidHandle, string(fn), nil)
	case d.readOnly:
		return vix.New(vix.EFileReadOnly, string(fn), nil)
	}
	fn.Warnf("%s: the call applies to hosted disks only and this disk is on a datastore; %s", d.path, result)
	return nil
}
