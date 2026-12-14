package emulators

import (
	"io/fs"
	"syscall"
	"time"
)

// ctime returns when the file last changed: its inode's change time, which only the kernel sets. macOS names the
// field otherwise than Linux; armcade runs on Linux, macOS only builds and tests it.
func ctime(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctimespec.Sec, st.Ctimespec.Nsec)
	}
	return info.ModTime()
}
