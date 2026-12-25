// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/AltaStor/librevddk/internal/core"
	"github.com/AltaStor/librevddk/internal/vix"
)

// memDisk is a disk in memory behind the core calls of the disk methods, with a record of the calls.
type memDisk struct {
	data     []byte
	readOnly bool
	closed   bool
	calls    []string // "read 2+3", "write 0+1": the sectors the core was asked for; `set "k"="v"`: a metadata key
}

const memHandle = 7

// useMemDisk puts a disk of the given sectors behind the disk methods, each byte set from its offset, and returns
// a Disk open on it.
func useMemDisk(t *testing.T, sectors uint64) (*Disk, *memDisk) {
	t.Helper()
	m := &memDisk{data: make([]byte, sectors*SectorSize)}
	for i := range m.data {
		m.data[i] = byte(i*7 + i/SectorSize)
	}
	check := func(h, start, count uint64) error {
		switch {
		case h != memHandle || m.closed:
			return vix.New(vix.EInvalidHandle, "", nil)
		case count == 0:
			return nil
		case start >= sectors || count > sectors-start:
			return vix.New(vix.EDiskOutOfRange, "", fmt.Errorf("sectors %d+%d outside %d", start, count, sectors))
		}
		return nil
	}
	read, write, lookup, query, set := coreRead, coreWrite, coreLookupDisk, coreQueryAllocated, coreWriteMetadata
	t.Cleanup(func() {
		coreRead, coreWrite, coreLookupDisk, coreQueryAllocated, coreWriteMetadata = read, write, lookup, query, set
	})
	coreRead = func(h, start uint64, p []byte) error {
		count := uint64(len(p)) / SectorSize
		m.calls = append(m.calls, fmt.Sprintf("read %d+%d", start, count))
		if err := check(h, start, count); err != nil || count == 0 {
			return err
		}
		copy(p, m.data[start*SectorSize:])
		return nil
	}
	coreWrite = func(h, start uint64, p []byte) error {
		count := uint64(len(p)) / SectorSize
		m.calls = append(m.calls, fmt.Sprintf("write %d+%d", start, count))
		if h == memHandle && !m.closed && m.readOnly {
			return vix.New(vix.EFileReadOnly, "", nil)
		}
		if err := check(h, start, count); err != nil || count == 0 {
			return err
		}
		copy(m.data[start*SectorSize:], p)
		return nil
	}
	coreLookupDisk = func(h uint64) bool { return h == memHandle && !m.closed }
	coreQueryAllocated = func(h, start, count, chunk uint64) ([]core.Block, error) {
		m.calls = append(m.calls, fmt.Sprintf("allocated %d+%d chunk %d", start, count, chunk))
		return []core.Block{{Offset: start, Length: chunk}, {Offset: start + 2*chunk, Length: chunk}}, nil
	}
	coreWriteMetadata = func(h uint64, key, value string) error {
		m.calls = append(m.calls, fmt.Sprintf("set %q=%q", key, value))
		if err := check(h, 0, 0); err != nil {
			return err
		}
		if m.readOnly {
			return vix.New(vix.EFileReadOnly, "", nil)
		}
		return nil
	}
	return newDisk(memHandle, core.Info{Sectors: sectors}), m
}

// ReadAt reads as io.ReaderAt reads: whole sectors straight into the buffer, other ranges through whole sectors, and
// a read past the end of the disk returns the part inside it with io.EOF.
func TestReadAt(t *testing.T) {
	const size = 16 * SectorSize
	for _, c := range []struct {
		name    string
		off     int64
		len     int
		wantN   int
		wantErr error
		calls   []string
	}{
		{"whole sectors", 1024, 1536, 1536, nil, []string{"read 2+3"}},
		{"inside one sector", 600, 100, 100, nil, []string{"read 1+1"}},
		{"across sectors", 1000, 1000, 1000, nil, []string{"read 1+3"}},
		{"to the end of the disk", size - 1024, 1024, 1024, nil, []string{"read 14+2"}},
		{"across the end of the disk", size - 1024, 4096, 1024, io.EOF, []string{"read 14+2"}},
		{"across the end, from inside a sector", size - 700, 4096, 700, io.EOF, []string{"read 14+2"}},
		{"at the end of the disk", size, 512, 0, io.EOF, nil},
		{"past the end of the disk", size + 512, 512, 0, io.EOF, nil},
		{"nothing, at the end", size, 0, 0, nil, nil},
		{"nothing, inside", 512, 0, 0, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, m := useMemDisk(t, 16)
			p := make([]byte, c.len)
			n, err := d.ReadAt(p, c.off)
			if n != c.wantN || err != c.wantErr {
				t.Fatalf("ReadAt: %d, %v; want %d, %v", n, err, c.wantN, c.wantErr)
			}
			if n > 0 && !bytes.Equal(p[:n], m.data[c.off:c.off+int64(n)]) {
				t.Fatal("the bytes read are not the disk's")
			}
			if !slices.Equal(m.calls, c.calls) {
				t.Fatalf("core calls %q, want %q", m.calls, c.calls)
			}
		})
	}
}

// ReadAt refuses a negative offset and reports a closed disk, also where it reads nothing.
func TestReadAtRefusals(t *testing.T) {
	d, m := useMemDisk(t, 16)
	if _, err := d.ReadAt(make([]byte, 512), -512); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("negative offset: %v", err)
	}
	m.closed = true
	for _, off := range []int64{0, 16 * SectorSize} {
		if n, err := d.ReadAt(make([]byte, 512), off); n != 0 || !errors.Is(err, ErrInvalidHandle) {
			t.Fatalf("closed disk at %d: %d, %v", off, n, err)
		}
	}
}

// WriteAt writes whole sectors; anything else is refused before the core is called, and the core's refusals keep their
// codes.
func TestWriteAt(t *testing.T) {
	d, m := useMemDisk(t, 16)
	p := bytes.Repeat([]byte{0xA5}, 1024)
	if n, err := d.WriteAt(p, 2048); n != 1024 || err != nil {
		t.Fatalf("WriteAt: %d, %v", n, err)
	}
	if !bytes.Equal(m.data[2048:3072], p) {
		t.Fatal("the disk does not hold the bytes written")
	}
	for _, c := range []struct {
		name string
		len  int
		off  int64
	}{
		{"offset inside a sector", 512, 100},
		{"length not whole sectors", 100, 512},
		{"negative offset", 512, -512},
	} {
		if n, err := d.WriteAt(make([]byte, c.len), c.off); n != 0 || !errors.Is(err, ErrInvalidArg) {
			t.Errorf("%s: %d, %v", c.name, n, err)
		}
	}
	if want := []string{"write 4+2"}; !slices.Equal(m.calls, want) {
		t.Fatalf("core calls %q, want %q", m.calls, want)
	}
	if _, err := d.WriteAt(make([]byte, 1024), 15*SectorSize); !errors.Is(err, ErrDiskOutOfRange) {
		t.Fatalf("write across the end: %v", err)
	}
	m.readOnly = true
	if _, err := d.WriteAt(nil, 0); !errors.Is(err, ErrFileReadOnly) {
		t.Fatalf("empty write on a read-only disk: %v", err)
	}
}

// Allocated passes the range in sectors and returns the core's blocks in bytes.
func TestAllocated(t *testing.T) {
	d, m := useMemDisk(t, 4096)
	got, err := d.Allocated(1<<20, 1<<20, 64<<10)
	if err != nil {
		t.Fatal(err)
	}
	want := []Extent{{1 << 20, 64 << 10}, {1<<20 + 128<<10, 64 << 10}}
	if !slices.Equal(got, want) {
		t.Fatalf("extents %v, want %v", got, want)
	}
	if want := []string{"allocated 2048+2048 chunk 128"}; !slices.Equal(m.calls, want) {
		t.Fatalf("core calls %q, want %q", m.calls, want)
	}
	for _, c := range []struct {
		name               string
		off, length, chunk int64
	}{
		{"offset not whole sectors", 100, 1 << 20, 64 << 10},
		{"negative length", 0, -512, 64 << 10},
		{"no chunk", 0, 1 << 20, 0},
	} {
		if _, err := d.Allocated(c.off, c.length, c.chunk); !errors.Is(err, ErrInvalidArg) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// Info and Size come from what Open learnt.
func TestInfo(t *testing.T) {
	d := newDisk(memHandle, core.Info{
		Sectors: 2048, BiosGeo: [3]uint32{1, 2, 3}, PhysGeo: [3]uint32{4, 5, 6}, AdapterType: 3, NumLinks: 2,
		ParentHint: "vm1.vmdk", UUID: "60 00", LogicalSector: 512, PhysicalSector: 4096,
	})
	want := Info{
		Sectors: 2048, BIOSGeometry: Geometry{1, 2, 3}, PhysicalGeometry: Geometry{4, 5, 6}, AdapterType: AdapterLsiLogic,
		Links: 2, Parent: "vm1.vmdk", UUID: "60 00", LogicalSectorSize: 512, PhysicalSectorSize: 4096,
	}
	if d.Info() != want || d.Size() != 1<<20 {
		t.Fatalf("Info %+v, size %d", d.Info(), d.Size())
	}
}

// The metadata keys come from the core each followed by a NUL, the list ended by one more.
func TestSplitKeys(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"\x00", nil},
		{"CID\x00ddb.uuid\x00\x00", []string{"CID", "ddb.uuid"}},
	} {
		if got := splitKeys([]byte(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}

// WriteMetadata passes the key and the value on as they are. Only a NUL byte, which C text cannot hold, is refused.
func TestWriteMetadata(t *testing.T) {
	d, m := useMemDisk(t, 8)
	for _, kv := range [][2]string{{"toolsVersion", "12389"}, {"my.note", `say "hi" é`}, {"my.empty", ""}, {"my.lines", "a\nb"}} {
		if err := d.WriteMetadata(kv[0], kv[1]); err != nil {
			t.Errorf("%s: %v", kv[0], err)
		}
	}
	want := []string{`set "toolsVersion"="12389"`, `set "my.note"="say \"hi\" é"`, `set "my.empty"=""`, `set "my.lines"="a\nb"`}
	if !slices.Equal(m.calls, want) {
		t.Fatalf("core calls %q, want %q", m.calls, want)
	}
	for _, kv := range [][2]string{{"my\x00note", "x"}, {"my.note", "x\x00"}} {
		if err := d.WriteMetadata(kv[0], kv[1]); !errors.Is(err, ErrInvalidArg) {
			t.Errorf("a NUL byte in %q=%q: %v", kv[0], kv[1], err)
		}
	}
	if len(m.calls) != len(want) {
		t.Errorf("a NUL byte reached the core: %q", m.calls)
	}
	m.readOnly = true
	if err := d.WriteMetadata("my.note", "x"); !errors.Is(err, ErrFileReadOnly) {
		t.Errorf("on a read-only disk: %v", err)
	}
	m.closed = true
	if err := d.WriteMetadata("my.note", "x"); !errors.Is(err, ErrInvalidHandle) {
		t.Errorf("on a closed disk: %v", err)
	}
}

// Without a disk in memory the call reaches the library, which does not know the handle.
func TestWriteMetadataReachesTheLibrary(t *testing.T) {
	if err := newDisk(memHandle, core.Info{}).WriteMetadata("my.note", "x"); !errors.Is(err, ErrInvalidHandle) {
		t.Fatalf("an unknown handle: %v", err)
	}
}
