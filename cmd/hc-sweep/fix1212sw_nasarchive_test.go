package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// P3(2026-12-12 ht-audit-fix-1212): 묶은 뒤(올리기·되읽기 사이 — 실제로는 최대 6시간) 그 폴더에 새 파일이 들어오면 tar에 없는 그 파일까지
// 폴더째 지웠다. 묶기 전과 지우기 직전의 폴더 모습(파일·크기·시각)이 다르면 로컬을 지우지 않는다(NAS 사본·등록부는 그대로)
func TestFix1212swNasChanged(t *testing.T) {
	c, f, T := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	late := filepath.Join(d, "late.log")
	inner := c.r
	c.r = func(to time.Duration, env []string, name string, args ...string) result {
		if filepath.Base(name) == "rclone" && len(args) > 0 && args[0] == "copy" {
			os.WriteFile(late, []byte("들어온 뒤"), 0o644) // 올리는 사이 들어온 파일
		}
		return inner(to, env, name, args...)
	}
	if c.archiveQA() {
		t.Fatalf("실패로 봄: %v", f.calls)
	}
	if !exists(late) || !exists(d+"/a.log") {
		t.Fatal("묶은 뒤 들어온 파일(tar에 없음)까지 지움")
	}
	if !exists(T + "/nas/share/qa/repo/m1/2026-01-01.tar") {
		t.Fatal("올린 사본은 NAS에 그대로여야")
	}
	if exists(filepath.Join(c.state, "nas-tmp")) {
		t.Fatal("묶은 임시는 바퀴 끝에 비움")
	}
	// 대조: 그대로인 폴더는 전처럼 올리고 지운다
	c2, _, _ := newTestNas(t)
	d2 := oldQA(t, c2, "repo", "2026-01-02")
	if c2.archiveQA() || exists(d2) {
		t.Fatal("바뀌지 않은 폴더는 지워야")
	}
}

// P4(2026-12-12 ht-audit-fix-1212): 강제 NAS 보관(SSD 낮음)도 tar 전체를 로컬에 먼저 쓴다 — 남은 공간이 그 tar보다 모자라면 쓰지 않고 그 후보만
// 건너뛴다(로컬·NAS 모두 그대로, 다음 후보는 계속). 남은 공간을 모르면 쓰지 않는다. 묶은 임시는 후보마다 바로 비운다(실패한 tar가 바퀴 끝까지 안 남음)
func TestFix1212swNasArchiveNoRoom(t *testing.T) {
	old := nasTarRoom
	t.Cleanup(func() { nasTarRoom = old })
	c, f, T := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	var asked []string
	nasTarRoom = func(dir string) ([][2]float64, error) { // 100바이트 — tar 하나도 안 들어감
		asked = append(asked, dir)
		return [][2]float64{{100, 1e15}}, nil
	}
	if c.archiveQA() {
		t.Fatal("공간 부족은 NAS 실패가 아니다")
	}
	if !exists(d) || exists(T+"/nas/share/qa/repo/m1/2026-01-01.tar") || len(asked) != 1 {
		t.Fatalf("공간 부족인데 묶거나 올림(물음 %v, 부름 %v)", asked, f.calls)
	}
	if ents, _ := os.ReadDir(filepath.Join(c.state, "nas-tmp")); len(ents) != 0 {
		t.Fatal("공간 부족 후보의 임시가 남음")
	}
	nasTarRoom = func(string) ([][2]float64, error) { return nil, errors.New("statfs 실패") }
	if c.archiveQA(); !exists(d) {
		t.Fatal("남은 공간을 모르는데 묶어 올리고 지움")
	}
	// 둘째 후보만 들어가면 첫째는 건너뛰고 둘째는 올린다. 크기 어림은 실제 tar보다 작지 않다
	d2 := oldQA(t, c, "repo", "2026-01-02")
	bound, err := qaTarBound(d2)
	if err != nil {
		t.Fatal(err)
	}
	putAged(t, d+"/big.bin", strings.Repeat("x", 64<<10), 30*day)
	os.Chtimes(d, time.Now().Add(-30*day), time.Now().Add(-30*day))
	// 쓴 뒤 쓴 만큼 남아야(감사 1차 — roomOK): 둘째 tar 어림의 두 배만 남음(이미 위험 등급 — 위험 안에서 ①만). WSL 꼴 두 디스크 모두 봄
	nasTarRoom = func(string) ([][2]float64, error) { return [][2]float64{{float64(2 * bound), 1e15}, {5e14, 1e15}}, nil }
	if c.archiveQA() || !exists(d) || exists(d2) {
		t.Fatalf("들어가는 후보만 올림: 첫째 남음=%v 둘째 남음=%v %v", exists(d), exists(d2), f.calls)
	}
	tar, err := os.Stat(T + "/nas/share/qa/repo/m1/2026-01-02.tar")
	if err != nil || tar.Size() > bound {
		t.Fatalf("어림 %d < 실제 tar %v (%v)", bound, tar, err)
	}
}
