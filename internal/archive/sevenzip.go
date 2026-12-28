package archive

import (
	"errors"
	"hash"
	"hash/crc32"
	"io"

	"github.com/bodgit/sevenzip"
)

// errCodec is a 7z compressed or encrypted in a way armcade does not read.
var errCodec = errors.New("archive: 7z codec not supported")

// errChecksum is a file whose data is not what the archive was made with.
var errChecksum = errors.New("archive: 7z checksum mismatch")

// The library reads more codecs than games need. RetroArch only opens LZMA, LZMA2 and uncompressed 7z files, and
// PPMd takes the memory the archive asks for before reading a byte: up to 4 GB from a file of a few hundred.
func init() {
	for _, id := range []string{
		"\x03\x04\x01",     // PPMd
		"\x04\x01\x08",     // Deflate
		"\x04\x02\x02",     // BZip2
		"\x04\xf7\x11\x01", // Zstandard
		"\x04\xf7\x11\x02", // Brotli
		"\x04\xf7\x11\x04", // LZ4
		"\x06\xf1\x07\x01", // AES: there is no password to give it
	} {
		sevenzip.RegisterDecompressor([]byte(id), func([]byte, uint64, []io.ReadCloser) (io.ReadCloser, error) {
			return nil, errCodec
		})
	}
}

func openSevenZip(path string) (*File, error) {
	r, err := sevenzip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	// A 7z may keep no attributes, and a folder of one looks like an empty file: empty files do not count.
	i, ok := only(r.File, func(f *sevenzip.File) bool { return f.Mode().IsRegular() && f.UncompressedSize > 0 })
	if !ok {
		_ = r.Close() // read only
		return nil, ErrNotOneFile
	}
	f := r.File[i]
	size := int64(f.UncompressedSize) //nolint:gosec // fits int64
	open := func() (io.ReadCloser, error) {
		rc, err := f.Open()
		if err != nil || f.CRC32 == 0 { // 0: the archive gives none
			return rc, err
		}
		return &checked{ReadCloser: rc, left: size, sum: crc32.NewIEEE(), want: f.CRC32}, nil
	}
	return &File{Name: f.Name, Size: size, open: open, archive: r}, nil
}

// checked fails the read that reaches the end of a file whose CRC-32 is not want, and those after it, as archive/zip
// does: the library leaves it to the caller.
type checked struct {
	io.ReadCloser
	left int64
	sum  hash.Hash32
	want uint32
}

func (c *checked) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	_, _ = c.sum.Write(p[:n]) // never fails
	c.left -= int64(n)
	if c.left == 0 && c.sum.Sum32() != c.want {
		return n, errChecksum
	}
	return n, err
}
