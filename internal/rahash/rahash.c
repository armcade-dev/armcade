// Builds the vendored rcheevos hashers in one translation unit, and the one entry point Go calls: function pointers
// and void* stay on this side. Callbacks are installed per iterator, never through rcheevos' deprecated globals.
#include "rcheevos/src/rhash/md5.c"
#include "rcheevos/src/rhash/cdreader.c"
#include "rcheevos/src/rhash/hash.c"
#include "rcheevos/src/rhash/hash_rom.c"
#include "rcheevos/src/rhash/hash_disc.c"

#include "_cgo_export.h"
#include "chd_cdreader.h"
#include "rahash.h"

typedef struct {
  char* buf;
  size_t len;
} armcade_error;

// Keeps rcheevos' first error: later ones tend to follow from it.
static void armcade_error_message(const char* message, const rc_hash_iterator_t* iterator) {
  armcade_error* e = (armcade_error*)iterator->userdata;
  if (!e || e->len == 0 || e->buf[0] != '\0')
    return;
  snprintf(e->buf, e->len, "%s", message);
}

/* An open of HashReader's reader (readers.go): the reader is shared, the position is this open's own. */
typedef struct {
  uintptr_t source;
  int64_t size;
  int64_t pos;
} go_file;

static void* go_open(const char* path) {
  int64_t size = 0;
  uintptr_t source = armcadeReaderOpen((char*)path, &size);
  go_file* file;

  if (!source)
    return NULL;
  file = (go_file*)calloc(1, sizeof(*file));
  if (file) {
    file->source = source;
    file->size = size;
  }
  return file;
}

/* As fseek: a position before the start is refused, one past the end is kept (and reads nothing). */
static void go_seek(void* handle, int64_t offset, int origin) {
  go_file* file = (go_file*)handle;
  int64_t base = origin == SEEK_CUR ? file->pos : origin == SEEK_END ? file->size : 0;
  if (base + offset >= 0)
    file->pos = base + offset;
}

static int64_t go_tell(void* handle) {
  return ((go_file*)handle)->pos;
}

static size_t go_read(void* handle, void* buffer, size_t requested) {
  go_file* file = (go_file*)handle;
  size_t got;

  if (file->pos >= file->size)
    return 0;
  if ((uint64_t)requested > (uint64_t)(file->size - file->pos))
    requested = (size_t)(file->size - file->pos);
  got = armcadeReaderRead(file->source, buffer, requested, file->pos);
  file->pos += (int64_t)got;
  return got;
}

static void go_close(void* handle) {
  free(handle);
}

int armcade_rahash(uint32_t console, const char* path, int reader, char hash[33], char* err, size_t err_len) {
  armcade_error e = {err, err_len};
  rc_hash_iterator_t iterator;
  int ok;

  if (err_len > 0)
    err[0] = '\0';
  rc_hash_initialize_iterator(&iterator, path, NULL, 0);
  iterator.userdata = &e;
  iterator.callbacks.error_message = armcade_error_message;
  armcade_chd_cdreader(&iterator.callbacks.cdreader);
  if (reader) {
    /* rcheevos' own cdreader reads discs through this filereader too (cdreader.c). */
    iterator.callbacks.filereader.open = go_open;
    iterator.callbacks.filereader.seek = go_seek;
    iterator.callbacks.filereader.tell = go_tell;
    iterator.callbacks.filereader.read = go_read;
    iterator.callbacks.filereader.close = go_close;
  }
  ok = rc_hash_generate(hash, console, &iterator);
  rc_hash_destroy_iterator(&iterator);
  return ok;
}
