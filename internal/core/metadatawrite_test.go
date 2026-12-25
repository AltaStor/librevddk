// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AltaStor/librevddk/internal/hotadd"
	"github.com/AltaStor/librevddk/internal/nfc"
	"github.com/AltaStor/librevddk/internal/transport"
	"github.com/AltaStor/librevddk/internal/vix"
)

// A key is set on the host after the writes accepted before it, and does not set a new content ID by itself: only the
// first write does, also over a content ID the program set (NET-A005).
func TestWriteMetadata(t *testing.T) {
	f := &fakeWriter{}
	h := writableNBD(t, f)
	for _, kv := range [][2]string{{"toolsVersion", "12389"}, {"my.note", `say "hi", a\b é`}, {"longContentID", strings.Repeat("0", 32)}} {
		if err := WriteMetadata(h, kv[0], kv[1]); err != nil || f.set[kv[0]] != kv[1] {
			t.Fatalf("%s: %v, the host has %q", kv[0], err, f.set[kv[0]])
		}
	}
	if len(f.set) != 3 {
		t.Fatalf("keys set before the first write: %v", f.set)
	}
	if err := write(h, 0, 8); err != nil {
		t.Fatal(err)
	}
	if id := f.set["longContentID"]; len(id) != 32 || id == strings.Repeat("0", 32) {
		t.Fatalf("content ID after the first write: %q", id)
	}
	if err := WriteMetadata(h, "toolsVersion", "2"); err != nil || f.atSet[len(f.atSet)-1] != 1 {
		t.Fatalf("after a write: %v, writes sent before the keys %v", err, f.atSet)
	}
}

// A key waits for the replies of an asynchronous write accepted before it.
func TestWriteMetadataWaitsForWrites(t *testing.T) {
	f := &fakeWriter{entered: make(chan struct{}), hold: make(chan struct{})}
	entered, hold := f.entered, f.hold
	h := writableNBD(t, f)
	written := make(chan error, 1)
	go func() { written <- write(h, 0, 8) }()
	<-entered
	set := make(chan error, 1)
	go func() { set <- WriteMetadata(h, "my.note", "x") }()
	select {
	case err := <-set:
		t.Fatalf("the key was set with a write in flight: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(hold)
	if err := errors.Join(<-written, <-set); err != nil || f.set["my.note"] != "x" {
		t.Fatalf("after the write's reply: %v, %v", err, f.set)
	}
}

// The key and the value reach the host as they are, as the reference sends them: what the host makes of them is its
// answer. A line break is logged, as it can leave the descriptor unreadable (NET-A005).
func TestWriteMetadataSendsTextUnchanged(t *testing.T) {
	lines := captureLog(t)
	log := func() string { return strings.Join(*lines, "\n") }
	f := &fakeWriter{}
	h := writableNBD(t, f)
	for _, kv := range [][2]string{{"", "x"}, {"my.empty", ""}, {"my.note=1", "x"}, {" my note ", " x "}, {"my.long", strings.Repeat("v", 9000)}} {
		if err := WriteMetadata(h, kv[0], kv[1]); err != nil || f.set[kv[0]] != kv[1] {
			t.Errorf("%q: %v, the host has %.20q", kv[0], err, f.set[kv[0]])
		}
	}
	if strings.Contains(log(), "line break") {
		t.Errorf("a line break was logged without one:\n%s", log())
	}
	if err := WriteMetadata(h, "my.lines", "one\ntwo"); err != nil || f.set["my.lines"] != "one\ntwo" || !strings.Contains(log(), "line break") {
		t.Errorf("a line break: %v, the host has %q, log:\n%s", err, f.set["my.lines"], log())
	}
}

// A refusal is the call's result only while the session works. A session the host ends over a key fails every later
// call but Flush and Close, which report data that was not flushed and otherwise return 0, as the reference (NET-A005).
func TestWriteMetadataHostFailures(t *testing.T) {
	f := &fakeWriter{failSet: noSpace}
	h := writableNBD(t, f)
	if err := WriteMetadata(h, "my.note", "x"); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("no space: %v, want 8", err)
	}
	if err := errors.Join(WriteMetadata(h, "my.note", "x"), write(h, 0, 8), Flush(h)); err != nil {
		t.Fatalf("after a refusal: %v", err)
	}

	for _, lost := range []string{"", "data not flushed before", "a write after"} {
		h := writableNBD(t, &fakeWriter{})
		if err := errors.Join(write(h, 0, 8), Flush(h)); err != nil {
			t.Fatal(err)
		}
		if lost == "data not flushed before" {
			if err := write(h, 8, 8); err != nil {
				t.Fatal(err)
			}
		}
		d, _ := disks.Get(h)
		d.nbd.w.s.(*fakeWriter).failSet = nfc.ErrHostEnded
		for i := range 2 {
			if err := WriteMetadata(h, "my.note", "y"); vix.ToCode(err) != vix.EFail {
				t.Fatalf("call %d after the host ended the session: %v, want 1", i, err)
			}
		}
		if lost == "a write after" {
			if err := write(h, 0, 8); vix.ToCode(err) != vix.EHostConnRefused {
				t.Fatalf("a write after it: %v, want 14009", err)
			}
		}
		if ferr, cerr := Flush(h), Close(h); (ferr != nil) != (lost != "") || (cerr != nil) != (lost != "") {
			t.Fatalf("lost %q: Flush %v, Close %v", lost, ferr, cerr)
		}
	}

	h = writableNBD(t, &fakeWriter{failSet: nfc.ErrClosed})
	if err := WriteMetadata(h, "my.note", "x"); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("a lost session: %v, want 14009", err)
	}
}

// Over HotAdd a key is set for the calls of the handle, an empty value included, as the reference answers; the log says
// that the disk's descriptor does not get it (NET-A005).
func TestWriteMetadataOverHotAdd(t *testing.T) {
	lines := captureLog(t)
	log := func() string { return strings.Join(*lines, "\n") }
	d := &Disk{conn: &Connection{disks: map[uint64]*Disk{}}, mode: transport.HotAdd, path: "[ds] t/t.vmdk", att: &hotadd.Attachment{}, sectors: 64, opened: time.Now()}
	d.md.once.Do(func() { // as built from the descriptors at the first metadata call
		d.md.keys, d.md.vals = []string{"adapterType", "toolsVersion", "uuid"}, map[string]string{"adapterType": "lsilogic", "toolsVersion": "1", "uuid": "60"}
	})
	h, err := disks.Add(d)
	if err != nil {
		t.Fatal(err)
	}
	defer disks.Remove(h)
	for _, kv := range [][2]string{{"my.note", "x"}, {"toolsVersion", "12389"}, {"my.empty", ""}} {
		if err := WriteMetadata(h, kv[0], kv[1]); err != nil {
			t.Fatalf("%s: %v", kv[0], err)
		}
		if v, err := ReadMetadata(h, kv[0]); err != nil || v != kv[1] {
			t.Fatalf("%s read back: %q, %v", kv[0], v, err)
		}
	}
	if b, err := MetadataKeys(h); err != nil || string(b) != "adapterType\x00my.empty\x00my.note\x00toolsVersion\x00uuid\x00\x00" {
		t.Fatalf("keys %q, %v", b, err)
	}
	if n := strings.Count(log(), "does not reach its descriptor"); n != 3 {
		t.Fatalf("%d of 3 calls were logged as not stored:\n%s", n, log())
	}
	if err := errors.Join(Shrink(h), Defragment(h)); err != nil {
		t.Fatalf("Shrink and Defragment over HotAdd: %v", err)
	}
}

// Shrink and Defragment have nothing to do on a datastore's disk: 0, with nothing sent to the host and a line in the log.
func TestShrinkAndDefragmentDoNothing(t *testing.T) {
	lines := captureLog(t)
	log := func() string { return strings.Join(*lines, "\n") }
	f := &fakeWriter{}
	h := writableNBD(t, f)
	if err := errors.Join(Shrink(h), Defragment(h)); err != nil {
		t.Fatal(err)
	}
	if len(f.set)+len(f.writes)+f.flushes != 0 {
		t.Fatalf("sent to the host: keys %v, writes %v, %d flushes", f.set, f.writes, f.flushes)
	}
	if n := strings.Count(log(), "applies to hosted disks only"); n != 2 {
		t.Fatalf("%d of 2 calls were logged:\n%s", n, log())
	}
}
