// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/nfc"
)

// allocation remembers that the host's allocation map cannot be had for a disk, so VixDiskLib_QueryAllocatedBlocks
// asks for it no more on that handle.
type allocation struct {
	mu     sync.Mutex
	nfcOff bool // NFC failed once on this handle: every range is reported as allocated from then on
}

// nfcAllocation answers one query the way the reference does (D-0036,
// NET-0002): a one-time ticket from vCenter, an NFC session to the disk's
// host, the host's bitmap of the requested chunks (one bit per chunk, set
// when any part is allocated), runs of set bits as blocks, the last one cut
// at the end of the range. One session per query, as the reference.
func (d *Disk) nfcAllocation(start, end, chunk uint64) ([]Block, error) {
	n := (end - start + chunk - 1) / chunk
	var bm []byte
	if d.nbd != nil {
		// Over NBD and NBDSSL the disk's own NFC session answers.
		var err error
		if bm, err = d.nbd.conn.Allocation(d.nbd.handle, chunk*512, start*512, n); err != nil {
			return nil, err
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		sess, err := d.conn.session(ctx, logx.QueryAllocatedBlocks)
		if err != nil {
			return nil, err
		}
		t, err := sess.NfcTicket(ctx, d.vm)
		if err != nil {
			return nil, err
		}
		c, err := nfc.Dial(ctx, sess.NfcAddress(ctx, t, d.vm), t, nfc.Options{})
		if err != nil {
			return nil, err
		}
		defer c.Close()
		fh, err := c.OpenDisk(d.path)
		if err != nil {
			return nil, fmt.Errorf("open over NFC: %w", err)
		}
		defer c.CloseDisk(fh)
		if bm, err = c.Allocation(fh, chunk*512, start*512, n); err != nil {
			return nil, err
		}
	}
	var out []Block
	for _, r := range nfc.Runs(bm, n) {
		s, e := start+r[0]*chunk, start+r[1]*chunk
		if e > end {
			e = end
		}
		out = append(out, Block{Offset: s, Length: e - s})
	}
	return out, nil
}

// hostAllocation tries NFC unless it already failed on this handle; the first failure is logged with its reason.
// There is no second source: vCenter's map (QueryChangedDiskAreas) comes from changed block tracking, which can miss
// data, and a copier would then skip that data without an error (D-A012).
func (d *Disk) hostAllocation(start, end, chunk uint64) ([]Block, bool) {
	d.alloc.mu.Lock()
	off := d.alloc.nfcOff
	d.alloc.mu.Unlock()
	if off {
		return nil, false
	}
	bs, err := d.nfcAllocation(start, end, chunk)
	if err != nil {
		d.alloc.mu.Lock()
		d.alloc.nfcOff = true
		d.alloc.mu.Unlock()
		logx.QueryAllocatedBlocks.Infof("%s: the ESXi host's allocation map is not available over NFC (%v); every range is reported as allocated", d.path, err)
		return nil, false
	}
	return bs, true
}
