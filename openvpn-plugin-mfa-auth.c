//go:build ignore
/*
 *  OpenVPN -- An application to securely tunnel IP networks
 *       over a single TCP/UDP port, with support for SSL/TLS-based
 *       session authentication and key exchange,
 *       packet encryption, packet authentication, and
 *       packet compression.
 *
 *  Copyright (C) 2002-2018 OpenVPN Inc <sales@openvpn.net>
 *
 *  This program is free software; you can redistribute it and/or modify
 *  it under the terms of the GNU General Public License version 2
 *  as published by the Free Software Foundation.
 *
 *  This program is distributed in the hope that it will be useful,
 *  but WITHOUT ANY WARRANTY; without even the implied warranty of
 *  MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 *  GNU General Public License for more details.
 *
 *  You should have received a copy of the GNU General Public License along
 *  with this program; if not, write to the Free Software Foundation, Inc.,
 *  51 Franklin Street, Fifth Floor, Boston, MA 02110-1301 USA.
 */

 #define _GNU_SOURCE

#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#include <unistd.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <signal.h>
#include <dlfcn.h>

#include <openvpn-plugin.h>
#include <libopenvpn-mfa-auth.h>

/* Pointers to functions exported from openvpn */
static plugin_log_t plugin_log = NULL;

/*
 * Constants indicating minimum API and struct versions by the functions
 * in this plugin.  Consult openvpn-plugin.h, look for:
 * OPENVPN_PLUGIN_VERSION and OPENVPN_PLUGINv3_STRUCTVER
 *
 * Strictly speaking, this sample code only requires plugin_log, a feature
 * of structver version 1.  However, '1' lines up with ancient versions
 * of openvpn that are past end-of-support.  As such, we are requiring
 * structver '5' here to indicate a desire for modern openvpn, rather
 * than a need for any particular feature found in structver beyond '1'.
 */
#define OPENVPN_PLUGIN_VERSION_MIN 3
#define OPENVPN_PLUGIN_STRUCTVER_MIN 5

/*
 * Our context, where we keep our state.
 */

struct plugin_context { char dummy; };

/* module name for plugin_log() */
static char *MODULE = "openvpn-plugin-mfa-auth";

/* Require a minimum OpenVPN Plugin API */
OPENVPN_EXPORT int
// cppcheck-suppress unusedFunction
openvpn_plugin_min_version_required_v1()
{
  return OPENVPN_PLUGIN_VERSION_MIN;
}

/* use v3 functions so we can use openvpn's logging and base64 etc. */
OPENVPN_EXPORT int
// cppcheck-suppress unusedFunction
openvpn_plugin_open_v3(const int v3structver,
    struct openvpn_plugin_args_open_in const *args,
    struct openvpn_plugin_args_open_return *ret)
{
  struct plugin_context *context;

  if (v3structver < OPENVPN_PLUGIN_STRUCTVER_MIN)
  {
    fprintf(stderr, "%s: this plugin is incompatible with the running version of OpenVPN\n", MODULE);
    return OPENVPN_PLUGIN_FUNC_ERROR;
  }

  /* Save global pointers to functions exported from openvpn */
  plugin_log = args->callbacks->plugin_log;

  /*
   * Allocate our context
   */
  context = (struct plugin_context *) calloc(1, sizeof(struct plugin_context));
  if (!context)
  {
    goto error;
  }

  /*
   * Which callbacks to intercept.
   */
  ret->type_mask = OPENVPN_PLUGIN_MASK(OPENVPN_PLUGIN_AUTH_USER_PASS_VERIFY);

  ret->handle = (openvpn_plugin_handle_t *) context;
  return OPENVPN_PLUGIN_FUNC_SUCCESS;

error:
  if (context)
  {
    free(context);
  }
  plugin_log(PLOG_NOTE, MODULE, "initialization failed");
  return OPENVPN_PLUGIN_FUNC_ERROR;
}

static int
mode_not_writable_by_group_or_other(mode_t mode)
{
  return (mode & (S_IWGRP | S_IWOTH)) == 0;
}

static int
owner_is_trusted(const struct stat *st)
{
  return st->st_uid == 0 || st->st_uid == geteuid();
}

static int
directory_chain_is_safe(const char *dir_path)
{
  char *resolved = realpath(dir_path, NULL);
  if (!resolved)
  {
    return 0;
  }

  int safe = 0;
  const size_t len = strlen(resolved);
  for (size_t i = 1; i <= len; ++i)
  {
    if (i != len && resolved[i] != '/')
    {
      continue;
    }
    const char saved = resolved[i];
    resolved[i] = '\0';
    struct stat st;
    if (stat(resolved, &st) != 0 || !S_ISDIR(st.st_mode) || !owner_is_trusted(&st))
    {
      resolved[i] = saved;
      goto out;
    }
    if (i == len)
    {
      if (!mode_not_writable_by_group_or_other(st.st_mode))
      {
        resolved[i] = saved;
        goto out;
      }
    }
    else if (!mode_not_writable_by_group_or_other(st.st_mode)
             && (st.st_mode & S_ISVTX) == 0)
    {
      resolved[i] = saved;
      goto out;
    }
    resolved[i] = saved;
  }
  safe = 1;
out:
  free(resolved);
  return safe;
}

static int
open_control_file_parent(const char *path, const char **base_name)
{
  const char *slash = strrchr(path, '/');
  const char *dir_path = ".";
  char *dir = NULL;

  if (slash == NULL)
  {
    *base_name = path;
  }
  else
  {
    *base_name = slash + 1;
    if (slash == path)
    {
      dir_path = "/";
    }
    else
    {
      const size_t dir_len = (size_t)(slash - path);
      dir = malloc(dir_len + 1);
      if (!dir)
      {
        return -1;
      }
      memcpy(dir, path, dir_len);
      dir[dir_len] = '\0';
      dir_path = dir;
    }
  }

  if (!**base_name || !strcmp(*base_name, ".") || !strcmp(*base_name, "..")
      || !directory_chain_is_safe(dir_path))
  {
    free(dir);
    return -1;
  }

  const int dir_fd = open(dir_path, O_RDONLY | O_DIRECTORY | O_CLOEXEC);
  free(dir);
  if (dir_fd < 0)
  {
    return -1;
  }

  struct stat st;
  if (fstat(dir_fd, &st) != 0 || !S_ISDIR(st.st_mode) || !owner_is_trusted(&st)
      || !mode_not_writable_by_group_or_other(st.st_mode))
  {
    (void)close(dir_fd);
    return -1;
  }
  return dir_fd;
}

static int
write_all(int fd, const char *buf, size_t len)
{
  size_t written = 0;
  while (written < len)
  {
    ssize_t n = write(fd, buf + written, len - written);
    if (n < 0)
    {
      if (errno == EINTR)
      {
        continue;
      }
      return 0;
    }
    if (n == 0)
    {
      return 0;
    }
    written += (size_t)n;
  }
  return 1;
}

static void
write_auth_control_file(const char *envp[], const char *value)
{
  if (!envp)
  {
    return;
  }

  const char *name = "auth_control_file";
  const size_t name_len = strlen(name);
  const char *path = NULL;
  for (int i = 0; envp[i]; ++i)
  {
    if (!strncmp(envp[i], name, name_len) && envp[i][name_len] == '=')
    {
      path = envp[i] + name_len + 1;
      break;
    }
  }
  if (!path || !*path)
  {
    return;
  }

  const char *base_name = NULL;
  const int dir_fd = open_control_file_parent(path, &base_name);
  if (dir_fd < 0)
  {
    return;
  }
  const int fd = openat(dir_fd, base_name,
                        O_WRONLY | O_CREAT | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC,
                        S_IRUSR | S_IWUSR);
  (void)close(dir_fd);
  if (fd < 0)
  {
    return;
  }

  struct stat st;
  if (fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)
      || !mode_not_writable_by_group_or_other(st.st_mode))
  {
    (void)close(fd);
    return;
  }

  if (ftruncate(fd, 0) == 0)
  {
    (void)write_all(fd, value, strlen(value));
  }
  (void)close(fd);
}

static int
deferred_auth_handler(const char *argv[], const char *envp[])
{
  (void)argv;
  /* we do not want to complicate our lives with having to wait()
   * for child processes (so they are not zombiefied) *and* we MUST NOT
   * fiddle with signal handlers (= shared with openvpn main), so
   * we use double-fork() trick.
   */

  /* fork, sleep, succeed (no "real" auth done = always succeed) */
  pid_t p1 = fork();
  if (p1 < 0)         /* Fork failed */
  {
    return OPENVPN_PLUGIN_FUNC_ERROR;
  }
  if (p1 > 0)         /* parent process */
  {
    waitpid(p1, NULL, 0);
    return OPENVPN_PLUGIN_FUNC_DEFERRED;
  }

  /* first gen child process, fork() again and exit() right away */
  pid_t p2 = fork();
  if (p2 < 0)
  {
    plugin_log(PLOG_ERR|PLOG_ERRNO, MODULE, "BACKGROUND: fork(2) failed");
    write_auth_control_file(envp, "0");
    exit(1);
  }

  if (p2 != 0)              /* new parent: exit right away */
  {
    exit(0);
  }

  /* (grand-)child process
   *  - return status is communicated by file
   */

  /* do mighty complicated work that will really take time here... */
  void *handle = NULL;
  const char *error;
  char *err_msg = NULL;
  ArgsOpenVPNMfaAuth* go_args = NULL;

  // Load the Golang c-shared lib
  // dlopen is needed here, otherwise Go runtime wont respect alredy set signal handlers
  handle = dlopen ("libopenvpn-mfa-auth.so", RTLD_LAZY);
  if (!handle) {
    err_msg =  "Can not load libopenvpn-mfa-auth.so";
    goto clean_exit;
  }

  // Clear any existing error
  dlerror();

  const void *symbol = dlsym(handle, "OpenVPNMfaAuth");
  if ((error = dlerror()) != NULL)
  {
    err_msg = "Error loading OpenVPNMfaAuth symbol from lib";
    goto clean_exit;
  }
  void (*OpenVPNMfaAuth_fn)(ArgsOpenVPNMfaAuth*) = NULL;
  memcpy(&OpenVPNMfaAuth_fn, &symbol, sizeof(OpenVPNMfaAuth_fn));

  // Allocate the struct needed to store OpenVPN MFA auth args
  go_args = (ArgsOpenVPNMfaAuth *) calloc(1, sizeof(ArgsOpenVPNMfaAuth));
  if(!go_args)
  {
    err_msg = "Error allocating ArgsOpenVPNMfaAuth struct";
    goto clean_exit;
  }

  // Fill an ArgsOpenVPNMfaAuth struct from the plugin env
  if (!mfa_auth_args_from_env(envp, go_args))
  {
    err_msg = "Error parsing plugin env with mfa_auth_args_from_env";
    goto clean_exit;
  }

  plugin_log(PLOG_DEBUG, MODULE, "Initialization of the OpenVPN MFA Auth lib succeeded");

   // Call the Golang c-shared lib function
  (*OpenVPNMfaAuth_fn)(go_args);

clean_exit:
  if (handle)
  {
    dlclose(handle);
  }
  if(go_args)
  {
    free(go_args);
  }
  if(err_msg != NULL)
  {
    plugin_log(PLOG_ERR, MODULE, "%s", err_msg);
    write_auth_control_file(envp, "0");
    exit(127);
  }
  exit(0);
}

OPENVPN_EXPORT int
// cppcheck-suppress unusedFunction
openvpn_plugin_func_v3(const int v3structver,
    struct openvpn_plugin_args_func_in const *args,
    struct openvpn_plugin_args_func_return *ret)
{
  (void)ret;
  if (v3structver < OPENVPN_PLUGIN_STRUCTVER_MIN)
  {
    fprintf(stderr, "%s: this plugin is incompatible with the running version of OpenVPN\n", MODULE);
    return OPENVPN_PLUGIN_FUNC_ERROR;
  }
  const char **argv = args->argv;
  const char **envp = args->envp;
  switch (args->type)
  {
    case OPENVPN_PLUGIN_AUTH_USER_PASS_VERIFY:
      return deferred_auth_handler(argv, envp);

    default:
      plugin_log(PLOG_NOTE, MODULE, "OPENVPN_PLUGIN_?");
      return OPENVPN_PLUGIN_FUNC_ERROR;
  }
}

OPENVPN_EXPORT void
// cppcheck-suppress unusedFunction
openvpn_plugin_close_v1(openvpn_plugin_handle_t handle)
{
  struct plugin_context *context = (struct plugin_context *) handle;
  free(context);
}
