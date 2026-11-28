// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

// Command ovxtool holds the project's ABI and conformance tooling:
//
//	ovxtool elf-facts [-manifest M] LIB   machine-readable ELF/ABI facts; with
//	                                      -manifest the public form (D-0054)
//	ovxtool abi-gate -manifest M -reference R -libdir DIR
//	ovxtool pe-gate -manifest W -dir DIR [-implib DIR|none] [-version V]  the Windows DLL against its manifest
//	ovxtool layout-check -expected E CANDIDATE.json
//	ovxtool conform-diff -expect X REFERENCE.txt CANDIDATE.txt
//	ovxtool ledger -manifest M            render COMPATIBILITY.md
//	ovxtool defer-go-init LIB             start the Go runtime at the first call, not at load
//	ovxtool tracediff REF.trace CAND.trace compare two vixtrace call traces
//	ovxtool compat-header [-abi H]        render include/vixDiskLib.h
//	ovxtool sbom -version V -commit C FILE... SPDX 2.3 SBOM of the release's Go binaries
//	ovxtool zip -o OUT.zip [-mtime S] DIR  reproducible zip archive of DIR (the Windows kits)
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	args := os.Args[2:]
	switch os.Args[1] {
	case "elf-facts":
		err = cmdElfFacts(args)
	case "abi-gate":
		err = cmdABIGate(args)
	case "pe-gate":
		err = cmdPEGate(args)
	case "layout-check":
		err = cmdLayoutCheck(args)
	case "conform-diff":
		err = cmdConformDiff(args)
	case "ledger":
		err = cmdLedger(args)
	case "defer-go-init":
		err = cmdDeferGoInit(args)
	case "tracediff":
		err = cmdTraceDiff(args)
	case "compat-header":
		err = cmdCompatHeader(args)
	case "sbom":
		err = cmdSBOM(args)
	case "zip":
		err = cmdZip(args)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ovxtool:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: ovxtool elf-facts|abi-gate|pe-gate|layout-check|conform-diff|ledger|defer-go-init|tracediff|compat-header|sbom|zip [flags]")
	os.Exit(2)
}
