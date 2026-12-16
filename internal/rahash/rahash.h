#ifndef ARMCADE_RAHASH_H
#define ARMCADE_RAHASH_H

#include <stddef.h>
#include <stdint.h>

/* Hashes the game at path as RetroAchievements does for console (an RC_CONSOLE_* id); with reader set, path names a
 * reader HashReader registered (readers.go) and every file is read through it. Returns non-zero with the 32
 * lowercase hex digits in hash, or zero with rcheevos' first error message in err (empty when it gave none). */
int armcade_rahash(uint32_t console, const char* path, int reader, char hash[33], char* err, size_t err_len);

#endif
