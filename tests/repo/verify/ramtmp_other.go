//go:build !linux && !windows

package main

// checkTmpfs: 리눅스 외 OS에서는 tmpfs 검사를 쓰지 않는다(시험에서는 isTmpfs 고리로 대체)
func checkTmpfs(string) bool { return false }
