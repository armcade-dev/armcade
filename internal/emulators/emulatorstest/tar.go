package emulatorstest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
)

// TarFile is a file of a tar: a regular one holding Data, or a symbolic link to Link.
type TarFile struct {
	Name string
	Data []byte
	Link string
}

// TarGz returns a gzipped tar of files, in their order: what a project releases a libretro core in.
func TarGz(files ...TarFile) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		h := &tar.Header{Name: f.Name, Mode: 0o755, Size: int64(len(f.Data)), Typeflag: tar.TypeReg}
		if f.Link != "" {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, f.Link, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			panic(err)
		}
		if _, err := tw.Write(f.Data); err != nil {
			panic(err)
		}
	}
	if err := tw.Close(); err != nil {
		panic(err)
	}
	if err := gz.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
