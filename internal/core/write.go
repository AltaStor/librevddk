// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/AltaStor/librevddk/internal/config"
	"github.com/AltaStor/librevddk/internal/hotadd"
	"github.com/AltaStor/librevddk/internal/lifecycle"
	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/transport"
	"github.com/AltaStor/librevddk/internal/vix"
	"github.com/AltaStor/librevddk/internal/vsphere"
)

// Writes (D-A001): off until a switch outside the program turns them on, and then only to the current disk of a
// powered-off VM opened without a snapshot. Every other handle is read-only and answers as the reference answers on
// a read-only handle.

// writeFamily returns the family whose switch turns writes over m on (D-A001): HotAdd (D-A003), or NBDSSL and NBD
// (D-A002).
func writeFamily(m transport.Mode) (lifecycle.Family, bool) {
	switch m {
	case transport.HotAdd:
		return lifecycle.HotAdd, true
	case transport.NBDSSL, transport.NBD:
		return lifecycle.NBD, true
	}
	return "", false
}

// writeModes returns the listed transports a disk may be written over, in the list's order: those whose family's
// switch is on. When there is none, the reason names the switches of the listed families that are off.
func writeModes(ms []transport.Mode) ([]transport.Mode, error) {
	var out []transport.Mode
	var off []lifecycle.Family
	for _, m := range ms {
		f, ok := writeFamily(m)
		if !ok {
			continue
		}
		if on, _ := lifecycle.Global.Writes(f); on {
			out = append(out, m)
		} else if !slices.Contains(off, f) {
			off = append(off, f)
		}
	}
	switch {
	case len(out) > 0:
		return out, nil
	case len(off) == 0:
		return nil, codeErr(vix.ENotSupported, "writes go over HotAdd, NBDSSL or NBD; the transport list %v has none of them", ms)
	}
	reasons := make([]string, len(off))
	for i, f := range off {
		reasons[i] = lifecycle.OffReason(f)
	}
	return nil, codeErr(vix.ENotSupported, "%s", strings.Join(reasons, "; "))
}

// writeScope applies the rules of D-A001 to an open for writing, before any transport is tried: no snapshot named,
// the VM powered off, the disk's current top file, a dependent flat, sparse or SE sparse disk that is not encrypted
// and not shared for multi-writer access. Writing a snapshot point, a running VM's disk or a file below the top of
// the chain corrupts the chain or the VM (HOTADD-A001). A multi-writer disk of a powered-off VM may be in use by
// another VM that is running (SECURITY-REVIEW-26.11.27, finding 1).
func writeScope(det vsphere.DiskDetails, path string) error {
	switch {
	case det.Snapshot != "":
		return fmt.Errorf("a disk is written only without a snapshot named")
	case !det.PoweredOff:
		return fmt.Errorf("a disk is written only while its virtual machine is powered off")
	case det.RDM:
		return fmt.Errorf("a raw device mapping is never written")
	case det.Encrypted:
		return fmt.Errorf("an encrypted disk is never written")
	case det.Independent:
		return fmt.Errorf("an independent disk is never written")
	case det.MultiWriter:
		return fmt.Errorf("a disk shared for multi-writer access is never written: another virtual machine may be using it")
	case det.BackingKind != "flat" && det.BackingKind != "sparse" && det.BackingKind != "sesparse":
		return fmt.Errorf("a disk with %q backing is never written", det.BackingKind)
	case !det.Top:
		return fmt.Errorf("%s is not the current top file of its disk; only that file is written", path)
	}
	return nil
}

// errNoRoom: the datastore of a disk opened for writing over HotAdd may not hold what the write can still add
// (D-A004). A datastore that fills during a HotAdd write stops the worker VM instead of failing a call
// (HOTADD-A003).
var errNoRoom = errors.New("the datastore may not hold the write")

// spaceCheckMode reads OpenVDDK.hotadd.write.spaceCheck: "refuse" (the default), "warn" or "off" (D-A004). Any
// other value keeps the default and is logged.
func spaceCheckMode(cfg *config.Config) string {
	v, ok := cfg.Get("OpenVDDK.hotadd.write.spaceCheck")
	if !ok {
		return "refuse"
	}
	switch m := strings.ToLower(strings.TrimSpace(v)); m {
	case "refuse", "warn", "off":
		return m
	}
	logx.OpenEx.Warnf("OpenVDDK.hotadd.write.spaceCheck = %q is not refuse, warn or off; using refuse", v)
	return "refuse"
}

// growable reports whether a disk's top file grows on its datastore as it is written: a thin flat disk, or any
// delta. A thick flat base disk never grows (D-A004 point 1).
func growable(det vsphere.DiskDetails) bool {
	return vsphere.IsDelta(det) || det.BackingKind == "flat" && det.Thin
}

// checkWriteSpace runs D-A004's check before a disk is attached for writing over HotAdd: the room the disk's top
// file may still need against its datastore's free space, both read after a refresh. Under "refuse" a shortfall,
// or a value that cannot be read, is errNoRoom; under "warn" it is logged and the open goes on.
func checkWriteSpace(ctx context.Context, sess *vsphere.Session, det vsphere.DiskDetails, path, mode string) error {
	if mode == "off" || !growable(det) {
		return nil
	}
	sp, err := sess.WriteSpace(ctx, det)
	for _, c := range sp.Cached {
		logx.OpenEx.Warnf("%s: the free-space check uses vCenter's cached value of %s", path, c)
	}
	var problem string
	switch {
	case err != nil:
		problem = fmt.Sprintf("%s: the free-space check could not read %v", path, err)
	case sp.Need > sp.Free:
		problem = fmt.Sprintf("%s may grow by up to %s on datastore %s, which has %s free", path, mibText(sp.Need), sp.Datastore, mibText(sp.Free))
	default:
		logx.OpenEx.Infof("%s may grow by up to %s on datastore %s, which has %s free", path, mibText(sp.Need), sp.Datastore, mibText(sp.Free))
		return nil
	}
	const why = "a datastore that fills during a write over HotAdd stops the worker VM instead of failing a call, while NBDSSL and NBD report it as an error"
	if mode == "warn" {
		logx.OpenEx.Warnf("%s; %s. Going on over HotAdd (OpenVDDK.hotadd.write.spaceCheck = \"warn\")", problem, why)
		return nil
	}
	return fmt.Errorf("%w: %s; %s. OpenVDDK.hotadd.write.spaceCheck = \"warn\" goes on over HotAdd", errNoRoom, problem, why)
}

// mibText formats a byte count in MiB for the log.
func mibText(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }

// writeMovesOn reports whether a failed open for writing over m goes on to the next listed transport (D-A003): only a
// HotAdd that cannot run on this machine (not a VMware VM, a connection to an ESXi host, no proxy) or whose datastore
// may not hold the write (D-A004), and only when a later listed transport is one writes go over. A write never moves
// from NBDSSL to NBD, whatever the reason.
func writeMovesOn(m transport.Mode, err error, writable, rest []transport.Mode) bool {
	if m != transport.HotAdd || !(errors.Is(err, hotadd.ErrUnavailable) || errors.Is(err, errHotAddNotHere) || errors.Is(err, errNoRoom)) {
		return false
	}
	for _, r := range rest {
		if hasMode(writable, r) {
			return true
		}
	}
	return false
}

// writableAfter returns the transports writes go over that are listed after m, in the list's order: the ones an open
// for writing tries after m, so a skipped HotAdd names the right next one.
func writableAfter(writable []transport.Mode, m transport.Mode) []transport.Mode {
	if i := slices.Index(writable, m); i >= 0 {
		return writable[i+1:]
	}
	return nil
}

// IsWritable reports whether h is a disk handle open for writing.
func IsWritable(h uint64) bool {
	d, ok := disks.Get(h)
	return ok && !d.readOnly
}

// Write implements VixDiskLib_Write. The checks run in the reference's order: the handle, the I/O mode of the
// handle's earlier writes, read-only, then the arguments. A write past the end is refused before anything is sent,
// its part inside the disk included (NET-A002).
func Write(h uint64, start, count uint64, buf unsafe.Pointer) error {
	return writeSectors(h, start, count, cMemory(buf))
}

// WriteBytes writes len(p) bytes, whole sectors, from p at sector start: Write for the Go package (D-A011), with its
// checks and answers.
func WriteBytes(h, start uint64, p []byte) error {
	count, err := wholeSectors("Write", p)
	if err != nil {
		return err
	}
	return writeSectors(h, start, count, goMemory(p))
}

func writeSectors(h uint64, start, count uint64, buf buffer) error {
	d, err := getDisk(h, "Write")
	if err != nil {
		return err
	}
	if WriteModeMixed(h, false) {
		return vix.New(vix.EAsyncMixedMode, "Write", nil)
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if err := d.writeArgs("Write", start, count, buf); err != nil || count == 0 {
		return err
	}
	p, t := buf.sectors(count), time.Now()
	if d.att != nil {
		return d.writeHotAdd("Write", p, start, count, t)
	}
	return d.nbdWritten("Write", start, count, t, d.nbd.w.write(p, int64(start*512)))
}

// WriteAsync implements VixDiskLib_WriteAsync, with the checks of Write. An invalid handle and a write in the other
// I/O mode than the handle's first one are returned at once, without a call to done, as the reference answers
// (HOTADD-A001). Over NBDSSL and NBD (D-A008) it returns once the write is accepted, as the reference returns
// (NBD-A005): a goroutine of the handle sends the accepted writes in call order, several are in flight together,
// and done is called from a library goroutine when the write's replies have come, as the reference calls back on a
// thread of its own (NET-A002, NW3). The caller's buffer is used until then; Wait and Close wait for every callback.
// Over HotAdd the write is made on the calling thread, as the reference makes it (HOTADD-A001). Every other refusal,
// and the result over HotAdd, goes to done before WriteAsync returns, with no lock held: done may call the library
// again.
func WriteAsync(h uint64, start, count uint64, buf unsafe.Pointer, done func(error)) error {
	d, err := getDisk(h, "WriteAsync")
	if err != nil {
		return err
	}
	if WriteModeMixed(h, true) {
		return vix.New(vix.EAsyncMixedMode, "WriteAsync", nil)
	}
	d.mu.RLock()
	err = d.writeArgs("WriteAsync", start, count, cMemory(buf))
	if vix.ToCode(err) == vix.EInvalidHandle {
		d.mu.RUnlock() // closed meanwhile
		return err
	}
	if err != nil || count == 0 || d.att != nil {
		if err == nil && count > 0 {
			err = d.writeHotAdd("WriteAsync", unsafe.Slice((*byte)(buf), count*512), start, count, time.Now())
		}
		d.mu.RUnlock()
		done(err)
		return nil
	}
	p, t := unsafe.Slice((*byte)(buf), count*512), time.Now()
	d.async.add()
	d.nbd.w.queue(p, int64(start*512), func(err error) {
		defer d.async.done()
		done(d.nbdWritten("WriteAsync", start, count, t, err))
	})
	d.mu.RUnlock()
	return nil
}

// writeArgs checks a write of count sectors at start from buf on an open handle: read-only, then the arguments. A
// zero count is a write that does nothing. d.mu is held.
func (d *Disk) writeArgs(fn string, start, count uint64, buf buffer) error {
	switch {
	case d.closed:
		return vix.New(vix.EInvalidHandle, fn, nil)
	case d.readOnly || (d.att == nil && (d.nbd == nil || d.nbd.w == nil)):
		return vix.New(vix.EFileReadOnly, fn, nil)
	case count == 0:
		return nil
	case buf.null():
		return codeErr(vix.EInvalidArg, "NULL buffer")
	case start >= d.sectors || count > d.sectors-start:
		return vix.New(vix.EDiskOutOfRange, fn, fmt.Errorf("sectors %d+%d outside %d", start, count, d.sectors))
	}
	return nil
}

// writeHotAdd writes p at sector start of a disk attached for writing over HotAdd, on the calling thread.
func (d *Disk) writeHotAdd(fn string, p []byte, start, count uint64, t time.Time) error {
	if err := d.att.WriteFull(p, int64(start*512)); err != nil {
		code := vix.ToCode(err)
		verr := vix.New(code, fn, err)
		why := ""
		if errors.Is(err, syscall.ENOSPC) {
			// The kernel also answers a write to a device removed from the guest this way (HOTADD-A001).
			why = "; no space on the device: the datastore is full, or the device was removed from the worker"
		}
		logx.Write.Warnf("%s %d sectors at %d of %s failed: error %d (%s): %v%s", fn, count, start, d.path, int(code), code.Text(), err, why)
		d.conn.noteFailure(logx.Write, verr)
		return verr
	}
	d.accountWrite(int64(count*512), time.Since(t))
	return nil
}

// nbdWritten reports the result of a write over NBDSSL or NBD that started at t.
func (d *Disk) nbdWritten(fn string, start, count uint64, t time.Time, err error) error {
	if err != nil {
		code := nbdWriteCode(err)
		verr := vix.New(code, fn, err)
		logx.Write.NFC().Warnf("%s %d sectors at %d of %s failed: error %d (%s): %v", fn, count, start, d.path, int(code), code.Text(), err)
		d.conn.noteFailure(logx.Write, verr)
		return verr
	}
	d.accountWrite(int64(count*512), time.Since(t))
	return nil
}

// Flush implements VixDiskLib_Flush: on a disk open for writing it makes what was written durable (fdatasync over
// HotAdd, the flush message over NBDSSL and NBD); a read-only handle has nothing to flush. A buffered write that
// failed on the device is reported here, as the reference reports it (7, HOTADD-A001). Over NBDSSL and NBD, after a
// failed write or flush it returns that error, where the reference returns 0 (NET-A002, D-A002).
func Flush(h uint64) error {
	d, err := getDisk(h, "Flush")
	if err != nil {
		return err
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return vix.New(vix.EInvalidHandle, "Flush", nil)
	}
	if d.readOnly || (d.att == nil && (d.nbd == nil || d.nbd.w == nil)) {
		return nil
	}
	if d.att != nil {
		if err := d.att.Flush(); err != nil {
			code := vix.ToCode(err)
			verr := vix.New(code, "Flush", err)
			logx.Flush.Warnf("Flush of %s failed: error %d (%s): %v; the data written may not be on the datastore", d.path, int(code), code.Text(), err)
			d.conn.noteFailure(logx.Flush, verr)
			return verr
		}
		return nil
	}
	if err := d.nbd.w.flush(); err != nil {
		code := nbdWriteCode(err)
		verr := vix.New(code, "Flush", err)
		logx.Flush.NFC().Warnf("Flush of %s failed: error %d (%s): %v; the data written since the last successful Flush is undefined", d.path, int(code), code.Text(), err)
		d.conn.noteFailure(logx.Flush, verr)
		return verr
	}
	return nil
}

// accountWrite counts a completed write for the statistics logged at Close.
func (d *Disk) accountWrite(n int64, took time.Duration) {
	atomic.AddInt64(&d.stats.writes, 1)
	atomic.AddInt64(&d.stats.wbytes, n)
	atomic.AddInt64(&d.stats.wnanos, int64(took))
}
