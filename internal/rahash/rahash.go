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
	"io"
	"os"
	"path/filepath"
	"runtime/cgo"
	"strings"
	"sync"
	"unsafe"

	_ "github.com/armcade-dev/armcade/internal/chd" // compiles libchdr, whose symbols chd_cdreader.c calls
	"github.com/armcade-dev/armcade/internal/cso"
	"github.com/armcade-dev/armcade/internal/rvz"
)

// ErrUnhashable is returned when rcheevos cannot hash a file for the console: a format or a console it does not read,
// or a file it cannot open.
var ErrUnhashable = errors.New("rahash: cannot hash")

// Hash returns the RetroAchievements hash (32 lowercase hex digits) of the game at path for console, an rcheevos
// console id (RC_CONSOLE_*). A CSO or an RVZ is hashed as the ISO it holds.
func Hash(console uint32, path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cso":
		return hashCSO(console, path)
	case ".rvz":
		return hashRVZ(console, path)
	}
	return generate(console, path, false)
}

// HashReader hashes size bytes of r as the file name would be: rcheevos reads name's extension to choose how.
func HashReader(console uint32, name string, r io.ReaderAt, size int64) (string, error) {
	s := &source{r: r, size: size, name: name}
	h := cgo.NewHandle(s)
	defer h.Delete()
	hash, err := generate(console, readerPath(h, name), true)
	if s.err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrUnhashable, name, s.err)
	}
	return hash, err
}

func hashCSO(console uint32, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnhashable, err)
	}
	defer func() { _ = f.Close() }() // read only
	img, err := cso.Open(f)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrUnhashable, path, err)
	}
	return HashReader(console, "x.iso", img, img.Size())
}

func hashRVZ(console uint32, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnhashable, err)
	}
	defer func() { _ = f.Close() }() // read only
	img, err := rvz.Open(f)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrUnhashable, path, err)
	}
	return HashReader(console, "x.iso", img, img.Size())
}

// mu serializes hashing: rcheevos does not promise to be reentrant, and v12.5.0 keeps a static buffer for files hashed
// from memory (rc_buffered_file in hash.c). rahash never passes a buffer, so this guards that shared state should it.
var mu sync.Mutex

// generate hashes path, through the reader HashReader registered when reader is set.
func generate(console uint32, path string, reader bool) (string, error) {
	if msg := recurses(console, path); msg != "" {
		return "", fmt.Errorf("%w: %s", ErrUnhashable, msg)
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var hash [33]C.char
	var msg [256]C.char
	mu.Lock()
	ok := C.armcade_rahash(C.uint32_t(console), cpath, C.int(boolInt(reader)), &hash[0], &msg[0], C.size_t(len(msg)))
	mu.Unlock()
	if ok == 0 {
		if m := C.GoString(&msg[0]); m != "" {
			return "", fmt.Errorf("%w: %s", ErrUnhashable, m)
		}
		return "", ErrUnhashable
	}
	return C.GoString(&hash[0]), nil
}

// rcPCEngineCD is RC_CONSOLE_PC_ENGINE_CD.
const rcPCEngineCD = 76

// recurses says why rcheevos v12.5.0 would recurse without bound on path, until the process crashes, or "" when it
// would not:
//   - a PC Engine CD image named .iso: rc_hash_from_file buffers it (only .cue and .chd are read as discs), and
//     rc_hash_from_buffer, which has no case for the console, opens an .iso as a disc through rc_hash_from_file again;
//   - a playlist (.m3u): rcheevos hashes its first entry, with no limit on playlists naming playlists or themselves.
//     Armcade has no .m3u games.
//
// The extension is what rcheevos reads (rc_path_get_extension): after the path's last dot, any case.
func recurses(console uint32, path string) string {
	_, ext, _ := strings.CutLast(path, ".")
	switch {
	case console == rcPCEngineCD && strings.EqualFold(ext, "iso"):
		return "a PC Engine CD is hashed from its .cue or .chd, not an .iso"
	case strings.EqualFold(ext, "m3u"):
		return "playlists are not hashed"
	}
	return ""
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
