// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package nfc

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

// ioReply builds one read reply as the host sends it: the AIO header, the
// read piece description and the piece's data.
func ioReply(op uint32, off uint64, n, pieceOff, pieceLen uint32) []byte {
	b := make([]byte, aioHeaderSize+ioPayloadSize+int(pieceLen))
	binary.LittleEndian.PutUint32(b[0:], aioMagic)
	binary.LittleEndian.PutUint32(b[4:], aioIO)
	binary.LittleEndian.PutUint32(b[8:], ioPayloadSize)
	binary.LittleEndian.PutUint32(b[12:], op)
	p := b[aioHeaderSize:]
	binary.LittleEndian.PutUint64(p[16:], off)
	binary.LittleEndian.PutUint32(p[24:], n)
	binary.LittleEndian.PutUint32(p[28:], pieceOff)
	binary.LittleEndian.PutUint32(p[32:], pieceLen)
	for i := range b[aioHeaderSize+ioPayloadSize:] {
		b[aioHeaderSize+ioPayloadSize+i] = byte(i)
	}
	return b
}

// FuzzEngine: whatever the host sends in reply to three reads in flight,
// the session never panics and every request completes exactly once (a
// double completion closes a channel twice), within the session's timeout.
func FuzzEngine(f *testing.F) {
	const n = 4096
	whole := append(append(ioReply(0, 0, n, 0, n), ioReply(1, n, n, 0, n)...), ioReply(2, 2*n, n, 0, n)...)
	f.Add(whole)
	f.Add(append(ioReply(1, n, n, 0, 2048), ioReply(1, n, n, 2048, 2048)...))
	f.Add(append(ioReply(0, 0, n, 0, n), ioReply(0, 0, n, 0, n)...)) // a piece twice
	f.Add(ioReply(7, 0, n, 0, n))                                    // a reply to no request
	f.Add(whole[:len(whole)-100])                                    // cut short
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		local, peer := net.Pipe()
		defer peer.Close()
		c := &Conn{c: local, timeout: 2 * time.Second}
		c.start(4)
		go func() {
			go io.Copy(io.Discard, peer) // the requests
			_, _ = peer.Write(data)
			peer.Close()
		}()
		var ops []*Op
		for i := 0; i < 3; i++ {
			o, err := c.ReadStart(1, uint64(i)*n, make([]byte, n))
			if err != nil {
				break
			}
			ops = append(ops, o)
		}
		for _, o := range ops {
			done := make(chan struct{})
			go func() { _ = o.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("a request never completed")
			}
		}
		local.Close()
		select {
		case <-c.recvd:
		case <-time.After(10 * time.Second):
			t.Fatal("the receiver did not end")
		}
	})
}

// keyReply builds the reply to a descriptor key request (aioDDBGet) or to a key list request (aioDDBKeys) as the host
// sends it: the AIO header, the payload with the length of what follows, and those bytes.
func keyReply(typ, op uint32, follows []byte) []byte {
	size, lengthAt := ddbPayloadSize, 12
	if typ == aioDDBKeys {
		size, lengthAt = ddbKeysPayloadSize, 8
	}
	b := make([]byte, aioHeaderSize+size)
	binary.LittleEndian.PutUint32(b[0:], aioMagic)
	binary.LittleEndian.PutUint32(b[4:], typ)
	binary.LittleEndian.PutUint32(b[8:], uint32(size))
	binary.LittleEndian.PutUint32(b[12:], op)
	binary.LittleEndian.PutUint32(b[aioHeaderSize+lengthAt:], uint32(len(follows)))
	return append(b, follows...)
}

// FuzzEngineKeys: whatever the host sends in reply to a descriptor key request and a key list request in flight,
// the session never panics, both requests complete exactly once, and the list is split or refused.
func FuzzEngineKeys(f *testing.F) {
	whole := append(keyReply(aioDDBGet, 0, []byte("buslogic")), keyReply(aioDDBKeys, 1, []byte("grain\x00uuid\x00"))...)
	f.Add(whole)
	f.Add(append(keyReply(aioDDBKeys, 1, []byte("uuid")), keyReply(aioDDBGet, 0, nil)...)) // the other order, a list without its end
	f.Add(keyReply(aioDDBKeys, 0, nil))                                                    // a list in reply to the key request
	f.Add(whole[:len(whole)-3])                                                            // cut short
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		local, peer := net.Pipe()
		defer peer.Close()
		c := &Conn{c: local, timeout: 2 * time.Second}
		c.start(4)
		go func() {
			go io.Copy(io.Discard, peer) // the requests
			_, _ = peer.Write(data)
			peer.Close()
		}()
		key := []byte("adapterType")
		p := make([]byte, ddbPayloadSize)
		binary.LittleEndian.PutUint64(p[0:], 1)
		binary.LittleEndian.PutUint32(p[8:], uint32(len(key)))
		list := make([]byte, ddbKeysPayloadSize)
		binary.LittleEndian.PutUint64(list[0:], 1)
		get, keys := &Op{}, &Op{}
		var ops []*Op
		if c.submit(get, aioDDBGet, p, key) == nil {
			ops = append(ops, get)
			if c.submit(keys, aioDDBKeys, list, nil) == nil {
				ops = append(ops, keys)
			}
		}
		for _, o := range ops {
			done := make(chan error, 1)
			go func() { done <- o.Wait() }()
			select {
			case err := <-done:
				if err == nil && o == keys {
					_, _ = SplitDDBKeys(o.extra)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("a request never completed")
			}
		}
		local.Close()
		select {
		case <-c.recvd:
		case <-time.After(10 * time.Second):
			t.Fatal("the receiver did not end")
		}
	})
}
