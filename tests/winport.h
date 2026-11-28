/*
 * Copyright 2026 Norvitex OU (AltaStor.com)
 * SPDX-License-Identifier: Apache-2.0
 */

/*
 * The POSIX pieces the test programs use, in their Windows form (D-A007). The programs are cross-built with
 * mingw-w64, which has most of POSIX already, and threads from its winpthreads; this adds library loading and the
 * calls it lacks. On Linux the header adds only the names the programs use for both systems: O_BINARY, the fopen
 * modes and free_aligned.
 */
#ifndef OPENVIX_TESTS_WINPORT_H
#define OPENVIX_TESTS_WINPORT_H

#ifdef _WIN32

#include <windows.h>
#include <direct.h>
#include <errno.h>
#include <fcntl.h>
#include <io.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>

#define RTLD_NOW   0
#define RTLD_LAZY  0
#define RTLD_LOCAL 0

static DWORD winport_dl_error;

/* A library named by a path is loaded by its full path, and the DLLs it needs are looked for in its folder first,
 * as VMware's DLL needs the DLLs next to it. A bare name is looked for as Windows looks for DLLs. */
static inline void *dlopen(const char *path, int flags)
{
   char full[MAX_PATH];
   HMODULE h;
   (void)flags;
   if (strpbrk(path, "/\\:") == NULL) {
      h = LoadLibraryA(path);
   } else if (_fullpath(full, path, sizeof full) == NULL) {
      winport_dl_error = ERROR_BAD_PATHNAME;
      return NULL;
   } else {
      h = LoadLibraryExA(full, NULL, LOAD_WITH_ALTERED_SEARCH_PATH);
   }
   if (h == NULL) {
      winport_dl_error = GetLastError();
   }
   return (void *)h;
}

static inline void *dlsym(void *h, const char *name)
{
   return (void *)(uintptr_t)GetProcAddress((HMODULE)h, name);
}

/* Windows has no symbol versions: a DLL binds by name. */
#define dlvsym(h, name, version) dlsym(h, name)

static inline int dlclose(void *h)
{
   return FreeLibrary((HMODULE)h) ? 0 : -1;
}

static inline const char *dlerror(void)
{
   static char buf[32];
   snprintf(buf, sizeof buf, "Windows error %lu", winport_dl_error);
   return buf;
}

/* mkdir takes no mode on Windows. */
#define mkdir(path, mode) _mkdir(path)

#ifndef O_CLOEXEC
#define O_CLOEXEC 0
#endif

/* Files are read and written byte for byte, as on Linux. */
#define FOPEN_R "rb"
#define FOPEN_W "wb"

/* Aligned buffers have a free of their own on Windows. */
static inline int posix_memalign(void **p, size_t align, size_t size)
{
   *p = _aligned_malloc(size, align);
   return *p != NULL ? 0 : ENOMEM;
}

#define free_aligned(p) _aligned_free(p)

/* A write at a position that leaves the file's offset to the other writers, as several threads write one file. */
static inline ssize_t pwrite(int fd, const void *buf, size_t n, long long off)
{
   OVERLAPPED ov;
   DWORD done = 0;
   memset(&ov, 0, sizeof ov);
   ov.Offset = (DWORD)off;
   ov.OffsetHigh = (DWORD)((unsigned long long)off >> 32);
   if (n > 0x40000000) {
      n = 0x40000000;
   }
   if (!WriteFile((HANDLE)_get_osfhandle(fd), buf, (DWORD)n, &done, &ov)) {
      errno = EIO;
      return -1;
   }
   return (ssize_t)done;
}

#define fsync(fd) _commit(fd)

#define gmtime_r(t, tm) (gmtime_s((tm), (t)) == 0 ? (tm) : NULL)

/* A secret's memory is cleared in a way the compiler keeps. */
#define explicit_bzero(p, n) SecureZeroMemory((p), (n))

#else

#ifndef O_BINARY
#define O_BINARY 0
#endif

#define FOPEN_R "re"
#define FOPEN_W "we"
#define free_aligned(p) free(p)

#endif

#endif /* OPENVIX_TESTS_WINPORT_H */
