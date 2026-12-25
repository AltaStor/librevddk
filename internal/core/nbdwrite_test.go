// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/AltaStor/librevddk/internal/nfc"
	"github.com/AltaStor/librevddk/internal/transport"
	"github.com/AltaStor/librevddk/internal/vix"
)

// fakeWriter plays the host's side of a writable NFC session for the core's write path, with the failures NET-A002
// recorded: a write refused for lack of space (after which the host ends the session), a refused flush, a lost
// session.
type fakeWriter struct {
	mu       sync.Mutex // requests sent from several goroutines
	set      map[string]string
	writes   [][2]uint64 // offset and length of every request
	flushes  int
	closed   []string      // "file", "session"
	failNext error         // the next write fails with this
	failFl   error         // the next flush fails with this
	failSet  error         // the next key set fails with this
	atSet    []int         // requests sent before each key set
	err      error         // the session's error once it ended
	entered  chan struct{} // closed when the first write is sent, if set
	hold     chan struct{} // the reply to the first write waits for it, if set
	block    chan struct{} // every write waits for it before it is sent, if set
	atFlush  []int         // requests sent before each flush
}

func (f *fakeWriter) DDBSet(_ uint64, key, value string) error {
	if f.err != nil {
		return f.err
	}
	if err := f.failSet; err != nil {
		f.failSet = nil
		var he *nfc.HostError
		if !errors.As(err, &he) {
			f.err = err // the session is gone
		}
		return err
	}
	if f.set == nil {
		f.set = map[string]string{}
	}
	f.set[key] = value
	f.atSet = append(f.atSet, len(f.writes))
	return nil
}

// WriteStart sends a request; its reply is ready at once, or, for the first request after hold was set, once hold is
// closed. A request sent after a failure fails as the session does.
func (f *fakeWriter) WriteStart(_ uint64, off uint64, data []byte) (writeReply, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.writes = append(f.writes, [2]uint64{off, uint64(len(data))})
	r := &fakeReply{}
	if f.hold != nil {
		close(f.entered)
		r.hold, f.hold = f.hold, nil
	}
	if err := f.failNext; err != nil {
		f.failNext = nil
		r.err = err
		var he *nfc.HostError
		if errors.As(err, &he) {
			f.err = nfc.ErrHostEnded // the host ends the session after a refused write
		} else {
			f.err = err
		}
	}
	return r, nil
}

// sentWithin waits until n requests were sent or the time is up, and returns how many were.
func (f *fakeWriter) sentWithin(n int, limit time.Duration) int {
	for end := time.Now().Add(limit); ; time.Sleep(time.Millisecond) {
		f.mu.Lock()
		got := len(f.writes)
		f.mu.Unlock()
		if got >= n || time.Now().After(end) {
			return got
		}
	}
}

// fakeReply is a write request of fakeWriter in flight.
type fakeReply struct {
	hold chan struct{}
	err  error
}

func (r *fakeReply) Wait() error {
	if r.hold != nil {
		<-r.hold
	}
	return r.err
}

func (f *fakeWriter) Flush(uint64) error {
	if f.err != nil {
		return f.err
	}
	f.flushes++
	f.mu.Lock()
	f.atFlush = append(f.atFlush, len(f.writes))
	f.mu.Unlock()
	if err := f.failFl; err != nil {
		f.failFl = nil
		return err
	}
	return nil
}

func (f *fakeWriter) CloseDisk(uint64) error { f.closed = append(f.closed, "file"); return f.err }
func (f *fakeWriter) Close() error           { f.closed = append(f.closed, "session"); return nil }
func (f *fakeWriter) Err() error             { return f.err }

var noSpace = &nfc.HostError{Kind: 10, Status: 0x0d0a}

// writableNBD registers a writable NBD handle of 64 MiB over a fake session.
func writableNBD(t *testing.T, f *fakeWriter) uint64 {
	t.Helper()
	c := &Connection{disks: map[uint64]*Disk{}}
	d := &Disk{conn: c, mode: transport.NBDSSL, path: "[ds] t/t.vmdk", nbd: &nbdDisk{w: &nbdWrite{s: f}}, sectors: 64 << 11, opened: time.Now()}
	h, err := disks.Add(d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { disks.Remove(h) })
	return h
}

func write(h, start, count uint64) error {
	buf := make([]byte, count*512)
	return Write(h, start, count, unsafe.Pointer(&buf[0]))
}

// The first write sets a new content ID; a call larger than 4 MiB becomes several requests, in order; Close flushes,
// then closes the file and the session (D-A002).
func TestNBDWriteRequests(t *testing.T) {
	f := &fakeWriter{}
	h := writableNBD(t, f)
	if err := write(h, 2048, 20480); err != nil { // 10 MiB
		t.Fatal(err)
	}
	if err := write(h, 0, 8); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(f.set["longContentID"]) || len(f.set) != 1 {
		t.Errorf("descriptor keys set: %v", f.set)
	}
	want := [][2]uint64{{1 << 20, 4 << 20}, {5 << 20, 4 << 20}, {9 << 20, 2 << 20}, {0, 4096}}
	if len(f.writes) != len(want) {
		t.Fatalf("requests %v, want %v", f.writes, want)
	}
	for i := range want {
		if f.writes[i] != want[i] {
			t.Fatalf("requests %v, want %v", f.writes, want)
		}
	}
	if err := write(h, 64<<11-4, 8); vix.ToCode(err) != vix.EDiskOutOfRange || len(f.writes) != 4 {
		t.Fatalf("a write past the end: %v, %d requests", err, len(f.writes))
	}
	if err := Close(h); err != nil {
		t.Fatal(err)
	}
	if f.flushes != 1 || len(f.closed) != 2 || f.closed[0] != "file" {
		t.Errorf("Close: %d flushes, closed %v", f.flushes, f.closed)
	}
}

// An open that writes nothing keeps the disk's content ID.
func TestNBDNoWriteKeepsContentID(t *testing.T) {
	f := &fakeWriter{}
	h := writableNBD(t, f)
	if err := Flush(h); err != nil {
		t.Fatal(err)
	}
	if err := Close(h); err != nil {
		t.Fatal(err)
	}
	if len(f.set) != 0 {
		t.Errorf("keys set without a write: %v", f.set)
	}
}

// A write refused for lack of space answers 8; the host then ends the session, so later writes answer 14009 and
// reads 1, as a read of a read-only open answers when the host ends its session (NBD-0033). Flush and Close return
// the first error, where the reference returns 0 (NET-A002, D-A002). The note on the host's NFC memory is left out:
// the failed write is the reason.
func TestNBDWriteNoSpace(t *testing.T) {
	f := &fakeWriter{failNext: noSpace}
	h := writableNBD(t, f)
	if err := write(h, 0, 8); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Write: %v, want 8", err)
	}
	if err := write(h, 8, 8); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("Write after the failed write: %v, want 14009", err)
	}
	logged := captureLevels(t)
	buf := make([]byte, 512)
	if err := Read(h, 0, 1, unsafe.Pointer(&buf[0])); vix.ToCode(err) != vix.EFail {
		t.Fatalf("Read after the failed write: %v, want 1", err)
	}
	for _, l := range *logged {
		if strings.Contains(l.text, "NFC memory") {
			t.Errorf("note logged after a failed write: %s", l.text)
		}
	}
	if err := Flush(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Flush after the failed write: %v, want 8", err)
	}
	if err := Close(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Close after the failed write: %v, want 8", err)
	}
	if len(f.closed) != 1 || f.closed[0] != "session" {
		t.Errorf("Close closed %v; the host had ended the session", f.closed)
	}
}

// A refused flush leaves the session working: later writes are sent, and Flush and Close keep returning the
// refusal, as the data written before it may not be stored.
func TestNBDFlushNoSpace(t *testing.T) {
	f := &fakeWriter{failFl: &nfc.HostError{Kind: 14, Status: 0x0d0a}}
	h := writableNBD(t, f)
	if err := write(h, 0, 8); err != nil {
		t.Fatal(err)
	}
	if err := Flush(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Flush: %v, want 8", err)
	}
	if err := write(h, 8, 8); err != nil {
		t.Fatalf("Write after the refused flush: %v", err)
	}
	if err := Flush(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("a later Flush: %v, want the first error", err)
	}
	if err := Close(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Close: %v, want the first error", err)
	}
	if len(f.closed) != 2 {
		t.Errorf("Close closed %v; the session was still working", f.closed)
	}
}

// Another refusal answers 7; a lost session answers 14009 for the call in flight and every later call.
func TestNBDWriteOtherFailures(t *testing.T) {
	f := &fakeWriter{failNext: &nfc.HostError{Kind: 10, Status: 0x0400}}
	h := writableNBD(t, f)
	if err := write(h, 0, 8); vix.ToCode(err) != vix.EFileError {
		t.Fatalf("Write refused by the host: %v, want 7", err)
	}
	Close(h)

	f = &fakeWriter{failNext: errors.New("nfc: reply header: connection reset by peer")}
	h = writableNBD(t, f)
	if err := write(h, 0, 8); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("Write on a lost session: %v, want 14009", err)
	}
	buf := make([]byte, 512)
	if err := Read(h, 0, 1, unsafe.Pointer(&buf[0])); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("Read on a lost session: %v, want 14009", err)
	}
	if err := Flush(h); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("Flush on a lost session: %v, want 14009", err)
	}
	if err := Close(h); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("Close on a lost session: %v, want 14009", err)
	}
}

// A read of a disk open for writing whose session the host ends on its own answers 1, as a read of a read-only open
// does (NBD-0033), and the note on the host's NFC memory is logged once.
func TestNBDReadWhenHostEnds(t *testing.T) {
	if code := nbdReadCode(nfc.ErrHostEnded); code != vix.EFail {
		t.Fatalf("a read the host ended: %d, want 1", code)
	}
	logged := captureLevels(t)
	n := &nbdDisk{w: &nbdWrite{s: &fakeWriter{err: nfc.ErrHostEnded}}}
	n.noteSessionEnded(nfc.ErrHostEnded)
	n.noteSessionEnded(nfc.ErrHostEnded)
	notes := 0
	for _, l := range *logged {
		if strings.Contains(l.text, "NFC memory") {
			notes++
		}
	}
	if notes != 1 {
		t.Errorf("%d notes, want 1: %v", notes, *logged)
	}
}

// A ReadAsync of a disk open for writing waits for the write in flight, then answers as Read does: here the write is
// refused for lack of space and the host ends the session, so the read answers 1 (D-A002).
func TestNBDReadAsyncWaitsForWrite(t *testing.T) {
	hold := make(chan struct{})
	f := &fakeWriter{failNext: noSpace, entered: make(chan struct{}), hold: hold}
	h := writableNBD(t, f)
	wrote := make(chan error, 1)
	go func() { wrote <- write(h, 0, 8) }()
	<-f.entered

	buf := make([]byte, 512)
	read := make(chan error, 1)
	if !ReadAsync(h, 0, 1, unsafe.Pointer(&buf[0]), func(err error) { read <- err }) {
		t.Fatal("ReadAsync returned not ok")
	}
	select {
	case err := <-read:
		t.Fatalf("ReadAsync finished with the write still in flight: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(hold)
	if err := <-wrote; vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Write: %v, want 8", err)
	}
	select {
	case err := <-read:
		if vix.ToCode(err) != vix.EFail {
			t.Fatalf("ReadAsync after the refused write: %v, want 1", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadAsync did not finish after the write")
	}
	Close(h)
}

// A content ID that cannot be set fails the write with nothing written.
func TestNBDContentIDFailure(t *testing.T) {
	f := &fakeWriter{err: errors.New("nfc: send: broken pipe")}
	h := writableNBD(t, f)
	if err := write(h, 0, 8); vix.ToCode(err) != vix.EHostConnRefused || len(f.writes) != 0 {
		t.Fatalf("Write: %v with %d requests", err, len(f.writes))
	}
	Close(h)
}

// writeAsync starts a WriteAsync of count sectors at start and returns the channel its callback reports to.
func writeAsync(t *testing.T, h, start, count uint64) chan error {
	t.Helper()
	buf := make([]byte, count*512)
	done := make(chan error, 1)
	if err := WriteAsync(h, start, count, unsafe.Pointer(&buf[0]), func(err error) { done <- err }); err != nil {
		t.Fatalf("WriteAsync: %v", err)
	}
	return done
}

// WriteAsync calls back when the write's replies have come, from a library goroutine (D-A008, NET-A002 NW3). Writes
// of several calls are in flight together; Wait and Flush wait for them.
func TestNBDWriteAsyncInFlight(t *testing.T) {
	hold := make(chan struct{})
	f := &fakeWriter{entered: make(chan struct{}), hold: hold}
	h := writableNBD(t, f)
	first := writeAsync(t, h, 0, 8)
	second := writeAsync(t, h, 2048, 16384) // 8 MiB, two requests
	if n := f.sentWithin(3, 5*time.Second); n != 3 {
		t.Fatalf("%d requests sent; the second call must not wait for the first one's reply", n)
	}
	select {
	case err := <-first:
		t.Fatalf("the callback ran before the host answered: %v", err)
	default:
	}
	if err := <-second; err != nil {
		t.Fatalf("second WriteAsync: %v", err)
	}
	waited, flushed := make(chan error, 1), make(chan error, 1)
	go func() { waited <- Wait(h) }()
	go func() { flushed <- Flush(h) }()
	select {
	case <-waited:
		t.Fatal("Wait returned with a write in flight")
	case <-flushed:
		t.Fatal("Flush returned with a write in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(hold)
	if err := <-first; err != nil {
		t.Fatalf("first WriteAsync: %v", err)
	}
	if err := <-waited; err != nil {
		t.Fatal(err)
	}
	if err := <-flushed; err != nil || f.flushes != 1 {
		t.Fatalf("Flush: %v, %d flushes", err, f.flushes)
	}
	buf := make([]byte, 512)
	if err := Write(h, 0, 1, unsafe.Pointer(&buf[0])); vix.ToCode(err) != vix.EAsyncMixedMode {
		t.Fatalf("Write after WriteAsync: %v", err)
	}
	if err := Close(h); err != nil {
		t.Fatal(err)
	}
}

// A WriteAsync refused before anything is sent calls back before it returns.
func TestNBDWriteAsyncRefusedAtOnce(t *testing.T) {
	f := &fakeWriter{}
	h := writableNBD(t, f)
	buf := make([]byte, 512)
	var got error
	called := false
	if err := WriteAsync(h, 64<<11-1, 2, unsafe.Pointer(&buf[0]), func(err error) { got, called = err, true }); err != nil {
		t.Fatal(err)
	}
	if !called || vix.ToCode(got) != vix.EDiskOutOfRange || len(f.writes) != 0 {
		t.Fatalf("a write past the end: called %v with %v, %d requests", called, got, len(f.writes))
	}
	called = false
	if err := WriteAsync(h, 0, 1, nil, func(err error) { got, called = err, true }); err != nil || !called || vix.ToCode(got) != vix.EInvalidArg {
		t.Fatalf("a NULL buffer: %v, called %v with %v", err, called, got)
	}
	Close(h)
}

// With writes in flight, the one the host refuses for lack of space can complete after another that failed only
// because the host then ended the session: Flush and Close still return the refusal, 8 (NET-A002).
func TestNBDWriteAsyncKeepsTheRefusal(t *testing.T) {
	hold := make(chan struct{})
	f := &fakeWriter{failNext: noSpace, entered: make(chan struct{}), hold: hold}
	h := writableNBD(t, f)
	refused := writeAsync(t, h, 0, 8)
	if err := <-writeAsync(t, h, 8, 8); vix.ToCode(err) != vix.EHostConnRefused {
		t.Fatalf("the write after the refused one: %v, want 14009", err)
	}
	close(hold)
	if err := <-refused; vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("the refused write: %v, want 8", err)
	}
	if err := Flush(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Flush: %v, want 8", err)
	}
	if err := Close(h); vix.ToCode(err) != vix.EDiskFull {
		t.Fatalf("Close: %v, want 8", err)
	}
}

// WriteAsync returns after its checks, before anything is sent, as VMware's library returns (D-A008, NBD-A005). The
// accepted writes go out in the order of the calls, and a Flush waits for every write accepted before it, also for
// those not yet sent.
func TestNBDWriteAsyncReturnsAtOnce(t *testing.T) {
	block := make(chan struct{})
	f := &fakeWriter{block: block}
	h := writableNBD(t, f)
	returned := make(chan []chan error, 1)
	go func() {
		var calls []chan error
		for i := range uint64(4) {
			calls = append(calls, writeAsync(t, h, i*8, 8))
		}
		returned <- calls
	}()
	var calls []chan error
	select {
	case calls = <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("WriteAsync waited for its write to be sent")
	}
	flushed := make(chan error, 1)
	go func() { flushed <- Flush(h) }()
	select {
	case err := <-calls[0]:
		t.Fatalf("a callback ran before the write was sent: %v", err)
	case err := <-flushed:
		t.Fatalf("Flush returned before the writes accepted before it were sent: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(block)
	for i, c := range calls {
		if err := <-c; err != nil {
			t.Fatalf("WriteAsync %d: %v", i, err)
		}
	}
	if err := <-flushed; err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	writes, atFlush := f.writes, f.atFlush
	f.mu.Unlock()
	for i, w := range writes {
		if w != [2]uint64{uint64(i) * 4096, 4096} {
			t.Fatalf("requests %v, not in the order of the calls", writes)
		}
	}
	if len(atFlush) != 1 || atFlush[0] != 4 {
		t.Fatalf("the flush came after %v requests, want 4", atFlush)
	}
	if err := Close(h); err != nil {
		t.Fatal(err)
	}
}
