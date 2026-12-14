package emulators

import (
	"io/fs"
	"syscall"
	"time"
)

// ctime returns when the file last changed: its inode's change time, which only the kernel sets.
func ctime(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
	}
	return info.ModTime()
}
