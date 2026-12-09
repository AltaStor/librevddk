// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

// Package librevddk is LibreVDDK's Go interface.
// A Go program reads and writes the disks of vSphere virtual machines with it over NBDSSL, NBD and HotAdd, with
// the code of LibreVDDK's C library built into the program: no cgo, no shared library to install and no second Go runtime
// in the process (D-A011).
// The package is in the directory go of the module, a name a package cannot have, so a program names it in its import:
//
//	import librevddk "github.com/AltaStor/librevddk/go"
//
// The calls follow the C interface: Init once for the process, Connect for a virtual machine, Conn.Open for each disk,
// then Disk.ReadAt, Disk.WriteAt, Disk.Allocated and the Close methods, and Exit at the end.
// They take the same configuration file and environment variables, keep the same rules and answer a failure with
// the code a C program gets for it (Code).
// The library's messages are the ones a C program gets, each named after the VixDiskLib call that does the same work.
//
// Reads and writes are calls that return when they are done; a program reads or writes in parallel from several
// goroutines.
// Writes are off unless switched on outside the program, as for a C program, and a disk is opened for writing only with
// OpenWrite on a connection made with ConnectParams.Writable.
//
// Library state belongs to the process, as in the C library: a program that also loads the C library has two libraries
// that know nothing of each other.
//
// The interface of the package is at version 0: it may change from one release to the next.
// The Go version of release YY.MM.DD is v0.YY.MDD, the month and day as one number: v0.26.1209 for 26.12.09, v0.27.105
// for 27.01.05.
package librevddk
