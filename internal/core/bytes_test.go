// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"slices"
	"testing"
	"time"

	"github.com/AltaStor/librevddk/internal/vix"
)

// ReadBytes, the Go package's Read, answers as Read does and takes whole sectors only (D-A011).
// A slice of no sectors is a read of nothing, never a NULL buffer.
func TestReadBytesChecks(t *testing.T) {
	d := &Disk{nbd: &nbdDisk{}, sectors: 64, path: "[ds] t/t.vmdk"}
	h, err := disks.Add(d)
	if err != nil {
		t.Fatal(err)
	}
	defer disks.Remove(h)
	for _, c := range []struct {
		name  string
		h     uint64
		start uint64
		p     []byte
		want  vix.Code
	}{
		{"partial sectors", h, 0, make([]byte, 100), vix.EInvalidArg},
		{"no sectors", h, 0, []byte{}, vix.OK},
		{"no slice", h, 0, nil, vix.OK},
		{"at the capacity", h, 64, make([]byte, 512), vix.EDiskOutOfRange},
		{"across the end", h, 63, make([]byte, 1024), vix.EDiskOutOfRange},
		{"an unknown handle", h + 1, 0, make([]byte, 512), vix.EInvalidHandle},
	} {
		if got := vix.ToCode(ReadBytes(c.h, c.start, c.p)); got != c.want {
			t.Errorf("%s: code %d, want %d", c.name, got, c.want)
		}
	}
}

// WriteBytes, the Go package's Write, sends the requests Write sends and refuses what Write refuses (D-A011).
// It is a synchronous write: a WriteAsync on the same handle is refused afterwards, as after Write (A15).
func TestWriteBytes(t *testing.T) {
	f := &fakeWriter{}
	h := writableNBD(t, f)
	if err := WriteBytes(h, 2048, make([]byte, 10<<20)); err != nil {
		t.Fatal(err)
	}
	want := [][2]uint64{{1 << 20, 4 << 20}, {5 << 20, 4 << 20}, {9 << 20, 2 << 20}}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("requests %v, want %v", f.writes, want)
	}
	for _, c := range []struct {
		name  string
		start uint64
		p     []byte
		want  vix.Code
	}{
		{"partial sectors", 0, make([]byte, 100), vix.EInvalidArg},
		{"across the end", 64<<11 - 4, make([]byte, 4096), vix.EDiskOutOfRange},
		{"no sectors", 0, nil, vix.OK},
	} {
		if got := vix.ToCode(WriteBytes(h, c.start, c.p)); got != c.want {
			t.Errorf("%s: code %d, want %d", c.name, got, c.want)
		}
	}
	if len(f.writes) != len(want) {
		t.Fatalf("refused writes sent requests: %v", f.writes)
	}
	if !WriteModeMixed(h, true) {
		t.Fatal("an asynchronous write after WriteBytes was not refused")
	}
}

// On a read-only handle WriteBytes answers as Write does, also when it writes nothing.
func TestWriteBytesReadOnly(t *testing.T) {
	d := &Disk{readOnly: true, sectors: 64, path: "[ds] t/t.vmdk", opened: time.Now()}
	h, err := disks.Add(d)
	if err != nil {
		t.Fatal(err)
	}
	defer disks.Remove(h)
	for _, p := range [][]byte{make([]byte, 512), nil} {
		if err := WriteBytes(h, 0, p); vix.ToCode(err) != vix.EFileReadOnly {
			t.Fatalf("%d bytes: %v", len(p), err)
		}
	}
}
