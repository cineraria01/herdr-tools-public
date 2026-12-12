//go:build !windows

package main

// 유닉스 시스템 호출(B24 — Windows 교차 빌드가 되게 나눔). 실행 동작 보장은 macOS만

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// executable: 실행할 수 있는 파일인가(X_OK)
func executable(p string) bool { return syscall.Access(p, 1) == nil }

// blocks: 디스크에서 차지하는 바이트(st_blocks × 512)
func blocks(st os.FileInfo) int64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Blocks * 512
	}
	return st.Size()
}

// mine: 이 사용자 것인가(모르면 false — 지우지 않는 쪽)
func mine(st os.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && s.Uid == uint32(os.Getuid())
}

// diskUsage: shutil.disk_usage처럼 여유(Bavail)와 사용(Blocks-Bfree) 바이트. WSL 안이면 바탕 Windows의 C:(wslC)도 재서 여유 비율이 낮은 쪽 —
// 가상 디스크만 재서 C:가 차도 정리·알림이 안 돌았다(K-3, 2026-12-03 ht-busy-one-sheet). C:를 못 재면 가상 디스크 값 그대로
func diskUsage(path string) (free, used float64, err error) {
	if free, used, err = statfsUsage(path); err != nil || !wslHost() || strings.HasPrefix(path, "/mnt/") {
		return free, used, err
	}
	if f2, u2, e2 := statfsUsage(wslC); e2 == nil && tighter(f2, u2, free, used) {
		return f2, u2, nil
	}
	return free, used, nil
}

// wslRelease·wslC: WSL 판정 파일(커널 이름에 microsoft)과 바탕 C: 마운트 — 시험이 바꾼다
var wslRelease, wslC = "/proc/sys/kernel/osrelease", "/mnt/c"

func wslHost() bool {
	b, err := os.ReadFile(wslRelease)
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// tighter: (f1,u1)의 여유 비율이 (f2,u2)보다 낮은가(전체 0은 아님)
func tighter(f1, u1, f2, u2 float64) bool {
	return f1+u1 > 0 && (f2+u2 <= 0 || f1/(f1+u1) < f2/(f2+u2))
}

// diskRooms: path에 쓰면 줄어드는 디스크마다 (남은 바이트, 전체 바이트) — 그 파일 시스템, WSL 안(/mnt/ 밖)이면 바탕 C:도(가상 디스크 파일이
// C:에서 자란다). diskUsage는 비율이 빠듯한 쪽 하나만 주어 바이트가 더 적은 쪽을 놓칠 수 있다(감사 1차 낮음). C:를 못 재면 그 파일 시스템만
func diskRooms(path string) ([][2]float64, error) {
	free, used, err := statfsUsage(path)
	if err != nil {
		return nil, err
	}
	rooms := [][2]float64{{free, free + used}}
	if wslHost() && !strings.HasPrefix(path, "/mnt/") {
		if f2, u2, e2 := statfsUsage(wslC); e2 == nil {
			rooms = append(rooms, [2]float64{f2, f2 + u2})
		}
	}
	return rooms, nil
}

func statfsUsage(path string) (free, used float64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, fmt.Errorf("디스크 여유 읽기: %w", err)
	}
	return float64(s.Bavail) * float64(s.Bsize), float64(s.Blocks-s.Bfree) * float64(s.Bsize), nil
}

func alive(p int) bool { return p > 0 && syscall.Kill(p, 0) == nil }

func term(p int) {
	if p > 0 {
		syscall.Kill(p, syscall.SIGTERM)
	}
}

func hardKill(p int) {
	if p > 0 {
		syscall.Kill(p, syscall.SIGKILL)
	}
}
