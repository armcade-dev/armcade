// Package zstd decompresses Zstandard data with the decoder libchdr brings.
package zstd

// #cgo CFLAGS: -O2 -I${SRCDIR}/../chd/libchdr/deps/zstd-1.5.7
// #include <stdlib.h>
// #include "zstd.h"
import "C"

import (
	"errors"
	"fmt"
	"unsafe"

	_ "github.com/armcade-dev/armcade/internal/chd" // compiles libchdr, and with it the zstd decoder called here
)

// ErrData is data that is no Zstandard, is cut or holds more than the limit.
var ErrData = errors.New("invalid zstd data")

// Decompress returns the data in src, which holds at most limit bytes once decompressed.
func Decompress(src []byte, limit int) ([]byte, error) {
	if len(src) == 0 || limit <= 0 {
		return nil, ErrData
	}
	dst := make([]byte, limit)
	n := C.ZSTD_decompress(unsafe.Pointer(&dst[0]), C.size_t(len(dst)), unsafe.Pointer(&src[0]), C.size_t(len(src)))
	if C.ZSTD_isError(n) != 0 {
		return nil, fmt.Errorf("%w: %s", ErrData, C.GoString(C.ZSTD_getErrorName(n)))
	}
	return dst[:n], nil
}
