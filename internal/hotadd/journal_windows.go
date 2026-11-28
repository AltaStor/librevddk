// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package hotadd

import (
	"errors"
	"fmt"
	"os"
)

// HotAdd is not built for Windows (D-A007), and neither is its journal: opening one fails.

var errNoJournal = fmt.Errorf("%w: the HotAdd journal is built for Linux only", errors.ErrUnsupported)

func privateJournal(string, os.FileInfo) error { return errNoJournal }

func (j *Journal) lockFile(string, bool) (*os.File, error) { return nil, errNoJournal }

func heldElsewhere(error) bool { return false }
