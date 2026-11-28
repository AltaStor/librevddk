// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

// Package linuxdev discovers, verifies and reads HotAdd-attached SCSI disks
// on the Linux proxy (CONTRACT.md sections 28, 29, 30, 56, 57, 58).
//
// Identity is never inferred from a device name or size alone: a disk is
// identified by its SCSI WWID (VPD page 0x83), corroborated by its SCSI
// address and capacity, and re-verified on the opened file descriptor.
//
// The device layer is built for Linux only. The data types and UUID helpers
// in this file, which HotAdd and vSphere share, build on every system.
package linuxdev

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// HCTL is a SCSI address host:channel:target:lun.
type HCTL struct {
	Host, Channel, Target, LUN int
}

func (a HCTL) String() string {
	return fmt.Sprintf("%d:%d:%d:%d", a.Host, a.Channel, a.Target, a.LUN)
}

// Disk is one SCSI block device as seen in sysfs.
type Disk struct {
	Name         string // sdb
	HCTL         HCTL
	WWID         string // lower case, e.g. naa.6000c29f0673adb3ce966377dbe3c8d6
	Sectors      uint64 // 512-byte units
	LogicalBlock uint32 // bytes
	Vendor       string
	Model        string
	Holders      []string
	Major, Minor uint32
}

// Protection describes whether attaching foreign disks to this host is safe
// from the host's own storage stack (observation HOTADD-0001, SECURITY.md).
type Protection struct {
	Safe   bool
	Reason string
}

// ErrIdentity reports that an opened device is not the expected disk.
var ErrIdentity = errors.New("device identity verification failed")

// ErrWriteRefused reports a write the device does not accept: a read-only open, or a range that is not whole
// logical blocks.
var ErrWriteRefused = errors.New("write refused")

// ParseHCTL parses "H:C:T:L".
func ParseHCTL(s string) (HCTL, error) {
	var a HCTL
	parts := strings.Split(s, ":")
	if len(parts) != 4 {
		return a, fmt.Errorf("not a SCSI address: %q", s)
	}
	v := make([]int, 4)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return a, fmt.Errorf("not a SCSI address: %q", s)
		}
		v[i] = n
	}
	return HCTL{v[0], v[1], v[2], v[3]}, nil
}

// SMBIOSToVSphereUUID converts the SMBIOS system UUID of a VMware VM to the
// form vSphere reports as config.uuid: SMBIOS stores the first three fields
// little-endian.
func SMBIOSToVSphereUUID(s string) (string, error) {
	b, err := parseUUID(s)
	if err != nil {
		return "", err
	}
	swap := func(x []byte) {
		for i, j := 0, len(x)-1; i < j; i, j = i+1, j-1 {
			x[i], x[j] = x[j], x[i]
		}
	}
	swap(b[0:4])
	swap(b[4:6])
	swap(b[6:8])
	return formatUUID(b), nil
}

// WWIDForBackingUUID returns the WWID a VMware virtual disk with the given
// backing UUID presents when disk.EnableUUID is set.
func WWIDForBackingUUID(u string) (string, error) {
	b, err := parseUUID(u)
	if err != nil {
		return "", err
	}
	return "naa." + fmt.Sprintf("%x", b), nil
}

func parseUUID(s string) ([]byte, error) {
	h := strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s))
	if len(h) != 32 {
		return nil, fmt.Errorf("not a UUID: %q", s)
	}
	b := make([]byte, 16)
	for i := 0; i < 16; i++ {
		v, err := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
		if err != nil {
			return nil, fmt.Errorf("not a UUID: %q", s)
		}
		b[i] = byte(v)
	}
	return b, nil
}

func formatUUID(b []byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
