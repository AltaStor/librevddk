// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package hotadd

// faultpoint does nothing on Windows: HotAdd is not built there, and the crash-consistency tests run on Linux.
func faultpoint(string) {}
