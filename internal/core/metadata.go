// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/nfc"
	"github.com/AltaStor/librevddk/internal/vix"
	"github.com/AltaStor/librevddk/internal/vmdk"
)

// metadata is what VixDiskLib_GetMetadataKeys and VixDiskLib_ReadMetadata
// answer for a disk open over HotAdd (D-0034), as the reference answers it:
// the "ddb." entries of the descriptors of the disk's chain, keys without
// the prefix, the snapshot point's own entries taking precedence over its
// parents'; and "disksignature", the MBR disk signature in decimal, when
// the disk's first sector carries the MBR boot signature 55 AA.
// Built on the first call and kept for the life of the handle (the source
// does not change while it is open), with what WriteMetadata set on the handle.
// Over NBD and NBDSSL the reference asks the host instead, and so does
// the library, on every call (hostMetadataKeys, hostMetadata).
type metadata struct {
	once sync.Once
	mu   sync.RWMutex // keys and vals, once built: WriteMetadata changes them
	keys []string
	vals map[string]string
	err  error
}

// list returns the keys, sorted.
func (m *metadata) list() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.keys)
}

// get returns the value of key; ok is false when there is no such key.
func (m *metadata) get(key string) (value string, ok bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	value, ok = m.vals[key]
	return value, ok
}

// set adds or changes a key for the life of the handle.
func (m *metadata) set(key, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i, found := slices.BinarySearch(m.keys, key); !found {
		m.keys = slices.Insert(m.keys, i, key)
	}
	m.vals[key] = value
}

// buildMetadata walks the chain from top towards its base with read, then
// adds the disk signature from the first sector given by sector0.
// vals leaves out what the reference leaves out over HotAdd.
func buildMetadata(top string, read func(path string) ([]byte, error), sector0 func([]byte) error) (vals map[string]string, err error) {
	vals = map[string]string{}
	p := top
	for depth := 0; depth < maxChainDepth && p != ""; depth++ {
		raw, err := read(p)
		if err != nil {
			return nil, fmt.Errorf("descriptor of %s: %w", p, err)
		}
		d, err := vmdk.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("descriptor of %s: %w", p, err)
		}
		for k, v := range d.DDB {
			if k == "grain" && strings.EqualFold(d.CreateType, "seSparse") {
				// An SEsparse delta's own parameter: the reference leaves
				// it out over HotAdd (the host lists it over NBD; NBD-0015).
				continue
			}
			if _, seen := vals[k]; !seen {
				vals[k] = v
			}
		}
		p = parentPath(p, d.ParentFileNameHint)
	}
	s := make([]byte, 512)
	if err := sector0(s); err != nil {
		return nil, fmt.Errorf("first sector: %w", err)
	}
	if s[510] == 0x55 && s[511] == 0xAA {
		vals["disksignature"] = strconv.FormatUint(uint64(binary.LittleEndian.Uint32(s[440:444])), 10)
	}
	return vals, nil
}

// hostMetadataKeys answers GetMetadataKeys for a disk open over NBD or NBDSSL with the list its ESXi host gives in
// the disk's NFC session, as the reference asks for it (NET-A004, D-A013): each link's own keys, the top link first,
// repeats included, and no disk signature (NBD-0003).
// The host is asked on every call.
func (d *Disk) hostMetadataKeys(fn logx.Fn) ([]string, error) {
	var keys []string
	err := d.askHost(fn, func(k hostKeys, handle uint64) (err error) {
		keys, err = k.DDBKeys(handle)
		return err
	})
	return keys, err
}

// hostMetadata answers ReadMetadata for a disk open over NBD or NBDSSL with the host's value of the key: the value
// of the nearest link of the chain that sets it (NET-A004).
// The host is asked on every call, so a key the library or the host changed while the disk is open, such as
// the content ID after the first write, is answered as it is now.
func (d *Disk) hostMetadata(fn logx.Fn, key string) (value string, ok bool, err error) {
	if key == "" || len(key) > nfc.MaxKeyLen {
		return "", false, nil // not a key the host can be asked for, so not a key of the disk
	}
	err = d.askHost(fn, func(k hostKeys, handle uint64) (err error) {
		value, ok, err = k.DDBGet(handle, key)
		return err
	})
	return value, ok, err
}

// askHost runs one descriptor key request of an open disk's NFC session.
// A failure is logged and answered 1, as a metadata call that cannot be answered over HotAdd.
func (d *Disk) askHost(fn logx.Fn, ask func(k hostKeys, handle uint64) error) error {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return vix.New(vix.EInvalidHandle, string(fn), nil)
	}
	if err := d.nbd.askKeys(ask); err != nil {
		fn.NFC().Warnf("%s: metadata not available from the ESXi host: %v", d.path, err)
		verr := vix.New(vix.EFail, string(fn), err)
		d.conn.noteFailure(fn, verr)
		return verr
	}
	return nil
}

func (d *Disk) metadata(fn logx.Fn) (*metadata, error) {
	m := &d.md
	m.once.Do(func() {
		if d.att == nil {
			m.err = vix.New(vix.ENotSupported, string(fn), fmt.Errorf("no metadata for this disk"))
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		sess, err := d.conn.session(ctx, fn)
		if err != nil {
			m.err = err
			return
		}
		sector0 := func(b []byte) error {
			d.mu.RLock()
			defer d.mu.RUnlock()
			if d.closed {
				return vix.New(vix.EInvalidHandle, string(fn), nil)
			}
			return d.readAt(b, 0)
		}
		vals, err := buildMetadata(d.dpath, func(p string) ([]byte, error) {
			return sess.ReadDescriptor(ctx, d.ds, p)
		}, sector0)
		if err != nil {
			fn.Warnf("%s: metadata not available: %v", d.path, err)
			m.err = vix.New(vix.EFail, string(fn), err)
			return
		}
		for k := range vals {
			m.keys = append(m.keys, k)
		}
		sort.Strings(m.keys)
		m.vals = vals
	})
	return m, m.err
}

// MetadataKeys returns the keys of an open disk's metadata as
// VixDiskLib_GetMetadataKeys writes them: each followed by a NUL, the list
// ended by one more NUL.
func MetadataKeys(h uint64) ([]byte, error) {
	d, err := getDisk(h, "GetMetadataKeys")
	if err != nil {
		return nil, err
	}
	var keys []string
	if d.nbd != nil {
		if keys, err = d.hostMetadataKeys(logx.GetMetadataKeys); err != nil {
			return nil, err
		}
	} else {
		m, err := d.metadata(logx.GetMetadataKeys)
		if err != nil {
			return nil, err
		}
		keys = m.list()
	}
	var b []byte
	for _, k := range keys {
		b = append(append(b, k...), 0)
	}
	return append(b, 0), nil
}

// ReadMetadata returns the value of key in an open disk's metadata;
// VIX_E_DISK_KEY_NOTFOUND when there is no such key, as the reference
// answers.
func ReadMetadata(h uint64, key string) (string, error) {
	d, err := getDisk(h, "ReadMetadata")
	if err != nil {
		return "", err
	}
	var v string
	var ok bool
	if d.nbd != nil {
		if v, ok, err = d.hostMetadata(logx.ReadMetadata, key); err != nil {
			return "", err
		}
	} else {
		m, err := d.metadata(logx.ReadMetadata)
		if err != nil {
			return "", err
		}
		v, ok = m.get(key)
	}
	if !ok {
		return "", vix.New(vix.EDiskKeyNotFound, "ReadMetadata", nil)
	}
	return v, nil
}
