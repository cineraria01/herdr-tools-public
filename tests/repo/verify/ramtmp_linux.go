//go:build linux

package main

import "syscall"

// tmpfsMagic: 리눅스 tmpfs의 statfs f_type 값(linux/magic.h TMPFS_MAGIC)
const tmpfsMagic = 0x01021994

// checkTmpfs: path가 실제 tmpfs 마운트 아래에 있는지 statfs로 확인한다
func checkTmpfs(path string) bool {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return false
	}
	return uint64(st.Type) == tmpfsMagic
}
