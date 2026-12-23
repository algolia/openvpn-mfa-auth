#include <time.h>

#include "../../openvpn-plugin-mfa-auth.c"

static int failures = 0;

static void check(int condition, const char *message)
{
  if (!condition)
  {
    fprintf(stderr, "FAIL: %s\n", message);
    failures++;
  }
}

static char *join2(const char *a, const char *b)
{
  size_t len = strlen(a) + strlen(b) + 1;
  char *result = malloc(len);
  if (!result)
  {
    fprintf(stderr, "out of memory\n");
    exit(1);
  }
  memcpy(result, a, strlen(a));
  memcpy(result + strlen(a), b, strlen(b) + 1);
  return result;
}

static void write_control_file(const char *path, const char *value)
{
  char *env = join2("auth_control_file=", path);
  const char *envp[2] = {env, NULL};
  write_auth_control_file(envp, value);
  free(env);
}

static int write_control_file_bounded(const char *path, const char *value)
{
  pid_t pid = fork();
  if (pid < 0)
  {
    perror("fork");
    return 0;
  }
  if (pid == 0)
  {
    write_control_file(path, value);
    _exit(0);
  }
  for (int i = 0; i < 200; ++i)
  {
    pid_t result = waitpid(pid, NULL, WNOHANG);
    if (result == pid)
    {
      return 1;
    }
    if (result < 0)
    {
      break;
    }
    const struct timespec delay = {0, 10000000L};
    nanosleep(&delay, NULL);
  }
  kill(pid, SIGKILL);
  waitpid(pid, NULL, 0);
  return 0;
}

static int read_file(const char *path, char *buf, size_t size)
{
  FILE *f = fopen(path, "r");
  if (!f)
  {
    return 0;
  }
  size_t n = fread(buf, 1, size - 1, f);
  fclose(f);
  buf[n] = '\0';
  return 1;
}

static void write_file(const char *path, const char *content, mode_t mode)
{
  FILE *f = fopen(path, "w");
  if (!f)
  {
    perror(path);
    exit(1);
  }
  fputs(content, f);
  fclose(f);
  if (chmod(path, mode) != 0)
  {
    perror("chmod");
    exit(1);
  }
}

int main(void)
{
  char root[] = "/tmp/openvpn-mfa-cplugin-XXXXXX";
  char content[256];

  if (!mkdtemp(root))
  {
    perror("mkdtemp");
    return 1;
  }
  if (chmod(root, 0700) != 0)
  {
    perror("chmod root");
    return 1;
  }

  /* Missing file in a safe directory is created and written. */
  char *path = join2(root, "/control");
  write_control_file(path, "0");
  check(read_file(path, content, sizeof(content)) && strcmp(content, "0") == 0,
        "creates missing control file in safe directory");

  /* Existing safe file is truncated and overwritten. */
  write_file(path, "old-long-content", 0600);
  write_control_file(path, "1");
  check(read_file(path, content, sizeof(content)) && strcmp(content, "1") == 0,
        "truncates and writes existing safe control file");

  /* Existing file writable by group is not modified. */
  char *unsafe_file = join2(root, "/unsafe");
  write_file(unsafe_file, "keep", 0660);
  write_control_file(unsafe_file, "0");
  check(read_file(unsafe_file, content, sizeof(content)) && strcmp(content, "keep") == 0,
        "refuses group-writable control file without truncating it");

  /* Symlink is not followed. */
  char *target = join2(root, "/target");
  char *link_path = join2(root, "/link");
  write_file(target, "safe", 0600);
  if (symlink(target, link_path) != 0)
  {
    perror("symlink");
    return 1;
  }
  write_control_file(link_path, "0");
  check(read_file(target, content, sizeof(content)) && strcmp(content, "safe") == 0,
        "refuses to follow control file symlink");

  /* A FIFO must not block the writer before the regular-file check. */
  char *fifo_path = join2(root, "/fifo");
  if (mkfifo(fifo_path, 0600) != 0)
  {
    perror("mkfifo");
    return 1;
  }
  check(write_control_file_bounded(fifo_path, "0"),
        "does not block on FIFO control file");
  remove(fifo_path);
  free(fifo_path);

  /* File in a group-writable directory is not created. */
  char *unsafe_dir = join2(root, "/unsafe_dir");
  if (mkdir(unsafe_dir, 0770) != 0 || chmod(unsafe_dir, 0770) != 0)
  {
    perror("mkdir unsafe_dir");
    return 1;
  }
  char *unsafe_dir_file = join2(unsafe_dir, "/control");
  write_control_file(unsafe_dir_file, "0");
  check(access(unsafe_dir_file, F_OK) != 0,
        "refuses to create control file in group-writable directory");

  remove(unsafe_dir_file);
  rmdir(unsafe_dir);
  remove(link_path);
  remove(target);
  remove(unsafe_file);
  remove(path);
  rmdir(root);

  free(unsafe_dir_file);
  free(unsafe_dir);
  free(link_path);
  free(target);
  free(unsafe_file);
  free(path);

  if (failures != 0)
  {
    return 1;
  }
  printf("C plugin control-file tests passed\n");
  return 0;
}
