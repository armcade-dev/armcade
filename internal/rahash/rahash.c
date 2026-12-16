// Builds the vendored rcheevos hashers in one translation unit, and the one entry point Go calls: function pointers
// and void* stay on this side. Callbacks are installed per iterator, never through rcheevos' deprecated globals.
#include "rcheevos/src/rhash/md5.c"
#include "rcheevos/src/rhash/cdreader.c"
#include "rcheevos/src/rhash/hash.c"
#include "rcheevos/src/rhash/hash_rom.c"
#include "rcheevos/src/rhash/hash_disc.c"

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

int armcade_rahash(uint32_t console, const char* path, char hash[33], char* err, size_t err_len) {
  armcade_error e = {err, err_len};
  rc_hash_iterator_t iterator;
  int ok;

  if (err_len > 0)
    err[0] = '\0';
  rc_hash_initialize_iterator(&iterator, path, NULL, 0);
  iterator.userdata = &e;
  iterator.callbacks.error_message = armcade_error_message;
  armcade_chd_cdreader(&iterator.callbacks.cdreader);
  ok = rc_hash_generate(hash, console, &iterator);
  rc_hash_destroy_iterator(&iterator);
  return ok;
}
