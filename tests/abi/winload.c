/*
 * Copyright 2026 Norvitex OU (AltaStor.com)
 * SPDX-License-Identifier: Apache-2.0
 */

/*
 * winload: the Windows counterpart of forktest (D-A007). The DLL is loaded,
 * called from several threads at once, freed, and called again.
 *
 *   winload DLL
 *
 * The Go runtime starts when the DLL is loaded and cannot be unloaded, so
 * the DLL pins itself: after FreeLibrary it must still be loaded and its
 * functions must still work. A function outside the DLL's exports must not
 * be found. Exit status 0 means every check passed.
 */
#include <windows.h>
#include <process.h>
#include <stdarg.h>
#include <stdio.h>
#include <string.h>

#include "openvix/vixdisklib_abi.h"

typedef VixError (*init_fn)(uint32_t, uint32_t, VixDiskLibGenericLogFunc *, VixDiskLibGenericLogFunc *,
                            VixDiskLibGenericLogFunc *, const char *, const char *);
typedef void (*exit_fn)(void);
typedef const char *(*modes_fn)(void);
typedef char *(*text_fn)(VixError, const char *);
typedef void (*free_text_fn)(char *);
typedef VixDiskLibConnectParams *(*alloc_fn)(void);
typedef void (*free_params_fn)(VixDiskLibConnectParams *);
typedef VixError (*connect_fn)(const VixDiskLibConnectParams *, VixDiskLibBool, const char *, const char *,
                               VixDiskLibConnection *);

#define THREADS 8
#define ROUNDS  200

static init_fn p_init;
static exit_fn p_exit;
static modes_fn p_modes;
static text_fn p_text;
static free_text_fn p_free_text;
static alloc_fn p_alloc;
static free_params_fn p_free_params;
static connect_fn p_connect;

static volatile LONG g_logs;
static volatile LONG g_failures;

static void fail(const char *what)
{
   InterlockedIncrement(&g_failures);
   fprintf(stderr, "winload: FAIL %s\n", what);
}

/* The library hands its messages over as a format and a va_list. */
static void log_cb(const char *fmt, va_list args)
{
   char buf[512];
   vsnprintf(buf, sizeof buf, fmt, args);
   if (buf[0] == '\0') {
      fail("empty log message");
   }
   InterlockedIncrement(&g_logs);
}

static unsigned __stdcall worker(void *arg)
{
   (void)arg;
   for (int i = 0; i < ROUNDS; i++) {
      const char *m = p_modes();
      if (m == NULL || strcmp(m, "nbdssl:nbd") != 0) {
         fail("ListTransportModes in a thread");
         break;
      }
      char *t = p_text(1, NULL);
      if (t == NULL || t[0] == '\0') {
         fail("GetErrorText in a thread");
         break;
      }
      p_free_text(t);
      VixDiskLibConnectParams *cp = p_alloc();
      if (cp == NULL) {
         fail("AllocateConnectParams in a thread");
         break;
      }
      p_free_params(cp);
      VixDiskLibConnection conn = NULL;
      if (p_connect(NULL, 1, NULL, NULL, &conn) == VIX_OK) {
         fail("ConnectEx without parameters succeeded");
         break;
      }
   }
   return 0;
}

static FARPROC need(HMODULE h, const char *name)
{
   FARPROC f = GetProcAddress(h, name);
   if (f == NULL) {
      fprintf(stderr, "winload: FAIL %s is not exported\n", name);
      InterlockedIncrement(&g_failures);
   }
   return f;
}

int main(int argc, char **argv)
{
   if (argc != 2) {
      fprintf(stderr, "usage: winload DLL\n");
      return 2;
   }
   HMODULE h = LoadLibraryA(argv[1]);
   if (h == NULL) {
      fprintf(stderr, "winload: LoadLibrary %s: error %lu\n", argv[1], GetLastError());
      return 1;
   }
   p_init = (init_fn)(void *)need(h, "VixDiskLib_InitEx");
   p_exit = (exit_fn)(void *)need(h, "VixDiskLib_Exit");
   p_modes = (modes_fn)(void *)need(h, "VixDiskLib_ListTransportModes");
   p_text = (text_fn)(void *)need(h, "VixDiskLib_GetErrorText");
   p_free_text = (free_text_fn)(void *)need(h, "VixDiskLib_FreeErrorText");
   p_alloc = (alloc_fn)(void *)need(h, "VixDiskLib_AllocateConnectParams");
   p_free_params = (free_params_fn)(void *)need(h, "VixDiskLib_FreeConnectParams");
   p_connect = (connect_fn)(void *)need(h, "VixDiskLib_ConnectEx");
   if (g_failures != 0) {
      return 1;
   }
   if (GetProcAddress(h, "VixDiskLib_NoSuchFunction") != NULL || GetProcAddress(h, "ovx_go_init") != NULL) {
      fail("a function outside the exports was found");
   }

   VixError rc = p_init(8, 0, log_cb, log_cb, log_cb, NULL, NULL);
   if (rc != VIX_OK) {
      fprintf(stderr, "winload: InitEx = %llu\n", (unsigned long long)rc);
      return 1;
   }
   printf("winload: InitEx ok, transports \"%s\"\n", p_modes());

   HANDLE t[THREADS];
   for (int i = 0; i < THREADS; i++) {
      t[i] = (HANDLE)_beginthreadex(NULL, 0, worker, NULL, 0, NULL);
      if (t[i] == NULL) {
         fail("thread start");
         return 1;
      }
   }
   WaitForMultipleObjects(THREADS, t, TRUE, INFINITE);
   for (int i = 0; i < THREADS; i++) {
      CloseHandle(t[i]);
   }
   printf("winload: %d threads x %d rounds done, %ld log messages\n", THREADS, ROUNDS, g_logs);
   p_exit();

   if (!FreeLibrary(h)) {
      fail("FreeLibrary");
   }
   HMODULE again = NULL;
   if (!GetModuleHandleExA(GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, "vixDiskLib.dll", &again) ||
       again != h) {
      fail("the DLL was unloaded by FreeLibrary");
   } else if (p_init(8, 0, NULL, NULL, NULL, NULL, NULL) != VIX_OK) {
      fail("InitEx after FreeLibrary");
   } else {
      /* ListTransportModes answers NULL until InitEx, as the reference does. */
      const char *m = p_modes();
      printf("winload: after FreeLibrary still loaded, transports \"%s\"\n", m ? m : "(null)");
      if (m == NULL || strcmp(m, "nbdssl:nbd") != 0) {
         fail("ListTransportModes after FreeLibrary");
      }
      p_exit();
   }
   if (g_failures != 0) {
      fprintf(stderr, "winload: %ld failure(s)\n", g_failures);
      return 1;
   }
   printf("winload: OK\n");
   return 0;
}
