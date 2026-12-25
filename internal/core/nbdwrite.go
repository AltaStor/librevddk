// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/nfc"
	"github.com/AltaStor/librevddk/internal/vix"
)

// Writes over NBDSSL and NBD (D-A002, D-A008): one NFC session and no read-ahead. Write requests of several calls
// may be in flight together, and an asynchronous write is sent by a goroutine of the handle after its call has
// returned; a read, a flush and Close wait for every write accepted before them and run alone. The first write sets
// a new content ID; the first failed write or flush is what Flush and Close return.

// nfcWriter is what a disk open for writing uses of its NFC session.
type nfcWriter interface {
	DDBSet(handle uint64, key, value string) error
	WriteStart(handle, off uint64, data []byte) (writeReply, error)
	Flush(handle uint64) error
	CloseDisk(handle uint64) error
	Close() error
	Err() error
}

// writeReply is a write request in flight: Wait returns with its reply.
type writeReply interface{ Wait() error }

// nfcSession is an NFC session as a disk open for writing uses it.
type nfcSession struct{ *nfc.Conn }

func (s nfcSession) WriteStart(handle, off uint64, data []byte) (writeReply, error) {
	o, err := s.Conn.WriteStart(handle, off, data)
	if err != nil {
		return nil, err
	}
	return o, nil
}

// errSessionEnded answers every call after the session of a disk open for writing has ended (D-A002).
var errSessionEnded = errors.New("the NFC session has ended; any data written since the last successful Flush is undefined")

// nbdWrite is the state of a disk open for writing over NBDSSL or NBD.
type nbdWrite struct {
	s      nfcWriter
	handle uint64
	// io is held shared by each write from the time it is accepted until its replies have come, so several are in
	// flight together (D-A008), and alone by a read, a flush and Close: they wait for every write accepted before
	// them, and no write is accepted meanwhile. It is taken before mu and qmu.
	io       sync.RWMutex
	mu       sync.Mutex // the fields below; the requests of one call go out one after the other
	cidSet   bool       // the new content ID is set (before the first write)
	ended    bool       // the host ended the session after a failed write, or the session was lost
	firstErr error      // the first failed write or flush; Flush and Close return it
	dirty    bool       // data was sent since the last successful flush
	idleEnd  bool       // the session ended over a descriptor key with no such data, so Flush and Close have no loss to report

	qmu     sync.Mutex    // the queue of asynchronous writes
	queued  []queuedWrite // accepted and not yet sent, in the order they were accepted
	sending bool          // a goroutine is sending the queue
}

// queuedWrite is an asynchronous write accepted and not yet sent.
type queuedWrite struct {
	p    []byte
	off  int64
	done func(error)
}

// read runs a read of the disk with no write in flight. Once the session has ended a read answers as a read of a
// read-only open does: 1 when the host ended it (NBD-0033), 14009 when it was lost (NBD-0002).
func (w *nbdWrite) read(read func() error) error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return w.endedErr()
	}
	return read()
}

// endedErr is errSessionEnded with the reason the session ended: the session's own error, or the end of the session
// the host sends after a refused write (NET-A002).
func (w *nbdWrite) endedErr() error {
	var he *nfc.HostError
	switch err := w.s.Err(); {
	case err != nil:
		return fmt.Errorf("%w: %w", errSessionEnded, err)
	case errors.As(w.firstErr, &he):
		return fmt.Errorf("%w: %w", errSessionEnded, nfc.ErrHostEnded)
	}
	return errSessionEnded
}

// sessionEnded reports whether the handle's write path has seen its session end.
func (w *nbdWrite) sessionEnded() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ended
}

// write sends len(p) bytes at byte offset off and waits for the replies.
func (w *nbdWrite) write(p []byte, off int64) error { return w.start(p, off)() }

// start sends len(p) bytes at byte offset off and returns without waiting for the replies. The returned wait, called
// once, returns when every reply has come, with the first error; p must stay unchanged until then.
func (w *nbdWrite) start(p []byte, off int64) (wait func() error) {
	w.io.RLock()
	sent, err := w.sendCall(p, off)
	return func() error { return w.finish(sent, err) }
}

// queue accepts an asynchronous write of len(p) bytes at byte offset off and returns at once (D-A008). A goroutine
// of the handle sends the accepted writes in the order they were accepted, and done is called from a goroutine of
// its own with the write's result once its replies have come; p must stay unchanged until then. While a read, a
// flush or Close of the handle runs or waits, queue waits for it.
func (w *nbdWrite) queue(p []byte, off int64, done func(error)) {
	w.io.RLock()
	w.qmu.Lock()
	w.queued = append(w.queued, queuedWrite{p: p, off: off, done: done})
	run := !w.sending
	w.sending = true
	w.qmu.Unlock()
	if run {
		go w.sendQueued()
	}
}

// sendQueued sends the queued writes one after the other until none is left. The replies of each are waited for on
// a goroutine of its own, so the next write's requests go out meanwhile, up to the session's limit.
func (w *nbdWrite) sendQueued() {
	for {
		w.qmu.Lock()
		if len(w.queued) == 0 {
			w.sending = false
			w.qmu.Unlock()
			return
		}
		q := w.queued[0]
		w.queued[0] = queuedWrite{}
		w.queued = w.queued[1:]
		w.qmu.Unlock()
		sent, err := w.sendCall(q.p, q.off)
		go func() { q.done(w.finish(sent, err)) }()
	}
}

// sendCall sends the requests of one write: in requests of at most nfc.MaxWriteRequest bytes, after setting a new
// content ID before the first write of the open.
func (w *nbdWrite) sendCall(p []byte, off int64) ([]writeReply, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var sent []writeReply
	err := w.send(p, off, &sent)
	return sent, err
}

// finish waits for the replies of one write's requests and records a failure; the write then no longer holds back
// reads, flushes and Close. It returns the write's first error.
func (w *nbdWrite) finish(sent []writeReply, err error) error {
	for _, r := range sent {
		if rerr := r.Wait(); rerr != nil && err == nil {
			err = rerr
		}
	}
	if err != nil && !errors.Is(err, errSessionEnded) {
		w.mu.Lock()
		w.failed(err)
		w.mu.Unlock()
	}
	w.io.RUnlock()
	return err
}

// send sends the requests of one write, adding each to sent; w.mu is held. A request that cannot be sent ends the
// call: the requests sent before it stay in flight.
func (w *nbdWrite) send(p []byte, off int64, sent *[]writeReply) error {
	if w.ended {
		w.idleEnd = false // this write is lost, and Flush and Close say so
		return errSessionEnded
	}
	if !w.cidSet {
		id, err := newContentID()
		if err == nil {
			err = w.s.DDBSet(w.handle, "longContentID", id)
		}
		if err != nil {
			return fmt.Errorf("setting a new content ID before the first write: %w", err)
		}
		w.cidSet = true
	}
	for done := 0; done < len(p); done += nfc.MaxWriteRequest {
		end := min(done+nfc.MaxWriteRequest, len(p))
		r, err := w.s.WriteStart(w.handle, uint64(off)+uint64(done), p[done:end])
		if err != nil {
			return err
		}
		w.dirty = true
		*sent = append(*sent, r)
	}
	return nil
}

// failed records a failed write; w.mu is held. The first error is kept for Flush and Close, and after a refused
// write the host ends the session (NET-A002). With several writes in flight, a write the host refused can be
// recorded after another that failed only because the host then ended the session; the refusal is kept, as it says
// why the session ended.
func (w *nbdWrite) failed(err error) {
	var he *nfc.HostError
	refused := errors.As(err, &he)
	if w.firstErr == nil || refused && !errors.As(w.firstErr, &he) {
		w.firstErr = err
	}
	if refused || w.s.Err() != nil {
		w.ended = true
	}
}

// setKey sets a descriptor key with no write in flight: every write accepted before it has its replies. As the
// reference, it leaves the content ID alone (NET-A005). A refusal that leaves the session working is the call's result
// only. When the host ends the session over the key, Flush and Close return 0 as the reference's do, unless data was
// sent since the last successful flush: that data is undefined, as after a failed write (D-A002).
func (w *nbdWrite) setKey(key, value string) error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return w.endedErr()
	}
	err := w.s.DDBSet(w.handle, key, value)
	if err != nil && w.s.Err() != nil {
		w.idleEnd = !w.dirty && w.firstErr == nil
		w.ended = true
		if !w.idleEnd {
			w.failed(err)
		}
	}
	return err
}

// flush sends the flush message and waits for its reply. After a failed write or flush it returns that error: the
// data written before it may not be stored, whatever later flushes answer.
func (w *nbdWrite) flush() error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.flushLocked()
}

func (w *nbdWrite) flushLocked() error {
	if w.idleEnd {
		return nil
	}
	if w.ended {
		if w.firstErr != nil {
			return w.firstErr
		}
		return errSessionEnded
	}
	if err := w.s.Flush(w.handle); err != nil {
		var he *nfc.HostError
		if w.firstErr == nil {
			w.firstErr = err
		}
		if !errors.As(err, &he) {
			w.ended = true // the session was lost
		}
		return err
	}
	w.dirty = false
	return w.firstErr
}

// close flushes, closes the file and ends the session, where VMware's library sends no flush at Close. A failed
// flush still closes the file; Close then returns the first error of the handle.
func (w *nbdWrite) close(path string) error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	var ferr error
	if !w.ended {
		ferr = w.flushLocked()
	}
	if w.ended || w.s.Err() != nil {
		w.s.Close()
		switch {
		case w.idleEnd:
			return nil
		case w.firstErr != nil:
			return w.firstErr
		}
		return errSessionEnded
	}
	err := w.s.CloseDisk(w.handle)
	if cerr := w.s.Close(); err == nil {
		err = cerr
	}
	if ferr != nil {
		return ferr
	}
	if err != nil {
		logx.Close.NFC().Warnf("%s: closing the file after the writes: %v", path, err)
	}
	return err
}

// newContentID is a new longContentID: 32 lower-case hexadecimal digits from the system's random source.
func newContentID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// nbdWriteCode is the code of a failed write, flush or Close of a disk open for writing: 8 when the host ran out of
// space, as VMware's library answers (NET-A002); 7 for any other refusal; 14009 when the session is lost or was
// ended by the host.
func nbdWriteCode(err error) vix.Code {
	var he *nfc.HostError
	switch {
	case errors.As(err, &he) && he.NoSpace():
		return vix.EDiskFull
	case errors.As(err, &he):
		return vix.EFileError
	}
	return vix.EHostConnRefused
}
