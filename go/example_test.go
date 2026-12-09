// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk_test

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log"

	librevddk "github.com/AltaStor/librevddk/go"
)

// Read a disk of a snapshot over NBDSSL and print its SHA-256.
func Example() {
	err := librevddk.Init(librevddk.Options{
		Log: func(level librevddk.LogLevel, msg string) { log.Printf("%s: %s", level, msg) },
	})
	if err != nil {
		log.Fatal(err)
	}
	defer librevddk.Exit()

	conn, err := librevddk.Connect(librevddk.ConnectParams{
		Server:     "vcenter1",
		Thumbprint: "AB:CD:...",
		User:       "backup@vsphere.local",
		Password:   []byte("password"),
		VM:         "vm-123",
		Snapshot:   "snapshot-45",
		Transports: []librevddk.Transport{librevddk.NBDSSL},
	})
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	disk, err := conn.Open("[datastore1] vm1/vm1.vmdk", 0)
	if err != nil {
		log.Fatal(err)
	}
	defer disk.Close()

	h := sha256.New()
	// 4 MiB reads, each a single call of the library.
	r := io.NewSectionReader(disk, 0, disk.Size())
	if _, err := io.CopyBuffer(h, r, make([]byte, 4<<20)); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s over %s: %x\n", disk.Info().UUID, disk.Transport(), h.Sum(nil))
}

// Copy only the allocated parts of a disk: ask for them 64 GiB at a time in chunks of 1 MiB, the most one call answers
// being 524288 chunks.
func ExampleDisk_Allocated() {
	var disk *librevddk.Disk // from Conn.Open
	var out io.WriterAt      // the copy

	const chunk, window = 1 << 20, 64 << 30
	buf := make([]byte, chunk)
	for start := int64(0); start < disk.Size(); start += window {
		length := min(window, (disk.Size()-start+chunk-1)/chunk*chunk)
		extents, err := disk.Allocated(start, length, chunk)
		if err != nil {
			log.Fatal(err)
		}
		for _, e := range extents {
			for off := e.Offset; off < e.Offset+e.Length; off += chunk {
				n, err := disk.ReadAt(buf, off)
				if err != nil && err != io.EOF {
					log.Fatal(err)
				}
				if _, err := out.WriteAt(buf[:n], off); err != nil {
					log.Fatal(err)
				}
			}
		}
	}
}
