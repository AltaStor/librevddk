// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk

import (
	"strings"

	"github.com/AltaStor/librevddk/internal/core"
	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/vix"
)

// ConnectParams say where a virtual machine's disks are and how to sign in: the fields of VixDiskLibConnectParams and
// the arguments of VixDiskLib_ConnectEx a C program passes.
type ConnectParams struct {
	// Server is the vCenter Server or ESXi host, by name or address.
	Server string
	// Port is the server's HTTPS port; 0 is 443.
	Port uint32
	// Thumbprint is the SHA-1 or SHA-256 fingerprint of the server's certificate in hex, with or without colons.
	// The certificate must then have it, whoever signed it; empty checks the certificate against the system's certificate
	// authorities instead.
	Thumbprint string
	// User and Password sign in to the server.
	// Connect copies Password and wipes its copy when the connection closes; the caller's slice stays the caller's.
	User     string
	Password []byte
	// VM is the virtual machine's managed object ID, such as vm-123.
	// Open needs it; PrepareForAccess and EndAccess too.
	VM string
	// Snapshot is the managed object ID of the snapshot whose disks are read, such as snapshot-45.
	// Empty reads the current disks of a powered-off virtual machine.
	Snapshot string
	// Transports are the transports Open may use, in the order it tries them; nil is Transports().
	Transports []Transport
	// Writable lets Open open disks for writing (OpenWrite).
	// Without it the connection only reads.
	Writable bool
}

// coreParams returns p as the core takes it, with a copy of the password, and the transport list.
func (p ConnectParams) coreParams(op string) (core.Params, string, error) {
	if p.Server == "" {
		return core.Params{}, "", fail(op, ErrInvalidArg, "no server")
	}
	if strings.ContainsAny(p.VM, "=?&") {
		return core.Params{}, "", fail(op, ErrInvalidArg, "VM %q is not a managed object ID, such as vm-123", p.VM)
	}
	names := make([]string, len(p.Transports))
	for i, t := range p.Transports {
		if t != HotAdd && t != NBDSSL && t != NBD {
			return core.Params{}, "", fail(op, ErrInvalidArg, "transport %q is not hotadd, nbdssl or nbd", t)
		}
		names[i] = string(t)
	}
	cp := core.Params{
		Server:     p.Server,
		Port:       p.Port,
		Thumbprint: p.Thumbprint,
		CredType:   core.CredUID,
		User:       p.User,
		Password:   append([]byte(nil), p.Password...),
	}
	if p.VM != "" {
		cp.VMXSpec = "moref=" + p.VM
	}
	return cp, strings.Join(names, ":"), nil
}

// Conn is a connection to the server for one virtual machine, at one snapshot or in its current state, as
// VixDiskLib_ConnectEx makes it.
// Its methods may be called from several goroutines.
type Conn struct {
	h uint64
}

// Connect makes a connection, as VixDiskLib_ConnectEx does.
// It signs in to the server only when HotAdd is the only transport it may use; otherwise the first Open signs in.
func Connect(p ConnectParams) (*Conn, error) {
	if !initialized() {
		return nil, &Error{Op: "Connect", Code: ErrDiskNoInit}
	}
	cp, modes, err := p.coreParams("Connect")
	if err != nil {
		return nil, err
	}
	h, err := core.ConnectList(cp, !p.Writable, p.Snapshot, modes, modes != "")
	if err != nil {
		logx.ConnectEx.Warnf("%v", err)
		return nil, wrap("Connect", err)
	}
	return &Conn{h: h}, nil
}

// Close closes the disks still open on the connection and signs out, as VixDiskLib_Disconnect does.
func (c *Conn) Close() error {
	return wrap("Close", core.Disconnect(c.h))
}

// OpenFlags choose how Open opens a disk.
// Zero opens it for reading.
type OpenFlags uint32

const (
	// OpenWrite opens the disk for writing, on a connection made with ConnectParams.Writable.
	// Writes must also be switched on outside the program, in the environment or in the configuration file, as for a C
	// program (D-A001).
	OpenWrite OpenFlags = 1 << iota
	// OpenUnbuffered reads and writes the device without the system's page cache over HotAdd
	// (VIXDISKLIB_FLAG_OPEN_UNBUFFERED).
	OpenUnbuffered
	// OpenSkipZeros lets the host leave runs of zeros out of reads over NBDSSL and NBD; the data read is the same
	// (VIXDISKLIB_FLAG_OPEN_COMPRESSION_SKIPZ).
	OpenSkipZeros
)

// Open opens the disk at path, such as "[datastore1] vm1/vm1.vmdk", as VixDiskLib_Open does: it tries the connection's
// transports in order and uses the first one that can reach the disk.
func (c *Conn) Open(path string, flags OpenFlags) (*Disk, error) {
	if flags&^(OpenWrite|OpenUnbuffered|OpenSkipZeros) != 0 {
		return nil, fail("Open", ErrInvalidArg, "unknown flags %#x", uint32(flags))
	}
	var f uint32
	if flags&OpenWrite == 0 {
		f |= core.FlagReadOnly
	}
	if flags&OpenUnbuffered != 0 {
		f |= core.FlagUnbuffered
	}
	if flags&OpenSkipZeros != 0 {
		f |= core.FlagSkipZeros
	}
	h, err := core.Open(c.h, path, f)
	if err != nil {
		code := vix.ToCode(err)
		logx.Open.Warnf("Cannot open disk %s. Error %d (%s): %v", path, int(code), code.Text(), cause(err))
		return nil, wrap("Open", err)
	}
	in, err := core.GetInfo(h)
	if err != nil {
		core.Close(h)
		return nil, wrap("Open", err)
	}
	return newDisk(h, in), nil
}

// cause returns what made a call fail: the error inside the core's own error, or the error itself.
func cause(err error) error {
	if ve, ok := err.(*vix.Error); ok && ve.Err != nil {
		return ve.Err
	}
	return err
}

// PrepareForAccess tells vCenter that the program is about to read or write the virtual machine's disks: vCenter then
// does not move the virtual machine until EndAccess, as VixDiskLib_PrepareForAccess asks. identity names the program in
// vCenter.
// It needs a connection through vCenter.
func PrepareForAccess(p ConnectParams, identity string) error {
	return access("PrepareForAccess", logx.PrepareForAccess, core.PrepareForAccess, p, identity)
}

// EndAccess lets vCenter move the virtual machine again, as VixDiskLib_EndAccess does.
func EndAccess(p ConnectParams, identity string) error {
	return access("EndAccess", logx.EndAccess, core.EndAccess, p, identity)
}

func access(op string, fn logx.Fn, call func(core.Params, string) error, p ConnectParams, identity string) error {
	if !initialized() {
		return &Error{Op: op, Code: ErrDiskNoInit}
	}
	cp, _, err := p.coreParams(op)
	if err != nil {
		return err
	}
	if err := call(cp, identity); err != nil {
		fn.Warnf("%v", err)
		return wrap(op, err)
	}
	return nil
}

// Cleanup finishes HotAdd work that a program on this virtual machine left unfinished, such as a disk still attached
// after a crash, as VixDiskLib_Cleanup does.
// It returns how many such disks it cleaned up and how many remain.
func Cleanup(p ConnectParams) (cleaned, remaining int, err error) {
	if !initialized() {
		return 0, 0, &Error{Op: "Cleanup", Code: ErrDiskNoInit}
	}
	cp, _, err := p.coreParams("Cleanup")
	if err != nil {
		return 0, 0, err
	}
	c, r, err := core.Cleanup(cp)
	if err != nil {
		logx.Cleanup.Warnf("%v", err)
		return 0, 0, wrap("Cleanup", err)
	}
	return int(c), int(r), nil
}
