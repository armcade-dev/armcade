// Package rahash hashes games as RetroAchievements identifies them, through rcheevos' rc_hash (vendored in rcheevos/,
// built with cgo): the hash emulators send, computed by the same code. It knows nothing of armcade.
package rahash

// #cgo CFLAGS: -O2 -DRC_HASH_NO_ENCRYPTED -DRC_HASH_NO_ZIP -I${SRCDIR}/rcheevos/include
// #cgo CFLAGS: -I${SRCDIR}/../chd/libchdr/include
// #include <stdlib.h>
// #include "rahash.h"
import "C"

import (
	"errors"
	"fmt"
	"unsafe"

	_ "github.com/armcade-dev/armcade/internal/chd" // compiles libchdr, whose symbols chd_cdreader.c calls
)

// ErrUnhashable is returned when rcheevos cannot hash a file for the console: a format or a console it does not read,
// or a file it cannot open.
var ErrUnhashable = errors.New("rahash: cannot hash")

// Hash returns the RetroAchievements hash (32 lowercase hex digits) of the game at path for console, an rcheevos
// console id (RC_CONSOLE_*).
func Hash(console uint32, path string) (string, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var hash [33]C.char
	var msg [256]C.char
	if C.armcade_rahash(C.uint32_t(console), cpath, &hash[0], &msg[0], C.size_t(len(msg))) == 0 {
		if m := C.GoString(&msg[0]); m != "" {
			return "", fmt.Errorf("%w: %s", ErrUnhashable, m)
		}
		return "", ErrUnhashable
	}
	return C.GoString(&hash[0]), nil
}
