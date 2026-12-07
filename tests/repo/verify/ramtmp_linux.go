//go:build linux

package main

import "syscall"

// tmpfsMagic: 리눅스 tmpfs의 statfs f_type 값(linux/magic.h TMPFS_MAGIC)
const tmpfsMagic = 0x01021994

// stNoexec: statfs f_flags의 ST_NOEXEC(linux/statfs.h)
const stNoexec = 0x8

// checkTmpfs: path가 실행을 막지 않은(noexec 아님) 실제 tmpfs 마운트 아래에 있는지 statfs로 확인한다 — noexec면 TMPDIR 아래
// 실행 파일(clitest 도구·시험의 가짜 스크립트)이 permission denied로 실패한다
func checkTmpfs(path string) bool {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return false
	}
	return uint64(st.Type) == tmpfsMagic && uint64(st.Flags)&stNoexec == 0
}
