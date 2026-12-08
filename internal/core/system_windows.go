// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"

	"github.com/AltaStor/librevddk/internal/hotadd"
)

// HotAdd is not built for Windows (D-A007): the library reports it as unable to run on this machine.
const hotAddBuilt = false

// defaultJournalDir is empty: without HotAdd there is no journal.
const defaultJournalDir = ""

// errHotAddNotHere: HotAdd is not part of this build; Open goes on to the next listed transport, as when HotAdd
// cannot run on a Linux machine that is not a VMware virtual machine.
var errHotAddNotHere = errors.New("HotAdd is not part of the Windows build of LibreVDDK")

// noHotAddAtConnect completes ConnectEx's refusal of a list whose only transport is HotAdd.
const noHotAddAtConnect = "hotadd is not part of the Windows build of LibreVDDK"

// onVMwareVM reports whether this machine is a VMware virtual machine, from the firmware's system manufacturer as
// Windows records it. A variable for tests.
var onVMwareVM = func() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("SystemManufacturer")
	return err == nil && strings.Contains(v, "VMware")
}

// localHost is never called on Windows: every HotAdd path first asks hotAddHere.
func localHost() hotadd.LocalHost { return nil }
