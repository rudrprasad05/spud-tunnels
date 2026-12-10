//go:build !linux

package collectors

import (
	"os"
	"strconv"
	"syscall"
)

func uidOf(st os.FileInfo) string {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatUint(uint64(s.Uid), 10)
	}
	return "?"
}
