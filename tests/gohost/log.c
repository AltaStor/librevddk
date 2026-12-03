/*
 * Copyright 2026 Norvitex OU (AltaStor.com)
 * SPDX-License-Identifier: Apache-2.0
 */

/*
 * The library's message callbacks take a format and a va_list, which Go cannot receive.
 * This file formats each message and hands the line to the program's Go code, as Go programs with VixDiskLib do.
 */
#include <stdarg.h>
#include <stdio.h>

#include <vixDiskLib.h>

#include "_cgo_export.h"

static void log_line(const char *fmt, va_list args)
{
   char line[1024];

   vsnprintf(line, sizeof line, fmt, args);
   goLogLine(line);
}

VixError gohost_init(void)
{
   return VixDiskLib_InitEx(8, 0, log_line, log_line, log_line, NULL, NULL);
}
