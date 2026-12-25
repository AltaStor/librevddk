// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk

import (
	"io"
	"strings"

	"github.com/AltaStor/librevddk/internal/core"
)

// SectorSize is the size of the unit the library reads and writes in.
const SectorSize = 512

// Disk is a disk open on a connection, as VixDiskLib_Open opens it.
// Its methods may be called from several goroutines; reads and writes of several goroutines are in flight together.
type Disk struct {
	h    uint64
	info Info
	size int64
}

// The calls of the core that the disk methods make; the package's tests replace them with a disk in memory.
var (
	coreRead           = core.ReadBytes
	coreWrite          = core.WriteBytes
	coreLookupDisk     = core.LookupDisk
	coreQueryAllocated = core.QueryAllocated
	coreWriteMetadata  = core.WriteMetadata
)

var (
	_ io.ReaderAt = (*Disk)(nil)
	_ io.WriterAt = (*Disk)(nil)
	_ io.Closer   = (*Disk)(nil)
)

// Info describes a disk, as VixDiskLibInfo does.
type Info struct {
	Sectors            uint64 // the capacity in sectors of SectorSize bytes
	BIOSGeometry       Geometry
	PhysicalGeometry   Geometry
	AdapterType        AdapterType
	Links              int    // the disks of the chain, the disk itself included: 1 for a disk without a parent
	Parent             string // the parent's file name, as the disk's descriptor has it; empty without a parent
	UUID               string // the disk's UUID, as its descriptor has it; empty when it has none
	LogicalSectorSize  uint32
	PhysicalSectorSize uint32
}

// Geometry is a disk geometry in cylinders, heads and sectors per track.
type Geometry struct {
	Cylinders, Heads, Sectors uint32
}

// AdapterType is the controller a disk's descriptor names, as VixDiskLibAdapterType numbers it.
type AdapterType int32

const (
	AdapterIDE      AdapterType = 1
	AdapterBusLogic AdapterType = 2
	AdapterLsiLogic AdapterType = 3
	AdapterUnknown  AdapterType = 256 // every other controller, and none named
)

func newDisk(h uint64, in core.Info) *Disk {
	return &Disk{
		h: h,
		info: Info{
			Sectors:            in.Sectors,
			BIOSGeometry:       Geometry{in.BiosGeo[0], in.BiosGeo[1], in.BiosGeo[2]},
			PhysicalGeometry:   Geometry{in.PhysGeo[0], in.PhysGeo[1], in.PhysGeo[2]},
			AdapterType:        AdapterType(in.AdapterType),
			Links:              int(in.NumLinks),
			Parent:             in.ParentHint,
			UUID:               in.UUID,
			LogicalSectorSize:  in.LogicalSector,
			PhysicalSectorSize: in.PhysicalSector,
		},
		size: int64(in.Sectors) * SectorSize,
	}
}

// Info returns what Open learnt of the disk.
func (d *Disk) Info() Info { return d.info }

// Size returns the capacity of the disk in bytes.
func (d *Disk) Size() int64 { return d.size }

// Transport returns the transport the disk was opened over, as VixDiskLib_GetTransportMode does; empty once the disk is
// closed.
func (d *Disk) Transport() Transport {
	m, _ := core.TransportMode(d.h)
	return Transport(m)
}

// ReadAt reads len(p) bytes at byte offset off, as io.ReaderAt reads: a read that reaches past the end of the disk
// returns the part inside it and io.EOF.
// An offset and a length that are multiples of SectorSize are read straight into p; others through a buffer of whole
// sectors.
func (d *Disk) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fail("ReadAt", ErrInvalidArg, "negative offset %d", off)
	}
	n, eof := len(p), error(nil)
	if int64(n) > d.size-off {
		n, eof = int(max(d.size-off, 0)), io.EOF
	}
	if n == 0 {
		if !coreLookupDisk(d.h) {
			return 0, &Error{Op: "ReadAt", Code: ErrInvalidHandle}
		}
		return 0, eof
	}
	if off%SectorSize == 0 && n%SectorSize == 0 {
		if err := d.read(p[:n], off); err != nil {
			return 0, err
		}
		return n, eof
	}
	first := off &^ (SectorSize - 1)
	end := (off + int64(n) + SectorSize - 1) &^ (SectorSize - 1)
	buf := make([]byte, end-first)
	if err := d.read(buf, first); err != nil {
		return 0, err
	}
	copy(p[:n], buf[off-first:])
	return n, eof
}

// read reads whole sectors into p at off, which is a multiple of SectorSize; p is not empty.
func (d *Disk) read(p []byte, off int64) error {
	return wrap("ReadAt", coreRead(d.h, uint64(off)/SectorSize, p))
}

// WriteAt writes len(p) bytes at byte offset off of a disk open for writing; both are multiples of SectorSize.
// A write that does not fit in the disk is refused whole with ErrDiskOutOfRange, and nothing of it is written.
// Over NBDSSL and NBD the writes of several goroutines are in flight together.
// Flush makes what was written durable.
func (d *Disk) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off%SectorSize != 0 || len(p)%SectorSize != 0 {
		return 0, fail("WriteAt", ErrInvalidArg, "%d bytes at offset %d are not whole sectors of %d bytes",
			len(p), off, SectorSize)
	}
	if err := coreWrite(d.h, uint64(off)/SectorSize, p); err != nil {
		return 0, wrap("WriteAt", err)
	}
	return len(p), nil
}

// Flush makes what was written to the disk durable, as VixDiskLib_Flush does.
// After a failed write it returns that write's error.
// A disk open for reading has nothing to flush.
func (d *Disk) Flush() error {
	return wrap("Flush", core.Flush(d.h))
}

// Close closes the disk, as VixDiskLib_Close does: reads and writes still running finish first, and a disk open for
// writing is flushed.
// It returns the first failed write of the disk, if there was one.
func (d *Disk) Close() error {
	return wrap("Close", core.Close(d.h))
}

// Extent is a range of a disk in bytes.
type Extent struct {
	Offset, Length int64
}

// Allocated returns the allocated ranges of the disk between off and off+length, as VixDiskLib_QueryAllocatedBlocks
// does: chunk is a power of two from 64 KiB to 64 MiB, off and length are multiples of it, length is at most 524288
// chunks, and the ranges are whole chunks, clipped to the end of the disk.
// Where the library cannot learn the allocation of the disk, the whole range is reported allocated, so that no data is
// left out.
func (d *Disk) Allocated(off, length, chunk int64) ([]Extent, error) {
	if off < 0 || length < 0 || chunk <= 0 || off%SectorSize != 0 || length%SectorSize != 0 || chunk%SectorSize != 0 {
		return nil, fail("Allocated", ErrInvalidArg, "range %d+%d and chunk %d are not whole sectors of %d bytes",
			off, length, chunk, SectorSize)
	}
	bs, err := coreQueryAllocated(d.h, uint64(off)/SectorSize, uint64(length)/SectorSize, uint64(chunk)/SectorSize)
	if err != nil {
		return nil, wrap("Allocated", err)
	}
	out := make([]Extent, len(bs))
	for i, b := range bs {
		out[i] = Extent{Offset: int64(b.Offset) * SectorSize, Length: int64(b.Length) * SectorSize}
	}
	return out, nil
}

// MetadataKeys returns the keys of the disk's metadata, as VixDiskLib_GetMetadataKeys does.
func (d *Disk) MetadataKeys() ([]string, error) {
	b, err := core.MetadataKeys(d.h)
	if err != nil {
		return nil, wrap("MetadataKeys", err)
	}
	return splitKeys(b), nil
}

// splitKeys splits the keys as the core lists them: each followed by a NUL, the list ended by one more.
func splitKeys(b []byte) []string {
	var keys []string
	for k := range strings.SplitSeq(string(b), "\x00") {
		if k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

// Metadata returns the value of key in the disk's metadata, as VixDiskLib_ReadMetadata does; ErrDiskKeyNotFound when
// there is no such key.
func (d *Disk) Metadata(key string) (string, error) {
	v, err := core.ReadMetadata(d.h, key)
	if err != nil {
		return "", wrap("Metadata", err)
	}
	return v, nil
}

// WriteMetadata adds or changes a key in the metadata of a disk open for writing, as VixDiskLib_WriteMetadata does.
// Over NBDSSL and NBD the ESXi host stores it in the disk's descriptor at once.
// Over HotAdd it returns nil as well, but the value is gone once the disk is closed, and the log says so at every call:
// open the disk again over NBDSSL to store it.
//
// The text is sent as it is. Keep line breaks out of it: one in a value can leave a disk that no longer opens.
// An empty key or value, or more than about 8000 bytes together, makes the host end the session: the call fails with
// ErrFail and the disk has to be opened again.
// Call Flush before WriteMetadata, so that no data written before it is lost with the session.
// A NUL byte, which the C interface cannot take, is refused with ErrInvalidArg.
func (d *Disk) WriteMetadata(key, value string) error {
	if strings.Contains(key, "\x00") || strings.Contains(value, "\x00") {
		return fail("WriteMetadata", ErrInvalidArg, "a NUL byte in the key %q or its value", key)
	}
	return wrap("WriteMetadata", coreWriteMetadata(d.h, key, value))
}
