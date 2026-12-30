package rvz

import (
	"fmt"

	"github.com/armcade-dev/armcade/internal/zstd"
)

// unzstd decompresses the Zstandard data in src, which holds at most limit bytes once decompressed.
func unzstd(src []byte, limit int) ([]byte, error) {
	data, err := zstd.Decompress(src, limit)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return data, nil
}
