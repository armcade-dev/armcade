package rvz

// #cgo CFLAGS: -O2 -I${SRCDIR}/../chd/libchdr/deps/zstd-1.5.7
// #include <stdlib.h>
// #include "zstd.h"
import "C"

import (
	"fmt"
	"unsafe"

	_ "github.com/armcade-dev/armcade/internal/chd" // compiles libchdr, and with it the zstd decoder called here
)

// unzstd decompresses the Zstandard data in src, which holds at most limit bytes once decompressed.
func unzstd(src []byte, limit int) ([]byte, error) {
	if len(src) == 0 || limit <= 0 {
		return nil, ErrFormat
	}
	dst := make([]byte, limit)
	n := C.ZSTD_decompress(unsafe.Pointer(&dst[0]), C.size_t(len(dst)), unsafe.Pointer(&src[0]), C.size_t(len(src)))
	if C.ZSTD_isError(n) != 0 {
		return nil, fmt.Errorf("%w: zstd: %s", ErrFormat, C.GoString(C.ZSTD_getErrorName(n)))
	}
	return dst[:n], nil
}
