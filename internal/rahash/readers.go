package rahash

// #include <stdint.h>
// #include <stddef.h>
import "C"

import (
	"errors"
	"io"
	"runtime/cgo"
	"strconv"
	"strings"
	"unsafe"
)

// source is a reader HashReader hashes: rcheevos opens it by a path naming its cgo.Handle and its name,
// "go:<handle>/<name>", since a filereader's open gets nothing but a path. rahash.c keeps each open's position.
type source struct {
	r    io.ReaderAt
	size int64
	name string
	err  error // the first read error: rcheevos would hash the bytes it did not get
}

func readerPath(h cgo.Handle, name string) string {
	return "go:" + strconv.FormatUint(uint64(h), 10) + "/" + name
}

// Every path rcheevos opens while hashing a reader is the reader's own or a sibling of it (a cue sheet's tracks), so
// the handle in it is the live one; playlists, which could name any path, are refused before hashing.
//
//export armcadeReaderOpen
func armcadeReaderOpen(path *C.char, size *C.int64_t) C.uintptr_t {
	rest, ok := strings.CutPrefix(C.GoString(path), "go:")
	handle, name, cut := strings.Cut(rest, "/")
	h, err := strconv.ParseUint(handle, 10, 64)
	if !ok || !cut || err != nil {
		return 0
	}
	s := cgo.Handle(h).Value().(*source)
	if name != s.name {
		return 0 // a sibling, which the reader does not hold
	}
	*size = C.int64_t(s.size)
	return C.uintptr_t(h)
}

//export armcadeReaderRead
func armcadeReaderRead(h C.uintptr_t, buf unsafe.Pointer, n C.size_t, off C.int64_t) C.size_t {
	s := cgo.Handle(h).Value().(*source)
	got, err := s.r.ReadAt(unsafe.Slice((*byte)(buf), int(n)), int64(off))
	if errors.Is(err, io.EOF) && int64(off)+int64(got) < s.size {
		err = io.ErrUnexpectedEOF // the reader ends before the size it declared
	} else if errors.Is(err, io.EOF) {
		err = nil
	}
	if err != nil && s.err == nil {
		s.err = err
	}
	return C.size_t(got)
}
