// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

// Command gohost is a Go program that uses the library through cgo, as a backup tool written in Go does (D-A009).
// The program and the library each run a Go runtime, and both stop goroutines with SIGURG.
//
// It initializes the library with message callbacks written in Go and keeps every processor busy with goroutines
// that only a SIGURG can stop.
// Meanwhile other goroutines call the library, and the program runs its garbage collector five times.
// Before D-A009 the first collection never ended, because the library's runtime took the program's SIGURG.
// The Makefile runs it under a time limit; exit status 0 means every collection ended and the library answered.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../include
#cgo linux LDFLAGS: -l:libvixDiskLib.so.8.0.3
#cgo windows LDFLAGS: -l:vixDiskLib.lib
#include <stdlib.h>
#include <vixDiskLib.h>

VixError gohost_init(void);
*/
import "C"

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const collections = 5

// logLines counts the messages the library passed to the program's callbacks.
var logLines atomic.Int64

//export goLogLine
func goLogLine(line *C.char) {
	_ = C.GoString(line)
	logLines.Add(1)
}

func main() {
	if rc := C.gohost_init(); rc != C.VIX_OK {
		fail("VixDiskLib_InitEx returned %d", uint64(rc))
	}
	fmt.Println("gohost: VixDiskLib_InitEx returned 0")

	var stop atomic.Bool
	var wg sync.WaitGroup

	// Busy loops without a function call: only an asynchronous preemption, a SIGURG, stops them.
	for i := 0; i < runtime.GOMAXPROCS(0); i++ {
		wg.Go(func() {
			for !stop.Load() {
			}
		})
	}

	// Calls into the library run its own runtime on the program's threads.
	var calls atomic.Int64
	for i := 0; i < 2; i++ {
		wg.Go(func() {
			for !stop.Load() {
				text := C.VixDiskLib_GetErrorText(C.VIX_E_FAIL, nil)
				C.VixDiskLib_FreeErrorText(text)
				if C.VixDiskLib_ListTransportModes() == nil {
					fail("VixDiskLib_ListTransportModes returned NULL")
				}
				calls.Add(1)
			}
		})
	}

	time.Sleep(100 * time.Millisecond)
	for i := 1; i <= collections; i++ {
		start := time.Now()
		runtime.GC()
		fmt.Printf("gohost: garbage collection %d of %d took %s\n", i, collections, time.Since(start).Round(time.Millisecond))
	}
	stop.Store(true)
	wg.Wait()
	C.VixDiskLib_Exit()

	if calls.Load() == 0 {
		fail("no call into the library ran while the busy loops did")
	}
	if logLines.Load() == 0 {
		fail("the library passed no message to the program's callbacks")
	}
	fmt.Printf("gohost: %d calls into the library ran alongside the busy loops\n", calls.Load())
	fmt.Printf("gohost: the program's Go callbacks received %d messages\n", logLines.Load())
	fmt.Println("gohost: passed")
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gohost: "+format+"\n", args...)
	os.Exit(1)
}
